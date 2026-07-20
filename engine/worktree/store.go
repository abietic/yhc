package worktree

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var storeLockRegistry sync.Map

var validRecordID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type Store struct {
	root string
	mu   *sync.Mutex
}

func NewStore(root string) *Store {
	clean := filepath.Clean(root)
	value, _ := storeLockRegistry.LoadOrStore(clean, &sync.Mutex{})
	return &Store{root: clean, mu: value.(*sync.Mutex)}
}

func (s *Store) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

func (s *Store) Create(ctx context.Context, record Record) (Record, error) {
	if s == nil {
		return Record{}, errors.New("worktree: nil record store")
	}
	if err := record.Validate(); err != nil {
		return Record{}, err
	}
	if err := validateRecordID(record.ID); err != nil {
		return Record{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := contextError(ctx); err != nil {
		return Record{}, err
	}
	path := s.recordPath(record.ID)
	if _, err := os.Lstat(path); err == nil {
		return Record{}, fmt.Errorf("worktree: record %q already exists: %w", record.ID, os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Record{}, err
	}
	if err := writeRecordAtomic(path, record); err != nil {
		return Record{}, err
	}
	return record, nil
}

func (s *Store) Get(ctx context.Context, id string) (Record, bool, error) {
	if s == nil {
		return Record{}, false, errors.New("worktree: nil record store")
	}
	if err := validateRecordID(id); err != nil {
		return Record{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := contextError(ctx); err != nil {
		return Record{}, false, err
	}
	return s.readLocked(id)
}

func (s *Store) Update(
	ctx context.Context,
	id string,
	mutate func(Record) (Record, error),
) (Record, error) {
	if s == nil {
		return Record{}, errors.New("worktree: nil record store")
	}
	if mutate == nil {
		return Record{}, errors.New("worktree: record mutation is required")
	}
	if err := validateRecordID(id); err != nil {
		return Record{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := contextError(ctx); err != nil {
		return Record{}, err
	}
	current, found, err := s.readLocked(id)
	if err != nil {
		return Record{}, err
	}
	if !found {
		return Record{}, fmt.Errorf("worktree: record %q not found: %w", id, os.ErrNotExist)
	}
	next, err := mutate(current)
	if err != nil {
		return Record{}, err
	}
	if next.ID != current.ID || !next.Owner.Equal(current.Owner) ||
		next.Version != current.Version || next.CreatedAt != current.CreatedAt {
		return Record{}, errors.New("worktree: immutable record identity changed")
	}
	if next.Revision != current.Revision+1 {
		return Record{}, fmt.Errorf(
			"worktree: record %q revision %d, want %d",
			id,
			next.Revision,
			current.Revision+1,
		)
	}
	if err := next.Validate(); err != nil {
		return Record{}, err
	}
	if err := writeRecordAtomic(s.recordPath(id), next); err != nil {
		return Record{}, err
	}
	return next, nil
}

func (s *Store) readLocked(id string) (Record, bool, error) {
	data, err := os.ReadFile(s.recordPath(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Record{}, false, nil
		}
		return Record{}, false, err
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, false, fmt.Errorf("worktree: decode record %q: %w", id, err)
	}
	if err := record.Validate(); err != nil {
		return Record{}, false, fmt.Errorf("worktree: validate record %q: %w", id, err)
	}
	if record.ID != id {
		return Record{}, false, fmt.Errorf(
			"worktree: record filename %q contains identity %q",
			id,
			record.ID,
		)
	}
	return record, true, nil
}

func (s *Store) recordPath(id string) string {
	return filepath.Join(s.root, id+".json")
}

func validateRecordID(id string) error {
	if strings.TrimSpace(id) != id || !validRecordID.MatchString(id) {
		return fmt.Errorf("worktree: invalid record ID %q", id)
	}
	return nil
}

func contextError(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

func writeRecordAtomic(path string, record Record) (retErr error) {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("worktree: encode record: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("worktree: create record directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("worktree: create record temp file: %w", err)
	}
	tempPath := temp.Name()
	defer func() {
		if retErr != nil {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := replaceRecordFile(tempPath, path); err != nil {
		return fmt.Errorf("worktree: commit record: %w", err)
	}
	return nil
}
