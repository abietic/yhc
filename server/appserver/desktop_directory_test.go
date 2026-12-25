package appserver

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestDisconnectDoesNotDeleteReplacedControlDirectory(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS desktop peer")
	}
	h := newCapabilityHost(t)
	installCapabilityPeers(t, h)
	b := h.call("owned-session", "browser-use", "POST", chatBrowserRequest{Kind: "preview", Port: 4173}, 202)
	h.wait("browser-use", "active")
	saved := b.Directory + ".saved"
	if err := os.Rename(b.Directory, saved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(saved) })
	if err := os.Mkdir(b.Directory, 0o700); err != nil {
		t.Fatal(err)
	}
	guard := filepath.Join(b.Directory, "replacement")
	if err := os.WriteFile(guard, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(guard); _ = os.Remove(b.Directory) })
	response := doJSON(t, h.base+"owned-session/capabilities/browser-use", "task-explorer-token", "DELETE", chatBrowserRequest{ID: b.ID})
	defer response.Body.Close()
	if _, err := os.Stat(guard); err != nil {
		t.Fatalf("deleted a replacement: %v", err)
	}
	if response.StatusCode != 503 {
		t.Fatalf("unconfirmed cleanup reported %d", response.StatusCode)
	}
	if state := h.call("owned-session", "browser-use", "GET", nil, 200).State; state != "unavailable" {
		t.Fatalf("state %q", state)
	}
	if err := os.Remove(guard); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(b.Directory); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(saved, b.Directory); err != nil {
		t.Fatal(err)
	}
	h.call("owned-session", "browser-use", "DELETE", chatBrowserRequest{ID: b.ID}, 200)
	if _, err := os.Lstat(b.Directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("original not released")
	}
}

// Insert a late write between enumeration and rmdir without relying on a
// scheduler race. Also verify a second cleanup cannot touch a reused path.
func TestControlDirectoryLateProfileWrite(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private desktop sockets")
	}
	parent := t.TempDir()
	d, err := reserveControlDirectory(parent)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(parent, "unrelated")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	err = d.drain(func(path string) error {
		attempts++
		if attempts == 1 {
			if err := os.Symlink(target, filepath.Join(path, "late")); err != nil {
				t.Fatal(err)
			}
		}
		return d.retire(path)
	})
	if err != nil || attempts != 2 {
		t.Fatalf("attempts %d: %v", attempts, err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
	if err := d.release(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d.path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := d.release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.path); err != nil {
		t.Fatal(err)
	}
}

func TestControlDirectoryReplacedBeforeFirstRelease(t *testing.T) {
	d, err := reserveControlDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Do not call SameFile before the swap. On Windows that can populate
	// a lazy file ID and hide an ownership bug in the first cleanup.
	saved := d.path + ".saved"
	if err := os.Rename(d.path, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d.path, 0o700); err != nil {
		t.Fatal(err)
	}
	guard := filepath.Join(d.path, "replacement")
	if err := os.WriteFile(guard, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	releaseErr := d.release()
	if data, err := os.ReadFile(guard); err != nil || string(data) != "keep" {
		t.Fatalf("replacement changed: %q, %v", data, err)
	}
	if !errors.Is(releaseErr, errControlCleanup) {
		t.Fatalf("release accepted a replacement: %v", releaseErr)
	}
	if err := os.Rename(d.path, d.path+".other"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(saved, d.path); err != nil {
		t.Fatal(err)
	}
	if err := d.release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(d.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original directory not released: %v", err)
	}
}

func TestControlDirectoryRetryChecksIdentityAndError(t *testing.T) {
	d, err := reserveControlDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := d.drain(func(string) error { n++; return os.ErrPermission }); !errors.Is(err, os.ErrPermission) || n != 1 {
		t.Fatal("retried permanent error")
	}
	err = d.drain(func(path string) error {
		if err := os.Rename(path, path+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return syscall.ENOTEMPTY
	})
	if !errors.Is(err, errControlCleanup) {
		t.Fatalf("accepted a new directory: %v", err)
	}
	if _, err := os.Stat(d.path); err != nil {
		t.Fatal(err)
	}
}

func TestControlDirectoryConcurrentTeardown(t *testing.T) {
	d, err := reserveControlDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 3)
	for range 3 {
		go func() { done <- d.release() }()
	}
	for range 3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(d.path); !os.IsNotExist(err) {
		t.Fatal("directory remained")
	}
}

func TestControlDirectoryReplacedAtFinalRemove(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private desktop sockets")
	}
	d, err := reserveControlDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var replacement os.FileInfo
	err = d.drain(func(path string) error {
		if err := os.Rename(path, path+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		var statErr error
		replacement, statErr = os.Lstat(path)
		if statErr != nil {
			t.Fatal(statErr)
		}
		return d.retire(path)
	})
	after, statErr := os.Lstat(d.path)
	if !errors.Is(err, errControlCleanup) || statErr != nil || !os.SameFile(replacement, after) {
		t.Fatalf("replacement lost or counted as success: %v %v", err, statErr)
	}
}

func TestControlDirectoryPermanentContention(t *testing.T) {
	d, err := reserveControlDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	err = d.drain(func(string) error { attempts++; return syscall.EBUSY })
	if !errors.Is(err, syscall.EBUSY) || attempts != 6 {
		t.Fatalf("attempts %d, %v", attempts, err)
	}
}
