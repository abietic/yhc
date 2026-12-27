package filelease

import (
	"errors"
	"fmt"
	"os"
	"runtime"
)

// The ledger, session deletion and transcript rewrites share a stable lock
// path. Locking the JSONL descriptor alone cannot serialize a rename.
const (
	RuntimeInputSuffix     = ".runtime-inputs.json"
	RuntimeInputLockSuffix = RuntimeInputSuffix + ".lock"
)

// ErrBusy means another process owns this file's lease.
var ErrBusy = errors.New("file lease is already held")

// EmptyLock guards an atomically replaced file via a stable, empty sibling.
// The lock file contains no data and can be reused after a process exits.
type EmptyLock struct {
	file *os.File
}

// TryEmpty accepts only an empty regular file. Verify the path after locking
// so an open descriptor for a now-unlinked file cannot authorize a commit.
func TryEmpty(path string) (*EmptyLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrExist) {
		info, statErr := os.Lstat(path)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() != 0 {
			return nil, errors.New("invalid lock file")
		}
		f, err = os.OpenFile(path, os.O_RDWR, 0)
	}
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	locked, err := TryExclusive(f)
	if err != nil || !locked {
		_ = f.Close()
		if err != nil {
			return nil, fmt.Errorf("acquire file lease: %w", err)
		}
		return nil, ErrBusy
	}
	lock := &EmptyLock{file: f}
	if !lock.valid() {
		lock.Close()
		return nil, errors.New("lock file was replaced")
	}
	return lock, nil
}

// ValidFor checks that a retained lease still guards the same path and inode.
func (l *EmptyLock) ValidFor(path string) bool {
	return l != nil && l.file != nil && l.file.Name() == path && l.valid()
}

func (l *EmptyLock) valid() bool {
	opened, err := l.file.Stat()
	current, statErr := os.Lstat(l.file.Name())
	return err == nil && statErr == nil && current.Mode().IsRegular() && current.Size() == 0 && os.SameFile(opened, current)
}

// Close drops only the lease. The next writer reuses the same file.
func (l *EmptyLock) Close() {
	if l.file != nil {
		_ = Unlock(l.file)
		_ = l.file.Close()
		l.file = nil
	}
}

// Remove retires the lock last, after the protected state has been deleted.
func (l *EmptyLock) Remove() error {
	if l.file == nil || !l.valid() {
		return errors.New("cannot remove a replaced lock file")
	}
	path := l.file.Name()
	if runtime.GOOS == "windows" {
		// os.OpenFile does not grant FILE_SHARE_DELETE. A concurrent open
		// after Close will prevent removal of the new owner's lock.
		l.Close()
	}
	return os.Remove(path)
}
