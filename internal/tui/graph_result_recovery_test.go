package tui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/transcript"
)

// Always start with an actual crashed engine. Mutate only the evidence
// under test, and check all three durable owners again after Close.
type graphResultFiles struct {
	dir, path, ledger, graph string
}

func crashedGraphResults(t *testing.T, cut string) graphResultFiles {
	t.Helper()
	dir := t.TempDir()
	checkGraphCrashStage(t, dir, cut, cut)
	path := filepath.Join(dir, "transcripts", graphCrashSession+".jsonl")
	return graphResultFiles{dir, path, engine.RuntimeInputPersistencePath(path), path + ".project-graph-checkpoint.json"}
}

func (f graphResultFiles) config() engine.QueryEngineConfig {
	return engine.QueryEngineConfig{
		CWD: f.dir, SessionID: graphCrashSession, TranscriptDir: filepath.Dir(f.path),
		CommandEntrypoint: commands.EntrypointAppServer, EnableLongSessionServices: true,
	}
}

func graphResultData(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (f graphResultFiles) unchanged(t *testing.T) func() {
	t.Helper()
	before := map[string][]byte{}
	for _, path := range []string{f.path, f.ledger, f.graph, filepath.Join(f.dir, "effects")} {
		before[path] = graphResultData(t, path)
	}
	return func() {
		t.Helper()
		for path, original := range before {
			if !bytes.Equal(graphResultData(t, path), original) {
				t.Errorf("changed %s while rejecting recovery", filepath.Base(path))
			}
		}
	}
}

func TestGraphResultRecoveryVerifiesSource(t *testing.T) {
	for _, change := range []string{
		"missing", "edited", "reordered", "entry", "arguments", "error", "old-round",
		"attachment", "decision", "receipt", "checkpoint", "truncated-ledger", "truncated-line",
	} {
		t.Run(change, func(t *testing.T) {
			cut := "batch-results"
			if change == "old-round" {
				cut = "later-results"
			}
			if change == "attachment" {
				cut = "hook-results"
			}
			f := crashedGraphResults(t, cut)
			path := f.path
			switch change {
			case "decision", "receipt", "truncated-ledger":
				path = f.ledger
			case "checkpoint":
				path = f.graph
			}
			data := graphResultData(t, path)
			var updated []byte
			switch change {
			case "missing", "reordered", "entry":
				lines := bytes.Split(data, []byte("\n"))
				var tools []int
				for i, line := range lines {
					if bytes.Contains(line, []byte(`"kind":"tool"`)) {
						tools = append(tools, i)
					}
				}
				if len(tools) != 2 {
					t.Fatalf("tool records = %d", len(tools))
				}
				a, b := tools[0], tools[1]
				switch change {
				case "missing":
					lines = append(lines[:a], lines[a+1:]...)
				case "reordered":
					lines[a], lines[b] = lines[b], lines[a]
				case "entry":
					var record map[string]json.RawMessage
					if err := json.Unmarshal(lines[a], &record); err != nil {
						t.Fatal(err)
					}
					delete(record, "entry_id")
					lines[a], _ = json.Marshal(record)
				}
				updated = bytes.Join(lines, []byte("\n"))
			case "edited", "old-round":
				updated = bytes.Replace(data, []byte("written"), []byte("changed"), 1)
			case "arguments":
				updated = bytes.Replace(data, []byte(`"arguments":"{}"`), []byte(`"arguments":"{ }"`), 1)
			case "attachment":
				updated = bytes.Replace(data, []byte("hook attachment"), []byte("other attachment"), 1)
			case "error":
				updated = bytes.Replace(data, []byte(`"content":"written"`), []byte(`"content":"written","extra":{"is_error":true}`), 1)
			case "decision":
				updated = bytes.Replace(data, []byte("allow_once"), []byte("deny"), 1)
			case "receipt":
				updated = bytes.Replace(data, []byte("v1/"), []byte("v2/"), 1)
			case "checkpoint":
				updated = bytes.Replace(data, []byte("GraphWriteB"), []byte("GraphWriteC"), 1)
			case "truncated-line":
				updated = bytes.TrimSuffix(data, []byte("\n"))
			case "truncated-ledger":
				updated = data[:len(data)/2]
			}
			if bytes.Equal(updated, data) || len(updated) == 0 {
				t.Fatal("test did not change evidence")
			}
			if err := os.WriteFile(path, updated, 0o600); err != nil {
				t.Fatal(err)
			}
			defer f.unchanged(t)()
			q, err := engine.OpenQueryEngine(f.config())
			if err != nil {
				t.Fatal(err)
			}
			defer q.Close()
			if _, ok := q.PendingProjectGraphPermissionRequest(); ok {
				t.Fatal("bootstrap revived the old permission")
			}
			if _, claimed, err := q.ClaimNextRuntimeItem(); err == nil || claimed {
				t.Fatalf("bootstrap: claimed=%t err=%v", claimed, err)
			}
			if _, err := q.ResumeSession(t.Context(), graphCrashSession); err == nil ||
				(change != "truncated-ledger" && !errors.Is(err, engine.ErrToolExecutionUncertain)) {
				t.Fatalf("resume with changed evidence: %v", err)
			}
		})
	}
}

func TestGraphResultRecoveryStaging(t *testing.T) {
	for _, action := range []string{"abort", "concurrent-change", "stale-lease", "commit"} {
		t.Run(action, func(t *testing.T) {
			f := crashedGraphResults(t, "next-model")
			check := f.unchanged(t)
			q, err := engine.OpenRestoreStagingQueryEngine(f.config())
			if err != nil {
				t.Fatal(err)
			}
			defer q.Close()
			if _, err := q.ResumeSession(t.Context(), graphCrashSession); err != nil {
				t.Fatal(err)
			}
			check()
			switch action {
			case "stale-lease":
				// Once this owner loses its snapshot, a byte-for-byte rollback
				// cannot let it commit just the metadata and checkpoint.
				old := graphResultData(t, f.ledger)
				if err := os.WriteFile(f.ledger, append(old, '\n'), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := q.CommitRestoreStaging(); err == nil {
					t.Fatal("accepted changed ledger")
				}
				if err := os.WriteFile(f.ledger, old, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := q.CommitRestoreStaging(); err == nil {
					t.Fatal("stale binding committed without reopening")
				}
				q.Close()
				check()
			case "abort":
				if err := q.AbortRestoreStaging(); err != nil {
					t.Fatal(err)
				}
				q.Close()
				check()
			case "concurrent-change":
				rec := transcript.NewSyncRecorder(graphCrashSession, filepath.Dir(f.path))
				if err := rec.RecordMetadata("test", "concurrent"); err != nil {
					t.Fatal(err)
				}
				rec.Close()
				check = f.unchanged(t)
				if err := q.CommitRestoreStaging(); !errors.Is(err, engine.ErrToolExecutionUncertain) {
					t.Fatalf("accepted changed transcript: %v", err)
				}
				q.Close()
				check()
			case "commit":
				if err := q.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(f.graph); !os.IsNotExist(err) || len(q.RuntimeItems()) != 0 {
					t.Fatalf("staged recovery did not settle: %v", err)
				}
				q.Close()
			}
			checkGraphCrashStage(t, f.dir, "next-model", "resume")
		})
	}
}

func openGraphResultTransaction(t *testing.T, f graphResultFiles, transact transcript.VolumeTransaction) *engine.QueryEngine {
	t.Helper()
	return openGraphResultStaging(t, f, func(id, dir string) *transcript.Recorder {
		rec, err := transcript.NewTransactionalRecorder(id, dir, dir, transact)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	})
}

func openGraphResultStaging(t *testing.T, f graphResultFiles, factory transcript.RecorderFactory) *engine.QueryEngine {
	t.Helper()
	cfg := f.config()
	profile, err := plugins.NewRuntimeProfile(plugins.NewPersistenceModule("test.graph", factory))
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfile, err = profile.WithCore(plugins.CoreSelection{Persistence: "test.graph"})
	if err != nil {
		t.Fatal(err)
	}
	q, err := engine.OpenRestoreStagingQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close() })
	if _, err := q.ResumeSession(t.Context(), graphCrashSession); err != nil {
		t.Fatal(err)
	}
	return q
}

func TestGraphResultRecoveryInterleavedWriter(t *testing.T) {
	f := crashedGraphResults(t, "next-model")
	var armed atomic.Bool
	var check func()
	q := openGraphResultTransaction(t, f, func(_ context.Context, _ string, write bool, apply func() error) error {
		// The outer preflight just finished. Another process commits a
		// real message before the storage provider admits this write.
		if write && armed.CompareAndSwap(true, false) {
			checkGraphCrashStage(t, f.dir, "next-model", "external-append")
			check = f.unchanged(t)
		}
		return apply()
	})
	armed.Store(true)
	err := q.CommitRestoreStaging()
	if check == nil || !bytes.Contains(graphResultData(t, f.path), []byte("concurrent append")) {
		t.Fatal("other writer did not enter the commit window")
	}
	if !errors.Is(err, engine.ErrToolExecutionUncertain) {
		t.Fatalf("committed a stale transcript: %v", err)
	}
	q.Close()
	check()
}

func TestGraphResultRecoveryRejectsAppendAfterSettlement(t *testing.T) {
	f := crashedGraphResults(t, "next-model")
	var armed atomic.Bool
	var check func()
	q := openGraphResultTransaction(t, f, func(_ context.Context, _ string, write bool, apply func() error) error {
		if err := apply(); err != nil {
			return err
		}
		if write && armed.CompareAndSwap(true, false) {
			// The provider has accepted the settlement, but the recovery
			// owner has not yet acquired its retirement lease.
			checkGraphCrashStage(t, f.dir, "next-model", "external-append")
			check = f.unchanged(t)
		}
		return nil
	})
	armed.Store(true)
	err := q.CommitRestoreStaging()
	if check == nil || !errors.Is(err, engine.ErrToolExecutionUncertain) {
		t.Fatalf("retired despite another process advancing the settlement: %v", err)
	}
	q.Close()
	check()
}

func TestGraphResultRecoveryProtectsConfirmedSettlement(t *testing.T) {
	for _, stage := range []string{"concurrent-append", "concurrent-replace", "concurrent-checkpoint"} {
		t.Run(stage, func(t *testing.T) {
			f := crashedGraphResults(t, "next-model")
			var armed atomic.Bool
			q := openGraphResultTransaction(t, f, func(_ context.Context, _ string, write bool, apply func() error) error {
				if err := apply(); err != nil {
					return err
				}
				if write && armed.CompareAndSwap(true, false) {
					// The recorder has confirmed the published path and closed
					// its descriptor. Graph and ledger retirement still follow.
					checkGraphCrashStage(t, f.dir, "next-model", stage)
				}
				return nil
			})
			armed.Store(true)
			err := q.CommitRestoreStaging()
			_, graphErr := os.Stat(f.graph)
			claimed := bytes.Contains(graphResultData(t, f.ledger), []byte("graph_results"))
			marker := bytes.Contains(graphResultData(t, f.path), []byte("graph_result_settlement"))
			if armed.Load() || err != nil || !os.IsNotExist(graphErr) || claimed || !marker {
				t.Fatalf("after competing rewrite: err=%v, checkpoint=%v, receipt=%t, marker=%t", err, graphErr, claimed, marker)
			}
			q.Close()
			checkGraphCrashStage(t, f.dir, "next-model", "resume")
		})
	}
}

func TestGraphResultRecoveryReopensUncertainTransaction(t *testing.T) {
	f := crashedGraphResults(t, "next-model")
	var armed atomic.Bool
	lostAck := errors.New("transaction commit acknowledgement lost")
	q := openGraphResultTransaction(t, f, func(_ context.Context, _ string, write bool, apply func() error) error {
		if err := apply(); err != nil {
			return err
		}
		if write && armed.CompareAndSwap(true, false) {
			return lostAck
		}
		return nil
	})
	armed.Store(true)
	if err := q.CommitRestoreStaging(); !errors.Is(err, lostAck) {
		t.Fatalf("unexpected transaction error: %v", err)
	}
	check := f.unchanged(t)
	if n := bytes.Count(graphResultData(t, f.path), []byte("graph_result_settlement")); n != 1 {
		t.Fatalf("settlement markers=%d", n)
	}
	// A provider may have committed or discarded the projection. Do not
	// reuse its poisoned handle, even if the local file appears complete.
	if err := q.CommitRestoreStaging(); !errors.Is(err, lostAck) {
		t.Fatalf("uncertain transaction reused: %v", err)
	}
	q.Close()
	check()
	checkGraphCrashStage(t, f.dir, "next-model", "resume")
}

func TestGraphResultRecoveryRejectsReplacedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows prevents replacing an open transcript")
	}
	f := crashedGraphResults(t, "next-model")
	var check func()
	q := openGraphResultStaging(t, f, func(id, dir string) *transcript.Recorder {
		return transcript.NewRecorderWithOptions(id, dir, transcript.RecorderOptions{
			AfterSync: func(path string) error {
				if check == nil && bytes.Contains(graphResultData(t, path), []byte("graph_result_settlement")) {
					checkGraphCrashStage(t, f.dir, "next-model", "external-replace")
					check = f.unchanged(t)
				}
				return nil
			},
		})
	})
	err := q.CommitRestoreStaging()
	if check == nil || !bytes.Contains(graphResultData(t, f.path), []byte("concurrent append")) {
		t.Fatal("other process did not replace the transcript")
	}
	if !errors.Is(err, engine.ErrToolExecutionUncertain) || !errors.Is(err, transcript.ErrTranscriptRevisionChanged) {
		t.Fatalf("acknowledged a detached transcript: %v", err)
	}
	q.Close()
	check()
}

func TestGraphResultRecoveryRetriesOwnMetadataAppend(t *testing.T) {
	f := crashedGraphResults(t, "next-model")
	var confirmations atomic.Int32
	lostAck := errors.New("lost settlement sync acknowledgement")
	q := openGraphResultStaging(t, f, func(id, dir string) *transcript.Recorder {
		return transcript.NewRecorderWithOptions(id, dir, transcript.RecorderOptions{
			AfterSync: func(path string) error {
				data, readErr := os.ReadFile(path)
				if readErr != nil {
					return readErr
				}
				if bytes.Contains(data, []byte("graph_result_settlement")) && confirmations.Add(1) <= 2 {
					return lostAck
				}
				return nil
			},
		})
	})
	if err := q.CommitRestoreStaging(); !errors.Is(err, lostAck) {
		t.Fatalf("first commit: %v", err)
	}
	if err := q.CommitRestoreStaging(); !errors.Is(err, lostAck) {
		t.Fatalf("retried without confirming the original append: %v", err)
	}
	if !bytes.Contains(graphResultData(t, f.ledger), []byte("graph_results")) {
		t.Fatal("lost receipt on uncertain sync")
	}
	if err := q.CommitRestoreStaging(); err != nil {
		t.Fatalf("retry own append: %v", err)
	}
	if n := bytes.Count(graphResultData(t, f.path), []byte("graph_result_settlement")); n != 1 {
		t.Fatalf("settlement markers=%d", n)
	}
	q.Close()
	checkGraphCrashStage(t, f.dir, "next-model", "resume")
}

func TestGraphResultRecoverySameIDBootstrap(t *testing.T) {
	f := crashedGraphResults(t, "next-model")
	cfg := f.config()
	model := &graphCrashModel{tuiRecoveryModel: &tuiRecoveryModel{}}
	cfg.ChatModel = model
	q, err := engine.OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if _, ok := q.PendingProjectGraphPermissionRequest(); ok || len(q.RuntimeItems()) != 0 || len(model.requests) != 0 {
		t.Fatal("opening the original session left an approval, work or a model request")
	}
	history := q.GetMessages()
	if err := verifyGraphResults(history, "next-model"); err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 || history[2].ToolCallID != "write-A" {
		t.Fatalf("wanted the three original messages without a synthetic continuation, got %d", len(history))
	}
	events, _ := q.SubmitMessage(t.Context(), "summarize")
	checkGraphTerminal(t, events, engine.TerminalCompleted)
	if len(model.requests) != 1 {
		t.Fatalf("requests = %d", len(model.requests))
	}
	if err := verifyGraphResults(model.requests[0], "next-model"); err != nil {
		t.Fatal(err)
	}
}

func TestGraphResultRecoveryRejectsOlderLedger(t *testing.T) {
	for _, change := range []string{"missing-ledger", "rolled-back-claim", "rolled-back-multiple-rounds"} {
		t.Run(change, func(t *testing.T) {
			cut := "next-model"
			if change == "rolled-back-multiple-rounds" {
				cut = "later-results"
			}
			f := crashedGraphResults(t, cut)
			if change == "missing-ledger" {
				if err := os.Remove(f.ledger); err != nil {
					t.Fatal(err)
				}
			} else {
				// The same decision was processing before dispatch. Rolling just
				// the ledger back to this phase must not make it claimable.
				var old map[string]json.RawMessage
				if err := json.Unmarshal(graphResultData(t, f.ledger), &old); err != nil {
					t.Fatal(err)
				}
				delete(old, "graph_results")
				old["items"] = bytes.Replace(old["items"], []byte("dispatching"), []byte("processing"), 1)
				old["revision"] = json.RawMessage("2")
				data, err := json.Marshal(old)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(f.ledger, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := graphResultData(t, f.path)
			q, err := engine.OpenQueryEngine(f.config())
			if err != nil {
				t.Fatal(err)
			}
			defer q.Close()
			if _, ok := q.PendingProjectGraphPermissionRequest(); ok {
				t.Error("revived an already executed request")
			}
			if _, claimed, err := q.ClaimNextRuntimeItem(); claimed || !errors.Is(err, engine.ErrToolExecutionUncertain) {
				t.Fatalf("stale claim: claimed=%t err=%v", claimed, err)
			}
			if _, err := q.ResumeSession(t.Context(), graphCrashSession); !errors.Is(err, engine.ErrToolExecutionUncertain) {
				t.Fatalf("explicit restore: %v", err)
			}
			q.Close()
			if !bytes.Equal(before, graphResultData(t, f.path)) {
				t.Fatal("changed original transcript")
			}
		})
	}
}

func TestGraphResultRecoveryKeepsQueuedPrompt(t *testing.T) {
	f := crashedGraphResults(t, "queued-results")
	cfg := f.config()
	model := &graphCrashModel{tuiRecoveryModel: &tuiRecoveryModel{}}
	cfg.ChatModel = model
	q, err := engine.OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	item, ok, err := q.ClaimNextRuntimeItem()
	if err != nil || !ok || item.Kind != engine.RuntimeItemUserPrompt || item.Delivery != engine.PromptDeliveryNextTurn || len(model.requests) != 0 {
		t.Fatalf("expected just the queued next turn: kind=%s claimed=%t err=%v", item.Kind, ok, err)
	}
	events, _ := q.SubmitRuntimeItem(t.Context(), item)
	checkGraphTerminal(t, events, engine.TerminalCompleted)
	if len(model.requests) != 1 || len(q.RuntimeItems()) != 0 {
		t.Fatalf("requests=%d unsettled=%d", len(model.requests), len(q.RuntimeItems()))
	}
	request := model.requests[0]
	if err := verifyGraphResults(request, "queued-results"); err != nil {
		t.Fatal(err)
	}
	if request[len(request)-1].Content != "queued before crash" {
		t.Fatal("lost the queued prompt")
	}
}

// Exit inside the real durability barrier, while the recovering process
// still holds the ledger and transcript leases and before checkpoint deletion.
func crashAfterGraphResultSettlement(t *testing.T, dir string) {
	t.Helper()
	f := graphResultFiles{dir: dir, path: filepath.Join(dir, "transcripts", graphCrashSession+".jsonl")}
	q := openGraphResultStaging(t, f, func(id, dir string) *transcript.Recorder {
		return transcript.NewRecorderWithOptions(id, dir, transcript.RecorderOptions{
			AfterSync: func(path string) error {
				if path == f.path && bytes.Contains(graphResultData(t, path), []byte("graph_result_settlement")) {
					os.Exit(graphCrashExit)
				}
				return nil
			},
		})
	})
	t.Fatalf("missed settlement barrier: %v", q.CommitRestoreStaging())
}

func TestGraphResultRecoverySettlementCuts(t *testing.T) {
	for _, cut := range []string{"metadata-synced", "checkpoint-deleted", "changed-after-marker"} {
		t.Run(cut, func(t *testing.T) {
			f := crashedGraphResults(t, "hook-results")
			var ledger struct {
				Receipt json.RawMessage `json:"graph_results"`
			}
			if err := json.Unmarshal(graphResultData(t, f.ledger), &ledger); err != nil {
				t.Fatal(err)
			}
			var receipt struct{ Digest string }
			if err := json.Unmarshal(ledger.Receipt, &receipt); err != nil || receipt.Digest == "" {
				t.Fatalf("missing receipt: %v", err)
			}
			want := fmt.Sprintf("%x", sha256.Sum256([]byte(`{"value":"approved-edit"}`)))
			if !bytes.Contains(ledger.Receipt, []byte(want)) || bytes.Contains(ledger.Receipt, []byte("approved-edit")) ||
				bytes.Contains(ledger.Receipt, []byte("post-hook result")) {
				t.Fatal("receipt must bind the effective input without copying arguments or result bodies")
			}
			checkGraphCrashStage(t, f.dir, "hook-results", "settlement-synced")
			if !bytes.Contains(graphResultData(t, f.path), []byte(receipt.Digest)) ||
				!bytes.Contains(graphResultData(t, f.ledger), []byte("graph_results")) {
				t.Fatal("crash did not leave both settlement and receipt")
			}
			if _, err := os.Stat(f.graph); err != nil {
				t.Fatal(err)
			}
			if cut == "changed-after-marker" {
				loaded, err := transcript.NewRecorder(graphCrashSession, filepath.Dir(f.path)).LoadRefProjection()
				if err != nil {
					t.Fatal(err)
				}
				q, err := engine.OpenRestoreStagingQueryEngine(f.config())
				if err != nil {
					t.Fatal(err)
				}
				defer q.Close()
				if _, err := q.ResumeSession(t.Context(), graphCrashSession); err != nil {
					t.Fatal(err)
				}
				// Identical text at a different physical entry is not the
				// result that the staged reader inspected.
				data := graphResultData(t, f.path)
				for _, entry := range loaded.Entries {
					if entry.Message != nil && entry.Message.ToolCallID == "write-A" {
						data = bytes.Replace(data, []byte(entry.Identity.ID), []byte("12345678123456781234567812345678"), 1)
					}
				}
				if err := os.WriteFile(f.path, data, 0o600); err != nil {
					t.Fatal(err)
				}
				check := f.unchanged(t)
				if err := q.CommitRestoreStaging(); !errors.Is(err, engine.ErrToolExecutionUncertain) {
					t.Fatalf("accepted replacement after replay: %v", err)
				}
				q.Close()
				check()
				return
			}
			if cut == "checkpoint-deleted" {
				if err := os.Remove(f.graph); err != nil {
					t.Fatal(err)
				}
			}
			checkGraphCrashStage(t, f.dir, "hook-results", "resume")
			if got := string(graphResultData(t, filepath.Join(f.dir, "effects"))); got != "HAP" {
				t.Fatalf("effects after recovery = %q", got)
			}
		})
	}
}
