package transcript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/internal/filelease"
)

func TestWriterViewMatchesRecoveryProjection(t *testing.T) {
	const key = "session_metadata_full"
	rec := NewRecorder("view", t.TempDir())
	defer rec.Close()
	check := func(r *Recorder, want string) {
		t.Helper()
		head, value, err := r.WriterView(key)
		if err != nil {
			t.Fatal(err)
		}
		full, err := r.LoadRefProjection()
		if err != nil {
			t.Fatal(err)
		}
		if head != full.HistoryHead() || value != want {
			t.Fatalf("writer view = (%q, %q), want (%q, %q)", head, value, full.HistoryHead(), want)
		}
	}
	check(rec, "")
	if err := rec.RecordMetadata(key, "old"); err != nil {
		t.Fatal(err)
	}
	check(rec, "old")
	prompt, message := testP302aPrompt(t, rec.Path(), "turn-1")
	if err := rec.RecordUserPrompt(prompt, message); err != nil {
		t.Fatal(err)
	}
	if err := rec.RecordMetadata(key, "current"); err != nil {
		t.Fatal(err)
	}
	if err := rec.RecordMetadata("title", "renamed"); err != nil {
		t.Fatal(err)
	}
	check(rec, "current")
	if err := rec.RecordLifecycleBoundary(LifecycleReset, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	check(rec, "current")
	if err := rec.RecordMetadata(key, ""); err != nil {
		t.Fatal(err)
	}
	check(rec, "")
	if err := rec.RecordMessages([]*schema.Message{schema.UserMessage(strings.Repeat("x", int(defaultMessagePageBytes)+1))}); err != nil {
		t.Fatal(err)
	}
	check(rec, "")
	legacy := NewRecorder("legacy", t.TempDir())
	defer legacy.Close()
	raw, err := json.Marshal(recordEntry{Message: schema.UserMessage("legacy"), Kind: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy.Path(), append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	check(legacy, "")
	if err := legacy.RecordMetadata(key, "new"); err != nil {
		t.Fatal(err)
	}
	check(legacy, "new")
	custom, err := NewRecorderWithJournal("legacy", legacy.Dir, legacy)
	if err != nil {
		t.Fatal(err)
	}
	check(custom, "new")
}

func TestWriterViewReadsVolumeAndValidatesLease(t *testing.T) {
	volume := t.TempDir()
	reads := 0
	rec, err := NewTransactionalRecorder("provider", t.TempDir(), volume, func(_ context.Context, dir string, write bool, apply func() error) error {
		if !write && dir == volume {
			reads++
		}
		return apply()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	other, err := filelease.TryEmpty(rec.Path() + ".other.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := rec.BindSessionWriter(other); !errors.Is(err, ErrTranscriptRevisionChanged) {
		t.Fatalf("accepted unrelated lease: %v", err)
	}
	owner, err := filelease.TryEmpty(rec.Path() + filelease.RuntimeInputLockSuffix)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if err := rec.Reserve(); !errors.Is(err, filelease.ErrBusy) {
		t.Fatalf("reserved a session during another writer's admission: %v", err)
	}
	release, err := rec.BindSessionWriter(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := rec.BindSessionWriter(owner); !errors.Is(err, filelease.ErrBusy) {
		t.Fatalf("second binding = %v", err)
	}
	if err := rec.Reserve(); err != nil {
		t.Fatal(err)
	}
	if err := rec.Replace([]*schema.Message{schema.UserMessage("seed")}); err != nil {
		t.Fatal(err)
	}
	if err := rec.RecordMetadata("key", "provider"); err != nil {
		t.Fatal(err)
	}
	if _, value, err := rec.WriterView("key"); err != nil || value != "provider" || reads != 1 {
		t.Fatalf("provider view = %q, reads = %d, error = %v", value, reads, err)
	}
	if err := rec.Remove(); err != nil {
		t.Fatal(err)
	}
}

func TestWriterAppendAfterUnterminatedTail(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		name := "complete"
		if damaged {
			name = "partial"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writer := NewRecorder("tail", dir)
			if err := writer.RecordMessages([]*schema.Message{schema.UserMessage("before")}); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(writer.Path())
			if err != nil {
				t.Fatal(err)
			}
			prefix := bytes.TrimSuffix(raw, []byte("\n"))
			if damaged {
				prefix = append(raw, []byte(`{"kind":"assistant"`)...)
			}
			if err := os.WriteFile(writer.Path(), prefix, 0o600); err != nil {
				t.Fatal(err)
			}
			rec := NewRecorder("tail", dir)
			if err := rec.RecordMessages([]*schema.Message{schema.UserMessage("after")}); err != nil {
				t.Fatal(err)
			}
			if err := rec.Close(); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(rec.Path())
			if err != nil || !bytes.HasPrefix(saved, prefix) {
				t.Fatalf("original bytes lost: %v", err)
			}
			loaded, err := NewRecorder("tail", dir).LoadRefProjection()
			if err != nil {
				t.Fatal(err)
			}
			if len(loaded.Messages) != 2 || loaded.Messages[0].Content != "before" || loaded.Messages[1].Content != "after" {
				t.Fatalf("acknowledged append lost: messages = %d", len(loaded.Messages))
			}
			if (len(loaded.Corruptions) != 0) != damaged {
				t.Fatalf("unexpected corruption diagnostics: %d", len(loaded.Corruptions))
			}
		})
	}
}

func TestWriterLeaseRejectsForeignAppendBeforeRewrite(t *testing.T) {
	rec := NewRecorder("guard", t.TempDir())
	defer rec.Close()
	lease, err := filelease.TryEmpty(rec.Path() + filelease.RuntimeInputLockSuffix)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	unbind, err := rec.BindSessionWriter(lease)
	if err != nil {
		t.Fatal(err)
	}
	defer unbind()
	if err := rec.RecordMessages([]*schema.Message{schema.UserMessage("one")}); err != nil {
		t.Fatal(err)
	}
	if err := rec.AtomicReplace([]*schema.Message{schema.UserMessage("two")}); err != nil {
		t.Fatal(err)
	}
	if err := rec.RecordMetadata("control", "valid after own rewrite"); err != nil {
		t.Fatal(err)
	}
	if err := rec.Replace([]*schema.Message{schema.UserMessage("three")}); err != nil {
		t.Fatal(err)
	}
	other, err := os.OpenFile(rec.Path(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = other.WriteString(`{"kind":"metadata","meta_key":"foreign","meta_value":"keep"}` + "\n")
	if err := errors.Join(err, other.Close()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(rec.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, write := range []func() error{
		func() error { return rec.RecordMetadata("stale", "ignored") },
		func() error { return rec.Replace(nil) },
		func() error { return rec.AtomicReplace(nil) },
		rec.Remove,
	} {
		if err := write(); !errors.Is(err, ErrTranscriptRevisionChanged) {
			t.Fatalf("foreign write was not protected: %v", err)
		}
	}
	if after, err := os.ReadFile(rec.Path()); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("legacy append changed: %v", err)
	}
}
