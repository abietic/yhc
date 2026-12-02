package transcript_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

func TestTransactionalRecorderUsesPrivateVolumeForReadAndWrite(t *testing.T) {
	logicalDir := t.TempDir()
	volumeDir := t.TempDir()
	var calls []bool
	transact := func(_ context.Context, directory string, write bool, apply func() error) error {
		if directory != volumeDir {
			t.Fatalf("transaction directory = %q, want %q", directory, volumeDir)
		}
		calls = append(calls, write)
		return apply()
	}

	recorder, err := transcript.NewTransactionalRecorder("session", logicalDir, volumeDir, transact)
	if err != nil {
		t.Fatal(err)
	}
	if err := recorder.RecordMessages([]*schema.Message{schema.UserMessage("saved")}); err != nil {
		t.Fatal(err)
	}
	messages, err := recorder.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Content != "saved" {
		t.Fatalf("loaded messages = %#v", messages)
	}
	if len(calls) != 2 || !calls[0] || calls[1] {
		t.Fatalf("transaction modes = %v, want [true false]", calls)
	}
	if _, err := os.Stat(filepath.Join(volumeDir, "session.jsonl")); err != nil {
		t.Fatalf("private transcript missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(logicalDir, "session.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("logical transcript stat error = %v, want not exist", err)
	}
}

func TestTransactionalRecorderPoisonedAfterUncertainWrite(t *testing.T) {
	volumeDir := t.TempDir()
	commitLost := errors.New("commit acknowledgement lost")
	transact := func(_ context.Context, _ string, write bool, apply func() error) error {
		if err := apply(); err != nil {
			return err
		}
		if write {
			return commitLost
		}
		return nil
	}
	recorder, err := transcript.NewTransactionalRecorder("session", t.TempDir(), volumeDir, transact)
	if err != nil {
		t.Fatal(err)
	}
	if err := recorder.RecordMessages([]*schema.Message{schema.UserMessage("unknown")}); !errors.Is(err, commitLost) {
		t.Fatalf("first write error = %v, want %v", err, commitLost)
	}
	if err := recorder.RecordMessages([]*schema.Message{schema.UserMessage("blocked")}); !errors.Is(err, commitLost) {
		t.Fatalf("poisoned write error = %v, want %v", err, commitLost)
	}
}

func TestTransactionalRecorderBranchKeepsLogicalIdentity(t *testing.T) {
	logicalDir := t.TempDir()
	volumeDir := t.TempDir()
	transact := func(_ context.Context, _ string, _ bool, apply func() error) error {
		return apply()
	}
	parent, err := transcript.NewTransactionalRecorder("parent", logicalDir, volumeDir, transact)
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.RecordMessages([]*schema.Message{schema.UserMessage("parent")}); err != nil {
		t.Fatal(err)
	}
	loaded, err := parent.Load()
	if err != nil {
		t.Fatal(err)
	}
	child, err := parent.BranchProjectionWithState("child", []transcript.BranchMessage{{Message: loaded[0]}}, transcript.BranchState{})
	if err != nil {
		t.Fatal(err)
	}
	if child.Dir != logicalDir || child.SessionID != "child" {
		t.Fatalf("branch identity = (%q, %q)", child.SessionID, child.Dir)
	}
	childMessages, err := child.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(childMessages) != 1 || childMessages[0].Content != "parent" {
		t.Fatalf("child messages = %#v", childMessages)
	}
	if _, err := os.Stat(filepath.Join(volumeDir, "child.jsonl")); err != nil {
		t.Fatalf("private child transcript missing: %v", err)
	}
}
