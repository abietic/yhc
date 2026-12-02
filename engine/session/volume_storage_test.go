package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

func TestVolumeDirectoryPreservesExactProjectionAndRejectsForeignProvider(t *testing.T) {
	logical := filepath.Join(t.TempDir(), "transcripts")
	projection, err := VolumeDirectory("sqlite-session", logical)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(logical, ".yhc-storage", "sqlite-session")
	if projection != want {
		t.Fatalf("projection = %q, want %q", projection, want)
	}
	if got, err := VolumeDirectory("sqlite-session", projection); err != nil || got != projection {
		t.Fatalf("repeat projection = %q, %v", got, err)
	}
	if _, err := VolumeDirectory("other", projection); err == nil {
		t.Fatal("foreign provider was accepted")
	}
}

func TestVolumeDeletePreservesSidecarsUntilBackendAcknowledges(t *testing.T) {
	root := t.TempDir()
	dir, err := VolumeDirectory("store", root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := transcript.NewRecorder("sample", dir)
	if err = rec.RecordMessages([]*schema.Message{schema.UserMessage("keep")}); err != nil {
		t.Fatal(err)
	}
	if err = rec.Close(); err != nil {
		t.Fatal(err)
	}
	sidecar := rec.Path() + runtimeInputSidecarSuffix
	if err = os.WriteFile(sidecar, []byte("queued"), 0o600); err != nil {
		t.Fatal(err)
	}
	notCommitted := errors.New("provider stopped")
	store := NewVolumeStorage("store", func(_ context.Context, _ string, write bool, apply func() error) error {
		if err := apply(); err != nil {
			return err
		}
		if write {
			return notCommitted
		}
		return nil
	})
	if result, err := store.Delete(DeleteOptions{Dir: root, SessionID: "sample"}); result != nil || !errors.Is(err, notCommitted) {
		t.Fatalf("delete=%v err=%v", result, err)
	}
	if data, err := os.ReadFile(sidecar); err != nil || string(data) != "queued" {
		t.Fatalf("sidecar lost before commit: %v", err)
	}
}

func TestVolumeDeleteRetriesCleanupAfterAcknowledgedRemoval(t *testing.T) {
	root := t.TempDir()
	dir, err := VolumeDirectory("store", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	transcriptPath := filepath.Join(dir, "sample.jsonl")
	sidecar := transcriptPath + runtimeInputSidecarSuffix
	for _, path := range []string{transcriptPath, sidecar} {
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	interruptCleanup := true
	store := NewVolumeStorage("store", func(_ context.Context, _ string, write bool, apply func() error) error {
		if !write && interruptCleanup {
			return errors.New("cleanup interrupted")
		}
		return apply()
	})
	opts := DeleteOptions{Dir: root, SessionID: "sample"}
	result, err := store.Delete(opts)
	if !errors.Is(err, ErrSessionCleanupPending) || result == nil || !result.TranscriptRemoved {
		t.Fatalf("pending removal: %v %v", result, err)
	}
	if _, err := os.Stat(sidecar); err != nil {
		t.Fatal(err)
	}
	interruptCleanup = false
	result, err = store.Delete(opts)
	if err != nil || !result.CleanupCompleted {
		t.Fatalf("second deletion: %v %v", result, err)
	}
	if _, err := os.Stat(sidecar); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending sidecar: %v", err)
	}
}
