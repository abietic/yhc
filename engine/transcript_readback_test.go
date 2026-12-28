package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

func TestSessionTranscriptReadback(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		runTranscriptReadback(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), os.Getenv("YHC_TEST_GOAL_GRAPH_CUT"), os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"))
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{"oversized", "crash", "legacy"} {
				t.Run(cut, func(t *testing.T) {
					dir := t.TempDir()
					path := filepath.Join(dir, goalGraphSession+".jsonl")
					if backend == "sqlite" {
						path = filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")
					}
					var original [sha256.Size]byte
					for _, stage := range []string{"write", "resume", "reopen"} {
						if backend == "sqlite" && stage != "write" {
							if err := os.Remove(path); err != nil {
								t.Fatal(err)
							}
						}
						ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
						cmd := sessionWriterChild(ctx, "TestSessionTranscriptReadback", dir, backend, cut, stage)
						out, err := cmd.CombinedOutput()
						cancel()
						if stage == "write" && cut == "crash" {
							if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != goalGraphExit {
								t.Fatalf("missed first model call: %v\n%s", err, out)
							}
							continue
						}
						if err != nil {
							t.Errorf("%s: %v\n%s", stage, err, out)
						}
						if cut == "legacy" {
							data, err := os.ReadFile(path)
							if err != nil {
								t.Fatal(err)
							}
							if stage == "write" {
								original = sha256.Sum256(data)
							} else if sha256.Sum256(data) != original {
								t.Errorf("%s changed the unreadable transcript", stage)
							}
						}
					}
				})
			}
		})
	}
}

func runTranscriptReadback(t *testing.T, dir, backend, cut, stage string) {
	model := &canonicalScriptModel{}
	config := sessionWriterConfig(t, dir, backend, model, tools.NewRegistry())
	if stage != "write" && !(cut == "legacy" && stage == "reopen") {
		config.SessionID = "other"
	}
	if stage == "write" && cut == "crash" {
		barrier := &queuedFollowUpBarrierModel{firstStarted: make(chan struct{}), firstRelease: make(chan struct{})}
		config.ChatModel = barrier
		eng := NewQueryEngine(config)
		_, admission := eng.SubmitMessage(t.Context(), "first")
		if admission.Err != nil {
			t.Fatal(admission.Err)
		}
		select {
		case <-barrier.firstStarted:
			os.Exit(goalGraphExit)
		case <-time.After(10 * time.Second):
			close(barrier.firstRelease)
			t.Fatal("did not reach the first model call")
		}
	}
	eng := NewQueryEngine(config)
	defer eng.Close()
	if cut == "legacy" {
		switch stage {
		case "write":
			events, _ := eng.SubmitMessage(t.Context(), "prior")
			if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
				t.Fatal(terminal)
			}
			eng.Close()
			appendLegacyTranscriptLine(t, dir, backend, `{"kind":"assistant","message":{"role":"assistant","content":"`+strings.Repeat("x", 8<<20)+`"}}`+"\n")
		case "resume":
			if _, err := eng.ResumeSession(t.Context(), goalGraphSession); !errors.Is(err, transcript.ErrRecordTooLarge) {
				t.Fatalf("activated incomplete history: %v", err)
			}
		case "reopen":
			events, admission := eng.SubmitMessage(t.Context(), "must not run")
			if events != nil {
				for range events {
				}
			}
			if admission.Reason != TerminalPersistenceError || !errors.Is(admission.Err, transcript.ErrRecordTooLarge) || model.callCount != 0 {
				t.Fatalf("bootstrap error=%v calls=%d", admission.Err, model.callCount)
			}
		}
		return
	}
	if stage == "write" {
		// Less than 2 MiB of text, over 8 MiB on disk after JSON escaping.
		model.responses = []canonicalModelResponse{{chunks: []*schema.Message{
			{Role: schema.Assistant, Content: strings.Repeat("<", 1500000)},
		}}}
		events, admission := eng.SubmitMessage(t.Context(), "first")
		if admission.Err != nil {
			t.Fatal(admission.Err)
		}
		terminal := drainQueuedFollowUpTerminal(t, events)
		if terminal.Reason != TerminalPersistenceError || !errors.Is(terminal.Err, transcript.ErrRecordTooLarge) || model.callCount != 1 {
			t.Errorf("answer terminal=%v error=%v calls=%d", terminal.Reason, terminal.Err, model.callCount)
		}
		events, admission = eng.SubmitMessage(t.Context(), "must reopen first")
		if events != nil {
			for range events {
			}
		}
		if admission.Reason != TerminalPersistenceError || !errors.Is(admission.Err, transcript.ErrRecordTooLarge) || model.callCount != 1 {
			t.Fatalf("continued after an uncommitted answer: %v, calls=%d", admission.Err, model.callCount)
		}
		eng.Close()
		saved := sessionWriterProjection(t, eng.GetTranscript())
		meta := session.ReadSessionMetadataFull(saved)
		if len(saved.Messages) != 1 || meta == nil || meta.MessageCount > len(saved.Messages) || meta.Status == "completed" {
			t.Fatalf("closing checkpoint covered an uncommitted answer")
		}
		return
	}
	resumed, err := eng.ResumeSession(t.Context(), goalGraphSession)
	if err != nil {
		t.Fatal(err)
	}
	if model.callCount != 0 {
		t.Fatal("resume called the model")
	}
	loaded := sessionWriterProjection(t, eng.GetTranscript())
	meta := session.ReadSessionMetadataFull(loaded)
	want := []string{"first"}
	if stage == "reopen" {
		want = append(want, "next", "done")
	}
	if len(loaded.Corruptions) != 0 || len(resumed.Messages) != len(want) || meta == nil || meta.MessageCount != len(want) {
		t.Fatalf("messages=%d corruptions=%d status=%s expected count=%d", len(resumed.Messages), len(loaded.Corruptions), resumed.Metadata.Status, len(want))
	}
	for i, msg := range resumed.Messages {
		if msg.Content != want[i] {
			t.Fatalf("unexpected message %d", i)
		}
	}
	if stage == "resume" {
		if eng.sessionStatus != "interrupted" {
			t.Fatal("unwritten answer was marked completed")
		}
		events, admission := eng.SubmitMessage(t.Context(), "next")
		if admission.Err != nil {
			t.Fatal(admission.Err)
		}
		if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted || model.callCount != 1 {
			t.Fatalf("next terminal=%v error=%v calls=%d", terminal.Reason, terminal.Err, model.callCount)
		}
	}
}

func TestOversizedPromptRejectedBeforeModel(t *testing.T) {
	dir := t.TempDir()
	model := &canonicalScriptModel{}
	eng := NewQueryEngine(sessionWriterConfig(t, dir, "jsonl", model, tools.NewRegistry()))
	defer eng.Close()
	events, _ := eng.SubmitMessage(t.Context(), strings.Repeat("<", 1500000))
	if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalPersistenceError || !errors.Is(terminal.Err, transcript.ErrRecordTooLarge) || model.callCount != 0 {
		t.Fatalf("terminal=%v error=%v calls=%d", terminal.Reason, terminal.Err, model.callCount)
	}
	events, _ = eng.SubmitMessage(t.Context(), "smaller")
	if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted || model.callCount != 1 {
		t.Fatalf("terminal=%v error=%v calls=%d", terminal.Reason, terminal.Err, model.callCount)
	}
	loaded := sessionWriterProjection(t, eng.GetTranscript())
	if len(loaded.Messages) != 2 || loaded.Messages[0].Content != "smaller" || len(loaded.Corruptions) != 0 {
		t.Fatalf("messages=%d corruptions=%d", len(loaded.Messages), len(loaded.Corruptions))
	}
}
