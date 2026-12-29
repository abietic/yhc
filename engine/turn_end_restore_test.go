package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
)

// Exit each process without Close so a later checkpoint cannot hide a bad
// turn commit. Rebuild SQLite's local projection from its canonical store.
func TestRestoredTurnOutcome(t *testing.T) {
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, tc := range submittedTurnCases {
				reason := tc.reason
				t.Run(string(reason), func(t *testing.T) {
					if dir := sessionWriterChildDir(t); dir != "" {
						checkRestoredTurn(t, dir, backend, reason, tc.status, os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"))
						return
					}
					dir := t.TempDir()
					stages := []string{"write", "staged", "direct", "command"}
					if reason == TerminalWaitingInput {
						stages = append(stages, "binding-retry", "bootstrap")
					}
					for _, stage := range append(stages, "reopen") {
						if backend == "sqlite" && stage != "write" {
							if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
								t.Fatal(err)
							}
						}
						ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
						out, err := sessionWriterChild(ctx, t.Name(), dir, backend, string(reason), stage).CombinedOutput()
						cancel()
						if err != nil {
							t.Errorf("%s: %v\n%s", stage, err, out)
						}
					}
				})
			}
		})
	}
}

func checkRestoredTurn(t *testing.T, dir, backend string, reason TerminalReason, want RuntimeThreadStatus, stage string) {
	if stage == "write" {
		submitTestTurn(t, dir, backend, reason, time.Now())
		return
	}
	model := &canonicalScriptModel{}
	cfg := turnEndConfig(t, dir, backend, model)
	if stage != "bootstrap" {
		cfg.SessionID = "restore-host"
	}
	if stage == "binding-retry" {
		checkStagedApprovalRetry(t, cfg)
		return
	}
	open := OpenQueryEngine
	if stage == "staged" {
		open = OpenRestoreStagingQueryEngine
	}
	eng, err := open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if stage == "bootstrap" {
		assertSingleCommandResultThenTerminal(t, drainRuntimeEvents(t, eng, "/status"), CommandResultSucceeded)
	} else if stage == "command" {
		events := drainRuntimeEvents(t, eng, "/resume "+goalGraphSession)
		if len(events) != 3 || events[0].Type != EventAttachment {
			t.Fatalf("expected attachment, result and terminal, got %d events", len(events))
		}
		for i, evt := range events {
			if evt.SessionID != cfg.SessionID || evt.ThreadID != cfg.SessionID || evt.Sequence != uint64(i+1) || evt.TurnID != events[0].TurnID {
				t.Fatalf("command event %d: %+v", i, evt.RuntimeEventEnvelope)
			}
		}
		assertSingleCommandResultThenTerminal(t, events[1:], CommandResultSucceeded)
		if last := events[2]; last.TerminalInfo == nil || last.TerminalInfo.Reason != TerminalCompleted {
			t.Fatalf("command terminal=%+v on %s", last.TerminalInfo, last.SessionID)
		}
	} else {
		if _, err := eng.ResumeSession(t.Context(), goalGraphSession); err != nil {
			t.Fatal(err)
		}
		if stage == "staged" {
			if err := eng.CommitRestoreStaging(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if eng.SessionID() != goalGraphSession || model.callCount != 0 || eng.RuntimeStateError() != nil {
		t.Fatalf("session=%s model calls=%d reduction=%v", eng.SessionID(), model.callCount, eng.RuntimeStateError())
	}
	loaded := sessionWriterProjection(t, eng.GetTranscript())
	meta := session.ReadSessionMetadataFull(loaded)
	if meta == nil {
		t.Fatal("no checkpoint")
	}
	if len(eng.GetMessages()) != len(loaded.Messages) || meta.MessageCount != len(loaded.Messages) {
		t.Errorf("%s %s: memory=%d checkpoint=%d transcript=%d", stage, reason, len(eng.GetMessages()), meta.MessageCount, len(loaded.Messages))
	}
	if meta.Status != string(reason) || eng.sessionStatus != string(reason) || eng.inputCoordinator.controls.status != string(reason) {
		t.Errorf("checkpoint=%s session=%s want %s", meta.Status, eng.sessionStatus, reason)
	}
	thread := eng.RuntimeSnapshot().Threads[eng.ThreadID()]
	var catalogStatus RuntimeThreadStatus
	for _, row := range eng.ThreadCatalogSnapshot().Threads {
		if row.IsActive {
			catalogStatus = row.Status
		}
	}
	if thread.Status != want || catalogStatus != want {
		t.Errorf("thread=%s catalog=%s want %s", thread.Status, catalogStatus, want)
	}
	waiting := reason == TerminalWaitingInput
	if waiting && stage == "staged" {
		if request, ok := eng.PendingProjectGraphPermissionRequest(); !ok || request.ToolUseID != "wait" {
			t.Fatal("verified approval unavailable after staging commit")
		}
	}
	if !thread.CompletedAt.IsZero() || (len(thread.PendingInteractions) > 0) != waiting || !waiting && thread.LastTerminal != nil {
		t.Errorf("completed=%v pending=%d last=%+v", thread.CompletedAt, len(thread.PendingInteractions), thread.LastTerminal)
	}
	if waiting && stage == "resolve" {
		if !eng.ResolvePermissionInteraction("wait", PermissionInteractionResult{Decision: PermissionDeny}) {
			t.Fatal("could not deny the pending request")
		}
		events, _ := eng.SubmitRuntimeItem(t.Context(), mustClaimGraphDecision(t, eng))
		if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
			t.Fatal(terminal)
		}
	}
	if waiting && stage == "reopen" {
		// A second process settles the wait while this reader retains the old projection.
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		out, err := sessionWriterChild(ctx, t.Name(), dir, backend, string(reason), "resolve").CombinedOutput()
		if err != nil {
			t.Fatalf("resolve: %v\n%s", err, out)
		}
		if _, err := eng.ResumeSession(t.Context(), goalGraphSession); err != nil {
			t.Fatal(err)
		}
		thread = eng.RuntimeSnapshot().Threads[eng.ThreadID()]
		meta = session.ReadSessionMetadataFull(sessionWriterProjection(t, eng.GetTranscript()))
		if thread.Status != RuntimeThreadCompleted || len(thread.PendingInteractions) != 0 || thread.LastTerminal != nil ||
			meta == nil || meta.Status != "completed" || len(meta.PendingRequestIDs) != 0 || model.callCount != 0 {
			t.Errorf("after external resolution: thread=%s pending=%d last=%+v session=%s calls=%d", thread.Status, len(thread.PendingInteractions), thread.LastTerminal, eng.sessionStatus, model.callCount)
		}
	}
}

// Project binding is the last fallible step after native runtime activation.
// A retry must publish the approval exactly once to both snapshot consumers.
func checkStagedApprovalRetry(t *testing.T, cfg QueryEngineConfig) {
	t.Helper()
	reject := errors.New("reject first project binding")
	attempts := 0
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name: "test.binding", SessionRequires: []string{"engine.session"},
		Session: func(s *plugins.ModuleScope) error {
			return plugins.OnSessionProject(s, func(plugins.SessionIdentity) (func(), error) {
				attempts++
				if attempts == 1 {
					return nil, reject
				}
				return nil, nil
			})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	selection, err := cfg.RuntimeProfile.CommandSelection()
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfile, err = profile.ConfigureInstalled("", selection)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := OpenRestoreStagingQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.ResumeSession(t.Context(), goalGraphSession); err != nil {
		t.Fatal(err)
	}
	if err := eng.CommitRestoreStaging(); !errors.Is(err, reject) {
		t.Fatalf("first commit: %v", err)
	}
	thread := eng.RuntimeSnapshot().Threads[eng.ThreadID()]
	attention := eng.ThreadAttentionSnapshots()
	if _, ok := eng.PendingProjectGraphPermissionRequest(); ok || len(thread.PendingInteractions) != 0 || len(attention) != 0 {
		t.Errorf("failed binding exposed approval: direct=%t pending=%d attention=%d", ok, len(thread.PendingInteractions), len(attention))
	}
	for range 2 {
		if err := eng.CommitRestoreStaging(); err != nil {
			t.Fatal(err)
		}
	}
	if request, ok := eng.PendingProjectGraphPermissionRequest(); !ok || request.ToolUseID != "wait" || eng.RuntimeStateError() != nil {
		t.Fatalf("approval after retry: id=%q present=%t runtime=%v", request.ToolUseID, ok, eng.RuntimeStateError())
	}
	thread = eng.RuntimeSnapshot().Threads[eng.ThreadID()]
	attention = eng.ThreadAttentionSnapshots()
	requests := 0
	for _, event := range thread.Events {
		if event.Type == EventPermissionRequest {
			requests++
		}
	}
	if attempts != 2 || requests != 1 || len(thread.PendingInteractions) != 1 || len(attention) != 1 ||
		len(attention[0].Requests) != 1 || attention[0].Requests[0].ID != "wait" {
		t.Fatalf("binding retry: attempts=%d events=%d pending=%d attention=%+v", attempts, requests, len(thread.PendingInteractions), attention)
	}
}

func TestRestoredTurnWithoutLiveOwner(t *testing.T) {
	for _, status := range []string{"running", "waiting_input"} {
		t.Run(status, func(t *testing.T) {
			dir := t.TempDir()
			rec := writeEngineSelectedSession(t, dir, "saved", "old")
			writeProjectGraphRootTestMetadata(t, rec, &session.SessionMetadataFull{
				SessionID: "saved", ThreadID: "saved", Status: status, CWD: dir,
				PendingRequestIDs: []string{"stale"}, MessageCount: 2,
			})
			if err := rec.Flush(); err != nil {
				t.Fatal(err)
			}
			eng := NewQueryEngine(QueryEngineConfig{SessionID: "other", CWD: dir, TranscriptDir: dir})
			defer eng.Close()
			resumed, err := eng.ResumeSession(t.Context(), "saved")
			if err != nil {
				t.Fatal(err)
			}
			thread := eng.RuntimeSnapshot().Threads[eng.ThreadID()]
			meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, eng.GetTranscript()))
			if resumed.Metadata.Status != "interrupted" || len(resumed.ActionableRequestIDs) != 0 ||
				meta == nil || meta.Status != "interrupted" || thread.Status != RuntimeThreadFailed || thread.LastTerminal != nil {
				t.Fatalf("returned=%q active=%q thread=%s requests=%v", resumed.Metadata.Status, eng.sessionStatus, thread.Status, resumed.ActionableRequestIDs)
			}
		})
	}
}

func TestCommandWhileWaiting(t *testing.T) {
	for _, input := range []string{"/status", "/resume " + goalGraphSession} {
		t.Run(input, func(t *testing.T) {
			eng, _, _ := submitTestTurn(t, t.TempDir(), "jsonl", TerminalWaitingInput, time.Now())
			defer eng.Close()
			events := drainRuntimeEvents(t, eng, input)
			result := commandResultFromEvents(t, events)
			last := events[len(events)-1]
			thread := eng.RuntimeSnapshot().Threads[eng.ThreadID()]
			meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, eng.GetTranscript()))
			if result.Status != CommandResultSucceeded || last.TerminalInfo == nil || last.TerminalInfo.Reason != TerminalCompleted ||
				eng.RuntimeStateError() != nil || meta == nil || meta.Status != "waiting_input" || thread.Status != RuntimeThreadWaitingInput || !thread.CompletedAt.IsZero() || len(thread.PendingInteractions) != 1 {
				t.Errorf("command=%s error=%s terminal=%+v thread=%s pending=%d status=%s runtime=%v", result.Status, result.Error, last.TerminalInfo, thread.Status, len(thread.PendingInteractions), eng.sessionStatus, eng.RuntimeStateError())
			}
		})
	}
}
