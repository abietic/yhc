//go:build darwin || linux

package tools

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestGrepToolCancellationClosesActiveSearch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.fifo")
	if err := unix.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	input := fileToolInput(t, map[string]any{"path": path, "pattern": "match"})
	type searchResult struct {
		output string
		err    error
	}
	done := make(chan searchResult, 1)
	go func() {
		output, err := GrepTool().ExecuteCtx(ctx, input)
		done <- searchResult{output: output, err: err}
	}()

	// A writer can open this FIFO only after ripgrep has begun reading it.
	// Holding it open keeps ripgrep waiting, independent of clock speed.
	deadline := time.Now().Add(5 * time.Second)
	var writer int
	for {
		var err error
		writer, err = unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK, 0)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.ENXIO) || time.Now().After(deadline) {
			t.Fatalf("open search input writer: %v", err)
		}
		select {
		case result := <-done:
			t.Fatalf("Grep exited before reading the FIFO: %+v", result)
		case <-time.After(time.Millisecond):
		}
	}

	cancel()
	select {
	case result := <-done:
		defer unix.Close(writer)
		if result.output != "" || !errors.Is(result.err, context.Canceled) {
			t.Fatalf("Grep output = %q, err = %v; want cancellation with no results", result.output, result.err)
		}
	case <-time.After(2 * time.Second):
		// Release and join the old implementation's child on regression.
		_ = unix.Close(writer)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Grep did not exit even after the FIFO writer closed")
		}
		t.Fatal("Grep waited for EOF after caller cancellation")
	}
}
