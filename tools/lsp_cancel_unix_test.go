//go:build darwin || linux

package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestLSPDiscardsPartialSearchOnError(t *testing.T) {
	ctx := lspWorkspace(t, map[string]string{"use.go": "Quote()\n"})
	original := rgPath
	t.Cleanup(func() { rgPath = original })
	rgPath = filepath.Join(t.TempDir(), "rg")
	script := `#!/bin/sh
printf 'use.go\0001:func Quote() {}\n'
echo 'search failed' >&2
exit 2`
	if err := os.WriteFile(rgPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := LSPTool().ExecuteCtx(ctx, `{"action":"hover","file_path":"use.go","line":1,"character":0}`)
	if out != "" || err == nil || !strings.Contains(err.Error(), "search failed") || !strings.Contains(err.Error(), "exit status 2") {
		t.Fatalf("expected search failure, got %q, %v", out, err)
	}
}

func TestLSPCancellationReapsActiveSearch(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	// The symbols action passes the workspace path to ripgrep as its
	// search operand. Use a FIFO so the real search waits for input.
	ctx, cancel := context.WithCancel(WithExecutionCWD(t.Context(), fifo))
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := LSPTool().ExecuteCtx(ctx, `{"action":"symbols","query":"Quote"}`)
		done <- err
	}()
	// Hold the writer open until cancellation. A writer can connect only after
	// the child has opened the FIFO for reading.
	deadline := time.Now().Add(15 * time.Second)
	var fd int
	for {
		var err error
		fd, err = unix.Open(fifo, unix.O_WRONLY|unix.O_NONBLOCK, 0)
		if err == nil {
			defer unix.Close(fd)
			break
		}
		if !errors.Is(err, unix.ENXIO) || time.Now().After(deadline) {
			t.Fatalf("open writer: %v", err)
		}
		select {
		case err := <-done:
			t.Fatalf("search returned before cancellation: %v", err)
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v; want cancellation", err)
		}
		if _, err := unix.Write(fd, []byte("test")); !errors.Is(err, unix.EPIPE) {
			t.Fatalf("search still holds the reader after cancellation: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("search waited for EOF after cancellation")
	}
}
