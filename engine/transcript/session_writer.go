package transcript

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/abietic/yhc/engine/internal/filelease"
)

// BindSessionWriter lets a session lend its lease to its recorder for the
// duration of a turn, restore or checkpoint. Release the binding before the
// lease. A journal that manages its own storage keeps its existing contract.
func (r *Recorder) BindSessionWriter(lease *filelease.EmptyLock) (func(), error) {
	if r == nil || lease == nil {
		return func() {}, nil
	}
	if !lease.ValidFor(r.Path() + filelease.RuntimeInputLockSuffix) {
		return nil, ErrTranscriptRevisionChanged
	}
	if r.journal != nil {
		if j, ok := r.journal.(interface {
			BindSessionWriter(*filelease.EmptyLock) (func(), error)
		}); ok {
			return j.BindSessionWriter(lease)
		}
		return func() {}, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writer != nil {
		return nil, filelease.ErrBusy
	}
	r.writer = lease
	r.writerEnd = -1
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.writer = nil
		r.writerEnd = 0
	}, nil
}

func (r *Recorder) writerEndChangedLocked(size int64) bool {
	return r.writer != nil && r.writerEnd >= 0 && size != r.writerEnd
}

// Check under the rewrite gate, after the provider hydrated its projection.
// A SQLite transaction may replace the inode on each read.
func (r *Recorder) checkRewriteSourceLocked() error {
	if r.writer == nil || r.writerEnd < 0 {
		return nil
	}
	info, err := os.Stat(r.Path())
	if errors.Is(err, os.ErrNotExist) || (err == nil && r.writerEndChangedLocked(info.Size())) {
		return ErrTranscriptRevisionChanged
	}
	return err
}

func (r *Recorder) rememberRewriteEndLocked() error {
	if r.writer == nil {
		return nil
	}
	info, err := os.Stat(r.Path())
	if err != nil {
		return &DurabilityUncertainError{Operation: "verify rewritten transcript length", Err: err}
	}
	r.writerEnd = info.Size()
	return nil
}

func (j *transactionalJournal) BindSessionWriter(lease *filelease.EmptyLock) (func(), error) {
	return j.native.BindSessionWriter(lease)
}

// Acquire before opening a file or repairing its tail. The descriptor and
// publication locks alone cannot exclude a different host between appends.
func (r *Recorder) holdWriterLocked() (func(), error) {
	if r.Path() == "" {
		return func() {}, nil
	}
	path := r.Path() + filelease.RuntimeInputLockSuffix
	if r.writer != nil {
		if !r.writer.ValidFor(path) {
			return nil, ErrTranscriptRevisionChanged
		}
		return func() {}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lock, err := filelease.TryEmpty(path)
	if err != nil {
		return nil, err
	}
	return lock.Close, nil
}

func (r *Recorder) openForAppendLocked() (func(), error) {
	release, err := r.holdWriterLocked()
	if err != nil {
		return nil, err
	}
	if err := r.ensureFileOpen(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}
