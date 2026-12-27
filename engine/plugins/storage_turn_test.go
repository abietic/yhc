package plugins

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/engine/transcript"
)

// Use the bundled provider's database, volume lock and host protocol. A
// successful projection write alone says nothing about SQLite's COMMIT.
func TestSQLiteTurnPublication(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires Python 3")
	}
	profile := conformanceProfile(t, filepath.Join("..", "..", "examples", "plugins", "sqlite-session"))
	store := profile.StorageProvider()
	if root := os.Getenv("YHC_TEST_TURN_VOLUME"); root != "" {
		other, err := store.OpenRecorder("turn", root)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		if err := other.RecordMetadata("race", "unexpected"); !errors.Is(err, filelease.ErrBusy) {
			t.Fatalf("other process entered SQLite turn: %v", err)
		}
		return
	}
	for _, cut := range []string{"confirmed", "rollback", "lost-ack"} {
		t.Run(cut, func(t *testing.T) {
			root := t.TempDir()
			first, err := store.OpenRecorder("turn", root)
			if err != nil {
				t.Fatal(err)
			}
			if err := first.RecordMessages([]*schema.Message{schema.UserMessage("keep")}); err != nil {
				t.Fatal(err)
			}
			if err := first.Close(); err != nil {
				t.Fatal(err)
			}
			base, err := first.LoadRefProjection()
			if err != nil {
				t.Fatal(err)
			}
			provider := profile.compiled().providers.externalStorage
			writes := 0
			failure := errors.New("interrupted storage operation")
			transact := func(ctx context.Context, dir string, write bool, apply func() error) error {
				if write {
					writes++
				}
				err := provider.transact(ctx, dir, write, func() error {
					if err := apply(); err != nil {
						return err
					}
					if write && writes == 2 && cut == "rollback" {
						return failure
					}
					return nil
				})
				if err == nil && write && writes == 2 && cut == "lost-ack" {
					return &transcript.DurabilityUncertainError{Operation: "commit", Err: failure}
				}
				return err
			}
			rec, err := transcript.NewTransactionalRecorder("turn", root, filepath.Dir(first.Path()), transact)
			if err != nil {
				t.Fatal(err)
			}
			err = rec.CommitTurn(transcript.TurnCommit{
				Revision:   base.Revision,
				Settlement: transcript.MetadataEntry{Key: "status", Value: "interrupted"},
				Assistant:  schema.AssistantMessage("answer", nil),
				Completed:  transcript.MetadataEntry{Key: "status", Value: "completed"},
				Retire: func() error {
					// Between the two real transactions another host can hydrate
					// the whole volume. It must not commit a competing append.
					if err := os.Remove(first.Path()); err != nil {
						return err
					}
					ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSQLiteTurnPublication$")
					cmd.Env = append(os.Environ(), "YHC_TEST_TURN_VOLUME="+root)
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("competing process: %v\n%s", err, out)
					}
					return nil
				},
			})
			if writes != 2 || (cut == "confirmed" && err != nil) || (cut != "confirmed" && !errors.Is(err, failure)) {
				t.Fatalf("transactions = %d, commit error = %v", writes, err)
			}
			if cut != "confirmed" && !errors.Is(rec.RecordMetadata("retry", "unsafe"), failure) {
				t.Fatal("uncertain recorder remained writable")
			}
			if err := os.Remove(first.Path()); err != nil {
				t.Fatal(err)
			}
			check, err := store.OpenRecorder("turn", root)
			if err != nil {
				t.Fatal(err)
			}
			defer check.Close()
			loaded, err := check.LoadFull()
			want, status := 2, "completed"
			if cut == "rollback" {
				want, status = 1, "interrupted"
			}
			if err != nil || len(loaded.Corruptions) != 0 || len(loaded.Messages) != want || len(loaded.Metadata) != want ||
				loaded.Messages[0].Content != "keep" || loaded.Metadata[want-1].Value != status ||
				want == 2 && loaded.Messages[1].Content != "answer" {
				t.Fatalf("SQLite exposed a partial turn: %+v, %v", loaded, err)
			}
			if err := check.RecordMetadata("after", "accepted"); err != nil {
				t.Fatalf("fresh writer after publication: %v", err)
			}
		})
	}
}
