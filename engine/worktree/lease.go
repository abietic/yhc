package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/abietic/yhc/engine/internal/filelease"
)

// Execution keeps a managed checkout in use until its Agent finishes or the
// launch is abandoned. A snapshot of the Agent must never retain this handle.
type Execution struct {
	once    sync.Once
	service *Service
	record  Record
	lease   *filelease.EmptyLock
}

// BeginExecution pins the exact revision returned by Create or
// RecoverForContinuation before the runner publishes the new generation.
func (s *Service) BeginExecution(ctx context.Context, admitted Record) (*Execution, error) {
	if s == nil {
		return nil, errors.New("worktree: nil lifecycle service")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	record, lease, err := s.lockRecord(ctx, admitted.ID, admitted.Owner)
	if err != nil {
		return nil, err
	}
	if !sameAdmission(record, admitted) ||
		(record.State != StateReady && record.State != StateRetained && record.State != StateCleanupFailed) {
		lease.Close()
		return nil, errors.New("worktree: admission changed before execution")
	}
	// A retained checkout can acquire new edits without a record change.
	if _, err := s.recoverLocked(ctx, record, true); err != nil {
		lease.Close()
		return nil, err
	}
	return &Execution{service: s, record: record, lease: lease}, nil
}

func sameAdmission(current, admitted Record) bool {
	return current.Owner.Equal(admitted.Owner) && current.Revision == admitted.Revision &&
		current.State == admitted.State && current.CreatedAt.Equal(admitted.CreatedAt) &&
		current.Path == admitted.Path && current.Branch == admitted.Branch &&
		current.RepoRoot == admitted.RepoRoot && current.RepositoryIdentity == admitted.RepositoryIdentity &&
		current.BaseCommit == admitted.BaseCommit
}

// Close abandons an unpublished execution without removing its checkout.
func (e *Execution) Close() {
	if e != nil {
		e.once.Do(e.lease.Close)
	}
}

// Finish hands the lease directly to cleanup. Cancellation can retain the
// checkout, but must not release it while the executor still uses its CWD.
func (e *Execution) Finish(ctx context.Context) (Record, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var result Record
	err := errors.New("worktree: execution already closed")
	e.once.Do(func() {
		defer e.lease.Close()
		if !e.lease.ValidFor(e.service.lockPath(e.record.ID)) {
			err = errors.New("worktree: execution lease changed")
			return
		}
		current, found, readErr := e.service.Get(context.Background(), e.record.ID)
		if readErr != nil {
			err = readErr
			return
		}
		if !found || !sameAdmission(current, e.record) {
			err = errors.New("worktree: admission changed during execution")
			return
		}
		result, err = e.service.cleanupLocked(ctx, current, false)
	})
	return result, err
}

func (s *Service) lockRoot() string {
	return filepath.Join(filepath.Dir(s.store.Root()), "locks")
}

func (s *Service) lockPath(id string) string {
	return filepath.Join(s.lockRoot(), id+".lock")
}

func (s *Service) lockRecord(ctx context.Context, id string, owner Owner) (Record, *filelease.EmptyLock, error) {
	if err := validateRecordID(id); err != nil {
		return Record{}, nil, err
	}
	// Don't create a persistent lock file for an unknown ID. Only the read
	// under the lease may authorize a lifecycle operation.
	if _, err := os.Lstat(s.store.recordPath(id)); errors.Is(err, os.ErrNotExist) {
		return Record{}, nil, fmt.Errorf("worktree: record %q not found", id)
	} else if err != nil {
		return Record{}, nil, err
	}
	lease, err := s.lockOperation(ctx, id)
	if err != nil {
		return Record{}, nil, err
	}
	record, found, err := s.store.Get(ctx, id)
	if err == nil && !found {
		err = fmt.Errorf("worktree: record %q not found", id)
	}
	if err != nil {
		lease.Close()
		return Record{}, nil, err
	}
	if !record.Owner.Equal(owner) {
		lease.Close()
		return record, nil, errors.New("worktree: owner does not match durable record")
	}
	if record.Branch != managedBranchPrefix+record.ID || !samePath(record.Path, filepath.Join(s.managedRoot, record.ID)) {
		lease.Close()
		return Record{}, nil, errors.New("worktree: invalid managed location")
	}
	// Another process may have committed transitions since engine startup.
	// Restore the predecessor without emitting synthetic lifecycle events.
	if s.restoreSnapshot != nil {
		if err := s.restoreSnapshot(s.recoveryRecord(record)); err != nil {
			lease.Close()
			return record, nil, fmt.Errorf("worktree: restore current record: %w", err)
		}
	}
	return record, lease, nil
}

// Records are atomically replaced. Lock a stable file outside the bounded
// discovery directory and let the OS release it on process exit.
func (s *Service) lockOperation(ctx context.Context, id string) (*filelease.EmptyLock, error) {
	wait, cancel := context.WithTimeout(ctx, s.operationTimeout)
	defer cancel()
	root := s.lockRoot()
	if err := secureMkdirAll(s.projectRoot, root, 0o700); err != nil {
		return nil, categorize(ErrorCategoryValidation, "prepare worktree lock directory", err)
	}
	path := s.lockPath(id)
	for {
		if err := wait.Err(); err != nil {
			return nil, categorize(categoryForContext(wait, ctx, ErrorCategoryTimeout), "wait for worktree operation", err)
		}
		lease, err := filelease.TryEmpty(path)
		if err == nil {
			if wait.Err() != nil {
				lease.Close()
				continue
			}
			return lease, nil
		}
		if !errors.Is(err, filelease.ErrBusy) {
			return nil, categorize(ErrorCategoryPersistence, "lock worktree operation", err)
		}
		select {
		case <-wait.Done():
		case <-time.After(10 * time.Millisecond):
		}
	}
}
