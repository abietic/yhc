package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/session"
	"github.com/cloudwego/eino/schema"
)

// Writers exit before Close can add another checkpoint. A tool call awaiting
// permission and a settled tool result are both valid history tails.
func TestTurnHistoryRecovery(t *testing.T) {
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{"aborted_streaming", "model_error", "missing", "mismatch", "orphan"} {
				t.Run(cut, func(t *testing.T) {
					if dir := sessionWriterChildDir(t); dir != "" {
						checkTurnHistoryProcess(t, dir, backend, cut, os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"))
						return
					}
					dir := t.TempDir()
					stages := []string{"write", "staged", "answer", "resume", "bootstrap"}
					invalid := cut == "missing" || cut == "mismatch" || cut == "orphan"
					if invalid {
						stages = []string{"write", "staged", "resume", "bootstrap", "resume-again"}
					}
					for _, stage := range stages {
						if backend == "sqlite" && stage != "write" {
							if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
								t.Fatal(err)
							}
						}
						ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
						out, err := sessionWriterChild(ctx, t.Name(), dir, backend, cut, stage).CombinedOutput()
						cancel()
						if err != nil {
							t.Fatalf("%s: %v\n%s", stage, err, out)
						}
						effect, err := os.ReadFile(filepath.Join(dir, "effect"))
						if stage == "write" || stage == "staged" || invalid {
							if !errors.Is(err, os.ErrNotExist) {
								t.Fatalf("%s: premature side effect %q %v", stage, effect, err)
							}
						} else if err != nil || string(effect) != "A" {
							t.Fatalf("%s: tool effects=%q err=%v", stage, effect, err)
						}
					}
				})
			}
		})
	}
}

func checkTurnHistoryProcess(t *testing.T, dir, backend, cut, stage string) {
	t.Helper()
	if stage == "write" {
		eng, _, _ := submitTestTurn(t, dir, backend, TerminalWaitingInput, time.Now())
		rec := eng.GetTranscript()
		switch cut {
		case "missing":
			if err := os.Remove(projectGraphCheckpointPath(rec.Path())); err != nil {
				t.Fatal(err)
			}
		case "mismatch", "orphan":
			meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, rec))
			if cut == "orphan" {
				meta.GraphInterrupt = nil
			} else {
				meta.GraphInterrupt.InterruptID = "different"
			}
			if err := session.WriteSessionMetadata(rec, meta); err != nil {
				t.Fatal(err)
			}
			if err := rec.Flush(); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	model := &canonicalScriptModel{}
	cfg := sessionWriterConfig(t, dir, backend, model, sessionWriterTools(dir))
	if stage == "staged" {
		eng := NewRestoreStagingQueryEngine(cfg)
		check := func(point string) {
			t.Helper()
			if _, ok := eng.PendingProjectGraphPermissionRequest(); ok {
				t.Errorf("%s: staged approval exposed", point)
			}
			if eng.ResolvePermissionInteraction("wait", PermissionInteractionResult{Decision: PermissionAllowOnce}) {
				t.Errorf("%s: staged approval accepted", point)
			}
			if _, ok, err := eng.ClaimNextRuntimeItem(); ok || !errors.Is(err, ErrRestoreStagingTransition) {
				t.Errorf("%s: staged claim: ok=%t err=%v", point, ok, err)
			}
			events, admission := eng.SubmitRuntimeItem(t.Context(), RuntimeItem{Kind: RuntimeItemPermissionDecision, PermissionDecision: &RuntimePermissionDecision{RequestID: "wait"}})
			if terminal := drainQueuedFollowUpTerminal(t, events); !errors.Is(admission.Err, ErrRestoreStagingTransition) || !errors.Is(terminal.Err, ErrRestoreStagingTransition) {
				t.Errorf("%s: staged submission: %+v", point, terminal)
			}
		}
		check("before resume")
		_, err := eng.ResumeSession(t.Context(), goalGraphSession)
		if (err != nil) != (cut == "missing" || cut == "mismatch" || cut == "orphan") {
			t.Fatalf("staged resume: %v", err)
		}
		check("after resume")
		if err := eng.AbortRestoreStaging(); err != nil {
			t.Fatal(err)
		}
		check("after abort")
		if model.callCount != 0 {
			t.Errorf("staged approval triggered %d requests", model.callCount)
		}
		return
	}
	if stage == "answer" {
		settleHistoryTool(t, cfg, model, TerminalReason(cut))
		return
	}
	capture := &pairingCaptureModel{}
	cfg.ChatModel = capture
	if stage != "bootstrap" {
		cfg.SessionID = "reader"
	}
	eng := NewQueryEngine(cfg)
	invalid := cut == "missing" || cut == "mismatch" || cut == "orphan"
	wantError := "session metadata identity mismatch"
	if cut == "missing" {
		wantError = "session metadata has no opaque checkpoint"
	}
	if stage != "bootstrap" {
		_, err := eng.ResumeSession(t.Context(), goalGraphSession)
		if invalid {
			if err == nil || !strings.Contains(err.Error(), wantError) {
				t.Fatalf("expected %s, got %v", wantError, err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if invalid {
		if _, ok := eng.PendingProjectGraphPermissionRequest(); ok || eng.ResolvePermissionInteraction("wait", PermissionInteractionResult{Decision: PermissionAllowOnce}) {
			t.Error("offered or accepted an unverified approval")
		}
		events, admission := eng.SubmitMessage(t.Context(), "continue")
		terminal := drainQueuedFollowUpTerminal(t, events)
		if admission.Err == nil || !strings.Contains(admission.Err.Error(), wantError) || terminal.Err == nil || len(capture.inputs) != 0 {
			t.Errorf("invalid graph accepted: admission=%v terminal=%v calls=%d", admission, terminal, len(capture.inputs))
		}
		eng.Close()
		return
	}
	loaded := sessionWriterProjection(t, eng.GetTranscript())
	meta := session.ReadSessionMetadataFull(loaded)
	if meta == nil || meta.Status != cut || meta.MessageCount != len(loaded.Messages) || len(loaded.Messages) < 3 || loaded.Messages[2].Role != schema.Tool || loaded.Messages[2].ToolCallID != "wait" {
		t.Fatalf("unexpected tool tail: %d messages after %s", len(loaded.Messages), cut)
	}
	if len(eng.GetMessages()) != len(loaded.Messages) || len(capture.inputs) != 0 {
		t.Errorf("restored %d messages for %d persisted, calls=%d", len(eng.GetMessages()), len(loaded.Messages), len(capture.inputs))
	}
	if stage == "bootstrap" {
		events, _ := eng.SubmitMessage(t.Context(), "new request")
		if end := drainQueuedFollowUpTerminal(t, events); end.Reason != TerminalCompleted || len(capture.inputs) != 1 {
			t.Fatalf("follow-up: %v calls=%d", end, len(capture.inputs))
		}
		results := 0
		for _, msg := range capture.inputs[0] {
			if msg.Role == schema.Tool && msg.ToolCallID == "wait" {
				results++
			}
			if strings.Contains(msg.Content, ContinuationPrompt) || strings.Contains(msg.Content, syntheticToolResultPlaceholder) {
				t.Errorf("fabricated message in next model request: %s", msg.Content)
			}
		}
		if results != 1 {
			t.Errorf("next request contained %d tool results, want one", results)
		}
	}
}

func settleHistoryTool(t *testing.T, cfg QueryEngineConfig, model *canonicalScriptModel, want TerminalReason) {
	t.Helper()
	var barrier *queuedFollowUpBarrierModel
	if want == TerminalAbortedStreaming {
		barrier = &queuedFollowUpBarrierModel{firstStarted: make(chan struct{}), firstRelease: make(chan struct{})}
		cfg.ChatModel = barrier
	} else {
		model.responses = []canonicalModelResponse{{err: errors.New("model refused request")}}
	}
	eng := NewQueryEngine(cfg)
	if len(eng.GetMessages()) != 2 {
		t.Fatalf("waiting for approval: %d messages", len(eng.GetMessages()))
	}
	if !eng.ResolvePermissionInteraction("wait", PermissionInteractionResult{Decision: PermissionAllowOnce}) {
		t.Fatal("approval refused")
	}
	events, _ := eng.SubmitRuntimeItem(t.Context(), mustClaimGraphDecision(t, eng))
	if barrier != nil {
		select {
		case <-barrier.firstStarted:
			eng.Interrupt()
			close(barrier.firstRelease)
		case <-time.After(10 * time.Second):
			close(barrier.firstRelease)
			t.Fatal("tool did not reach next model request")
		}
	}
	if end := drainQueuedFollowUpTerminal(t, events); end.Reason != want {
		t.Fatalf("expected %s got %+v", want, end)
	}
}
