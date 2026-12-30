//go:build unix

package appserver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestValidateCWDInspectsMetadataWithoutOpeningInput(t *testing.T) {
	root := t.TempDir()
	fifo := filepath.Join(root, "pipe")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := validateCWD(fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("accepted a pipe as a working directory")
		}
	case <-time.After(3 * time.Second):
		// Release a blocked reader before the test returns.
		if f, err := os.OpenFile(fifo, os.O_RDWR|unix.O_NONBLOCK, 0); err == nil {
			_ = f.Close()
		}
		t.Fatal("directory validation tried to read the pipe")
	}
	dir := filepath.Join(root, "search-only")
	if err := os.Mkdir(dir, 0o111); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if _, err := validateCWD(dir); err != nil {
		t.Fatalf("metadata check required directory listing: %v", err)
	}
}
