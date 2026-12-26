package session

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/internal/filelease"
)

func TestDeleteSessionRespectsActiveLedgerWriter(t *testing.T) {
	const name = "held.jsonl"
	if os.Getenv("YHC_TEST_HOLD_LEDGER_LOCK") == "1" {
		f, err := os.OpenFile(name+runtimeInputLockSuffix, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if locked, err := filelease.TryExclusive(f); err != nil || !locked {
			t.Fatalf("acquire writer lease: %t, %v", locked, err)
		}
		if _, err := os.Stdout.WriteString("1"); err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}

	dir := t.TempDir()
	path := filepath.Join(dir, name)
	files := map[string]string{"": "saved", runtimeInputSidecarSuffix: "ledger", runtimeInputLockSuffix: "", projectGraphSidecarSuffix: "checkpoint"}
	for suffix, content := range files {
		if err := os.WriteFile(path+suffix, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDeleteSessionRespectsActiveLedgerWriter$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "YHC_TEST_HOLD_LEDGER_LOCK=1")
	release, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	ready, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var held [1]byte
	_, readErr := io.ReadFull(ready, held[:])
	opts := DeleteOptions{SessionID: "held", Dir: dir}
	var deleteErr error
	if readErr == nil && held[0] == '1' {
		_, deleteErr = DeleteSession(opts)
	}
	_ = release.Close()
	if err := cmd.Wait(); err != nil || readErr != nil || held[0] != '1' {
		t.Fatalf("writer: %v, %v", err, readErr)
	}
	if !errors.Is(deleteErr, filelease.ErrBusy) || errors.Is(deleteErr, ErrSessionCleanupPending) {
		t.Fatalf("delete did not reject before mutation: %v", deleteErr)
	}
	for suffix, content := range files {
		if got, err := os.ReadFile(path + suffix); err != nil || string(got) != content {
			t.Fatalf("file %s changed: %v", suffix, err)
		}
	}
	if _, err := DeleteSession(opts); err != nil {
		t.Fatalf("delete after writer exited: %v", err)
	}
}
