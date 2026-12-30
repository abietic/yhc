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

func TestProjectSessionLeaseDoesNotRequireListingWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode os.FileMode
	}{
		{"existing", 0o111},
		{"fresh", 0o311},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cwd, err := validateCWD(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(cwd, ".yhc", "transcripts")
			if tc.name == "existing" {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(cwd, tc.mode); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.Chmod(cwd, 0o700) }()
			lease, err := createProjectSessionLease(cwd, dir, "test", "first")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.close() }()
			if other, err := acquireSessionLease(dir, "test", "second"); err == nil {
				_ = other.close()
				t.Fatal("resume bypassed the live session lease")
			}
			info, err := os.Stat(cwd)
			if err != nil || info.Mode().Perm() != tc.mode {
				t.Fatal("workspace permissions changed")
			}
		})
	}
}

func TestProjectSessionLeaseRejectsRedirectedState(t *testing.T) {
	for _, name := range []string{".yhc", "transcripts"} {
		t.Run(name, func(t *testing.T) {
			cwd, err := validateCWD(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			dir := filepath.Join(cwd, ".yhc", "transcripts")
			link := filepath.Dir(dir)
			if name == "transcripts" {
				if err := os.Mkdir(link, 0o700); err != nil {
					t.Fatal(err)
				}
				link = dir
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(cwd, 0o111); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.Chmod(cwd, 0o700) }()
			if lease, err := createProjectSessionLease(cwd, dir, "test", "first"); err == nil {
				_ = lease.close()
				t.Fatal("lease followed a redirected state directory")
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatalf("outside directory changed: %v, %v", entries, err)
			}
		})
	}
}
