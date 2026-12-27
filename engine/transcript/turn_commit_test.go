package transcript

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/internal/filelease"
)

func testTurnCommit(t *testing.T, r *Recorder) TurnCommit {
	t.Helper()
	base, err := r.LoadRefProjection()
	if err != nil {
		t.Fatal(err)
	}
	return TurnCommit{
		Revision:   base.Revision,
		Settlement: MetadataEntry{Key: "status", Value: "interrupted"},
		Assistant:  testOriginAssistant(),
		Completed:  MetadataEntry{Key: "status", Value: "completed"},
		Retire:     func() error { return nil },
	}
}

func TestTurnCommitPreservesHistoryAndBindsOrigin(t *testing.T) {
	r := NewRecorder("s", t.TempDir())
	defer r.Close()
	if err := r.RecordMessages([]*schema.Message{schema.UserMessage("hello")}); err != nil {
		t.Fatal(err)
	}
	if err := r.RecordAuxiliaryUsage(UsageSummary{Version: UsageSummaryVersion}); err != nil {
		t.Fatal(err)
	}
	prefix, err := os.ReadFile(r.Path())
	if err != nil {
		t.Fatal(err)
	}
	turn := testTurnCommit(t, r)
	if err := r.StageAssistantOrigin(turn.Assistant, testAssistantOrigin(17)); err != nil {
		t.Fatal(err)
	}
	turn.Retire = func() error {
		loaded, err := NewRecorder("s", r.Dir).LoadFull()
		if err != nil || len(loaded.Messages) != 1 || len(loaded.Metadata) != 1 || loaded.Metadata[0].Value != "interrupted" {
			t.Fatalf("cleanup saw an uncommitted batch or premature answer: %+v, %v", loaded, err)
		}
		return nil
	}
	if err := r.CommitTurn(turn); err != nil {
		t.Fatal(err)
	}
	live, ok := r.LatestMessageEntryIdentity(turn.Assistant)
	if !ok {
		t.Fatal("missing live answer identity")
	}
	if err := r.RecordMetadata("next", "append"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(r.Path())
	if err != nil || !bytes.HasPrefix(raw, prefix) {
		t.Fatalf("rewrote the original prefix: %v", err)
	}
	reader := NewRecorder("s", r.Dir)
	got, err := reader.LoadFull()
	if err != nil || len(got.Corruptions) != 0 || len(got.Messages) != 2 || len(got.Metadata) != 3 ||
		got.Metadata[1].Value != "completed" || got.Metadata[2].Value != "append" {
		t.Fatalf("unreadable publication: %+v, %v", got, err)
	}
	durable, ok := reader.LatestMessageEntryIdentity(got.Messages[1])
	origin, verified := reader.AssistantOrigin(got.Messages[1])
	if !ok || live != durable || !verified || origin != testAssistantOrigin(0) {
		t.Fatalf("lost answer identity or origin: %+v, %+v, verified=%t", live, durable, verified)
	}
}

func TestTurnCommitRejectsInvalidSourceBeforeRetirement(t *testing.T) {
	for _, change := range []string{"interleaved", "no-newline", "invalid-answer", "oversized", "unsupported"} {
		t.Run(change, func(t *testing.T) {
			r := NewRecorder("s", t.TempDir())
			if err := r.RecordMetadata("key", "initial"); err != nil {
				t.Fatal(err)
			}
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}
			turn := testTurnCommit(t, r)
			path := r.Path()
			switch change {
			case "interleaved":
				other := NewSyncRecorder("s", r.Dir)
				if err := other.RecordMetadata("other", "preserve"); err != nil {
					t.Fatal(err)
				}
				if err := other.Close(); err != nil {
					t.Fatal(err)
				}
			case "no-newline":
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Truncate(path, info.Size()-1); err != nil {
					t.Fatal(err)
				}
				turn = testTurnCommit(t, r)
			case "invalid-answer":
				turn.Assistant.Extra["bad"] = make(chan int)
			case "oversized":
				turn.Assistant.Content = strings.Repeat("a", maxTranscriptLine)
			case "unsupported":
				var err error
				r, err = NewRecorderWithJournal("s", r.Dir, struct{ Journal }{})
				if err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			turn.Retire = func() error { t.Fatal("retired on conflict"); return nil }
			if err := r.CommitTurn(turn); err == nil || change == "unsupported" && !errors.Is(err, errors.ErrUnsupported) {
				t.Fatalf("accepted invalid turn: %v", err)
			}
			if now, err := os.ReadFile(path); err != nil || !bytes.Equal(before, now) {
				t.Fatalf("overwrote source: %v", err)
			}
		})
	}
}

func TestTurnCommitConfirmsEachPublication(t *testing.T) {
	for _, point := range []string{"file", "directory", "ack", "replaced"} {
		for _, second := range []bool{false, true} {
			stage := "settlement"
			if second {
				stage = "final"
			}
			t.Run(stage+"/"+point, func(t *testing.T) {
				r := NewRecorder("s", t.TempDir())
				if err := r.RecordMetadata("original", "keep"); err != nil {
					t.Fatal(err)
				}
				if err := r.Close(); err != nil {
					t.Fatal(err)
				}
				fault := errors.New("storage unavailable")
				retired := false
				turn := testTurnCommit(t, r)
				turn.Retire = func() error { retired = true; return nil }
				r.syncFile = func(file *os.File) error {
					if retired == second && point == "file" {
						return fault
					}
					return file.Sync()
				}
				r.syncDir = func(dir string) error {
					if retired == second && point == "directory" {
						return fault
					}
					return syncDirectory(dir)
				}
				r.afterSync = func(path string) error {
					if retired == second {
						switch point {
						case "ack":
							return fault
						case "replaced":
							// An outside writer ignores our advisory lease.
							return os.WriteFile(path, []byte("{}\n"), 0o600)
						}
					}
					return nil
				}
				want := fault
				if point == "replaced" {
					want = ErrTranscriptRevisionChanged
				}
				err := r.CommitTurn(turn)
				if !errors.Is(err, want) || retired != second || IsDurabilityUncertain(err) != (point != "file") {
					t.Fatalf("retired=%v, err=%v", retired, err)
				}
				if _, ok := r.LatestMessageEntryIdentity(turn.Assistant); ok {
					t.Fatal("installed an unconfirmed answer")
				}
				if point == "replaced" {
					return
				}
				loaded, err := NewRecorder("s", r.Dir).LoadFull()
				if err != nil || len(loaded.Corruptions) != 0 {
					t.Fatalf("failed to reopen: %v", err)
				}
				count, status := 0, "interrupted"
				if !second && point == "file" {
					status = "keep"
				} else if second && point != "file" {
					count, status = 1, "completed"
				}
				if len(loaded.Messages) != count || loaded.Metadata[len(loaded.Metadata)-1].Value != status {
					t.Fatalf("partial publication: %+v", loaded)
				}
			})
		}
	}
}

// A separate binary avoids mistaking a process-local mutex for a writer
// fence. It also exercises a writer whose descriptor predates publication.
func TestTurnCommitConcurrentWriters(t *testing.T) {
	if mode := os.Getenv("YHC_TEST_TURN_WRITER"); mode != "" {
		r := NewSyncRecorder("s", ".")
		defer r.Close()
		if mode == "publish" || mode == "first" {
			turn := testTurnCommit(t, r)
			if mode == "first" {
				turn.Retire = func() error { t.Fatal("retired while an append was active"); return nil }
				if err := r.CommitTurn(turn); !errors.Is(err, filelease.ErrBusy) {
					t.Fatalf("first publication ignored active writer: %v", err)
				}
			} else if err := r.CommitTurn(turn); err != nil {
				t.Fatal(err)
			}
			return
		}
		incoming := []*schema.Message{schema.UserMessage("competitor")}
		for name, write := range map[string]func() error{
			"append":     func() error { return r.RecordMessages(incoming) },
			"metadata":   func() error { return r.RecordMetadata("other", "writer") },
			"checkpoint": func() error { return r.RecordLifecycleBoundary(LifecycleCheckpoint, incoming, nil, nil) },
			"atomic":     func() error { return r.AtomicReplace(incoming) },
			"replace":    func() error { return r.ReplaceWithReplacements(incoming, nil) },
			"remove":     r.Remove,
		} {
			if err := write(); !errors.Is(err, filelease.ErrBusy) {
				t.Errorf("%s crossed publication: %v", name, err)
			}
		}
		return
	}
	dir := t.TempDir()
	run := func(mode string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTurnCommitConcurrentWriters$")
		child.Dir = dir
		child.Env = append(os.Environ(), "YHC_TEST_TURN_WRITER="+mode)
		if out, err := child.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", mode, err, out)
		}
	}
	r := NewSyncRecorder("s", dir)
	defer r.Close()
	if err := r.RecordMetadata("initial", "keep"); err != nil {
		t.Fatal(err)
	}
	// The very first publisher has to fence a writer that checked for
	// the stable lock before the publisher created it.
	if _, err := os.Stat(r.Path() + filelease.TranscriptLockSuffix); !os.IsNotExist(err) {
		t.Fatalf("unexpected preexisting lock: %v", err)
	}
	release, err := r.lockAppendLocked("")
	if err != nil {
		t.Fatal(err)
	}
	run("first")
	release()
	if err := r.RecordMetadata("before", "accepted"); err != nil {
		t.Fatal(err)
	}
	turn := testTurnCommit(t, r)
	syncs := 0
	r.afterSync = func(string) error { syncs++; run("contend"); return nil }
	turn.Retire = func() error { run("contend"); return nil }
	if err := r.CommitTurn(turn); err != nil || syncs != 2 {
		t.Fatalf("commit error %v, sync count %d", err, syncs)
	}
	r.afterSync = nil
	if err := r.RecordMetadata("later", "still writable"); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		// On Windows the open descriptor itself prevents replacement.
		run("publish")
		if err := r.RecordMetadata("detached", "must not report success"); !errors.Is(err, ErrTranscriptRevisionChanged) {
			t.Fatalf("stale writer: %v", err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "s.jsonl"))
	if err != nil || bytes.Contains(raw, []byte("competitor")) || !bytes.Contains(raw, []byte("still writable")) {
		t.Fatalf("lost accepted data or published a rejected append: %v", err)
	}
}
