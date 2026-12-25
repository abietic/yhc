package appserver

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
)

// The transport callback, an explicit disconnect and session teardown can
// all see the same mount. Only the original directory belongs to it.
type controlDirectory struct {
	path     string
	identity os.FileInfo
	mu       sync.Mutex
	released bool
}

var errControlCleanup = errors.New("private control directory cleanup not confirmed")

func reserveControlDirectory(parent string) (*controlDirectory, error) {
	path, err := os.MkdirTemp(parent, "yhc-b-")
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errControlCleanup
	}
	if runtime.GOOS == "windows" {
		// Lstat can defer reading the file ID until the first SameFile,
		// by which time the path may belong to a different directory.
		dir, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		opened, err := dir.Stat()
		_ = dir.Close()
		if err != nil || !opened.IsDir() || !os.SameFile(info, opened) {
			return nil, errControlCleanup
		}
		info = opened
	}
	return &controlDirectory{path: path, identity: info}, nil
}

func (d *controlDirectory) release() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.released {
		return nil
	}
	if err := d.drain(d.retire); err != nil {
		// Filesystem errors can include local paths. Don't send them to clients.
		return errControlCleanup
	}
	d.released = true
	return nil
}

// The isolated browser's guardian can finish profile writes while the MCP
// transport is closing. Retry only transient contention on this same mount.
// Normal teardown has no delay. Use a rooted handle for recursive work.
func (d *controlDirectory) drain(removeDir func(string) error) error {
	for attempt := 0; ; attempt++ {
		err := d.sweep(removeDir)
		if err == nil || attempt == 5 || !(errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EBUSY)) {
			return err
		}
		time.Sleep((10 * time.Millisecond) << attempt)
	}
}

func (d *controlDirectory) sweep(removeDir func(string) error) error {
	current, err := os.Lstat(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !current.IsDir() || !os.SameFile(d.identity, current) {
		return errControlCleanup
	}
	// Windows opens the root without delete sharing. Close the handle
	// before trying to rename the directory on any platform.
	if err := d.removeContents(); err != nil {
		return err
	}
	current, err = os.Lstat(d.path)
	if err != nil || !current.IsDir() || !os.SameFile(d.identity, current) {
		return errControlCleanup
	}
	return removeDir(d.path)
}

func (d *controlDirectory) removeContents() error {
	root, err := os.OpenRoot(d.path)
	if err != nil {
		return err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(d.identity, opened) {
		return errControlCleanup
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := root.RemoveAll(entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

// Claim the final name before unlinking. The public socket path can be
// replaced even after sweep's last Lstat. Revalidate what actually moved,
// and never overwrite another entry while rolling back a failed removal.
func (d *controlDirectory) retire(path string) error {
	claimed := path + "-" + uuid.NewString()
	if err := renameControlExclusive(path, claimed); err != nil {
		return err
	}
	info, err := os.Lstat(claimed)
	if err != nil || !info.IsDir() || !os.SameFile(d.identity, info) {
		_ = renameControlExclusive(claimed, path)
		return errControlCleanup
	}
	if err := os.Remove(claimed); err != nil {
		if renameControlExclusive(claimed, path) != nil {
			// A new entry now owns the advertised path. Only retry our own claim.
			d.path = claimed
			return errControlCleanup
		}
		return err
	}
	return nil
}
