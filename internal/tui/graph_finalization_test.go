package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

func TestGraphCompletedStaleClose(t *testing.T) {
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				enableSQLiteGraphTest(t)
			}
			dir := t.TempDir()
			checkGraphCrashStage(t, dir, "accepted", "accepted")
			checkGraphCrashStage(t, dir, "stale-close", "resume")
			checkGraphCrashStage(t, dir, "final-ok", "resume")
		})
	}
}

func enableSQLiteGraphTest(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("bundled SQLite provider requires Python 3")
	}
	pkg, err := filepath.Abs(filepath.Join("..", "..", "examples", "plugins", "sqlite-session"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("YHC_TEST_GRAPH_SQLITE", pkg)
}

// Each producer drives a real permission interruption, dispatch and second
// model response. Neither of the two subsequent processes submits a prompt.
func TestGraphTurnFinalization(t *testing.T) {
	for _, cut := range []string{
		"final-ok", "final-fail", "final-close", "final-both", "final-lost-ack",
		"final-marker", "final-retired", "final-published", "final-sqlite",
		"final-batch", "final-later", "final-queued", "final-marker-ack",
	} {
		t.Run(cut, func(t *testing.T) {
			dir := t.TempDir()
			if cut == "final-sqlite" {
				enableSQLiteGraphTest(t)
			}
			for _, stage := range []string{cut, "resume", "resume"} {
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				cmd := graphCrashCommand(ctx, dir, cut, stage)
				if cut == "final-sqlite" && stage == "resume" {
					// Require hydration from the database for *both* opens.
					projection := filepath.Join(dir, "transcripts", ".yhc-storage", "sqlite-session", graphCrashSession+".jsonl")
					if err := os.Remove(projection); err != nil {
						cancel()
						t.Fatal(err)
					}
				}
				out, err := cmd.CombinedOutput()
				cancel()
				if stage != "resume" && (cut == "final-marker" || cut == "final-retired" || cut == "final-published") {
					if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != graphCrashExit {
						t.Fatalf("missed %s: %v\n%s", cut, err, out)
					}
				} else if err != nil {
					t.Fatalf("%s: %v\n%s", stage, err, out)
				}
				want := "A"
				switch cut {
				case "final-batch":
					want = "AB"
				case "final-later":
					want = "AA"
				}
				if data := graphResultData(t, filepath.Join(dir, "effects")); string(data) != want {
					t.Fatalf("after %s, tool writes = %q", stage, data)
				}
			}
		})
	}
}

func configureGraphFinalization(t *testing.T, cfg *engine.QueryEngineConfig, cut string, resuming bool) {
	t.Helper()
	if os.Getenv("YHC_TEST_GRAPH_SQLITE") != "" {
		selection := plugins.Selection{
			Packages: map[string]plugins.SelectedPackage{"sqlite-session": {Path: os.Getenv("YHC_TEST_GRAPH_SQLITE"), Enabled: true}},
			Core:     plugins.CoreSelection{Persistence: "package.sqlite-session.persistence"},
		}
		var err error
		cfg.RuntimeProfile, err = cfg.RuntimeProfile.ConfigureInstalled("", selection)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if resuming || cut == "final-batch" || cut == "final-later" || cut == "final-queued" {
		return
	}
	factory := func(id, dir string) *transcript.Recorder {
		path := filepath.Join(dir, id+".jsonl")
		if cut == "final-marker" || cut == "final-published" || cut == "final-marker-ack" {
			return transcript.NewRecorderWithOptions(id, dir, transcript.RecorderOptions{AfterSync: func(string) error {
				loaded, err := transcript.NewRecorder(id, dir).LoadRefProjection()
				if err != nil {
					return err
				}
				meta := session.ReadSessionMetadataFull(loaded)
				if meta != nil && cut == "final-marker-ack" && meta.GraphResultSettlement != "" {
					return errors.New("settlement acknowledgement lost")
				}
				if meta != nil && (cut == "final-marker" && meta.GraphResultSettlement != "" ||
					cut == "final-published" && meta.Status == "completed" && meta.GraphInterrupt == nil) {
					os.Exit(graphCrashExit)
				}
				return nil
			}})
		}
		// Fail at the storage transaction boundary, after both the graph
		// and the permission have gone. A Close retry cannot count as a
		// successful terminal commit. A lost acknowledgement is different
		// from a rejected write: the new reader sees the committed answer.
		writes := 0
		rec, err := transcript.NewTransactionalRecorder(id, dir, dir, func(_ context.Context, _ string, write bool, apply func() error) error {
			if !write || !graphTurnRetired(dir, path) {
				return apply()
			}
			writes++
			switch cut {
			case "final-retired":
				os.Exit(graphCrashExit)
			case "final-both":
				return errors.New("final and closing writes unavailable")
			case "final-fail":
				if writes == 1 {
					return errors.New("final write unavailable")
				}
			case "final-close":
				if writes > 1 {
					return errors.New("closing write unavailable")
				}
			case "final-lost-ack":
				if err := apply(); err != nil {
					return err
				}
				return &transcript.DurabilityUncertainError{Operation: "commit", Err: errors.New("lost acknowledgement")}
			}
			return apply()
		})
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	profile, err := plugins.NewRuntimeProfile(plugins.NewPersistenceModule("test.final", factory))
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfile, err = profile.WithCore(plugins.CoreSelection{Persistence: "test.final"})
	if err != nil {
		t.Fatal(err)
	}
}

func graphTurnRetired(dir, path string) bool {
	_, effectErr := os.Stat(filepath.Join(filepath.Dir(dir), "effects"))
	_, graphErr := os.Stat(path + ".project-graph-checkpoint.json")
	ledger, err := os.ReadFile(engine.RuntimeInputPersistencePath(path))
	return effectErr == nil && os.IsNotExist(graphErr) && err == nil && !bytes.Contains(ledger, []byte("graph_results"))
}

func verifyGraphFinalTerminal(t *testing.T, q *engine.QueryEngine, events <-chan engine.QueryEvent, cut string) {
	t.Helper()
	want := engine.TerminalCompleted
	if cut == "final-fail" || cut == "final-both" || cut == "final-lost-ack" || cut == "final-marker-ack" {
		want = engine.TerminalPersistenceError
	}
	terminals := 0
	for ev := range events {
		if ev.Type == engine.EventTerminal {
			terminals++
			if ev.TerminalInfo == nil || ev.TerminalInfo.Reason != want || (ev.TerminalInfo.Err != nil) != (want == engine.TerminalPersistenceError) {
				t.Fatalf("terminal = %+v, want %s", ev.TerminalInfo, want)
			}
		}
	}
	snapshot := q.RuntimeSnapshot()
	last := snapshot.Threads[snapshot.ActiveThreadID].LastTerminal
	if terminals != 1 || last == nil || last.Reason != want || q.RuntimeStateError() != nil {
		t.Fatalf("terminals=%d, reducer=%+v, error=%v", terminals, last, q.RuntimeStateError())
	}
	live := q.GetMessages()
	if err := verifyGraphResults(live, cut); err != nil {
		t.Fatal(err)
	}
	if (live[len(live)-1].Content == "done") != (want == engine.TerminalCompleted) {
		t.Fatal("unconfirmed answer installed or confirmed answer missing")
	}
	if want == engine.TerminalPersistenceError {
		if _, err := q.EnqueueUserInput(engine.UserTurnInput{Prompt: "must reopen", Delivery: engine.PromptDeliveryNextTurn}); err == nil {
			t.Fatal("failed publication admitted another turn")
		}
		return
	}
	// Inspect before deferred Close can append a checkpoint.
	loaded, err := q.GetTranscript().LoadRefProjection()
	if err != nil {
		t.Fatal(err)
	}
	meta := session.ReadSessionMetadataFull(loaded)
	if meta == nil || meta.Status != "completed" || meta.GraphInterrupt != nil || meta.MessageCount != len(live) ||
		len(loaded.Messages) != len(live) || loaded.Messages[len(live)-1].Content != "done" {
		t.Fatal("terminal was delivered without a complete durable answer")
	}
	settlements := 0
	for _, m := range loaded.Metadata {
		if bytes.Contains([]byte(m.Value), []byte(`"graph_result_settlement"`)) {
			settlements++
		}
	}
	if settlements != 1 {
		t.Fatalf("wanted one settled batch before the answer, got %d", settlements)
	}
}

func verifyReopenedGraphTurn(t *testing.T, q *engine.QueryEngine, chat *graphCrashModel, info session.SessionInfo, cut string) {
	t.Helper()
	resumed, err := q.SessionService().ResumeInfo(t.Context(), info)
	if err != nil {
		t.Fatal(err)
	}
	items := q.RuntimeItems()
	if cut == "final-queued" {
		if len(items) != 1 || items[0].UserPrompt == nil || items[0].UserPrompt.Prompt != "queued before crash" ||
			items[0].Delivery != engine.PromptDeliveryNextTurn {
			t.Fatal("the next turn did not survive settlement")
		}
	} else if len(items) != 0 {
		t.Fatal("settled decision is still queued")
	}
	if _, pending := q.PendingProjectGraphPermissionRequest(); pending ||
		len(resumed.ActionableRequestIDs) != 0 || len(chat.requests) != 0 {
		t.Fatal("reopening issued work or restored an approval")
	}
	if err := verifyGraphResults(resumed.Messages, cut); err != nil {
		t.Fatal(err)
	}
	status, count := "interrupted", 3
	switch cut {
	case "final-ok", "final-close", "final-published", "final-lost-ack", "final-sqlite", "final-queued":
		status, count = "completed", 4
	case "final-batch":
		status, count = "completed", 5
	case "final-later":
		status, count = "completed", 6
	}
	meta := resumed.Metadata
	if meta.Status != status || meta.MessageCount != count || meta.GraphInterrupt != nil || len(meta.PendingRequestIDs) != 0 ||
		len(resumed.Messages) != count || status == "completed" && resumed.Messages[count-1].Content != "done" {
		t.Fatalf("reopened %s, metadata count %d, actual %d, interrupt %v, pending %v; want %s/%d",
			meta.Status, meta.MessageCount, len(resumed.Messages), meta.GraphInterrupt, meta.PendingRequestIDs, status, count)
	}
}
