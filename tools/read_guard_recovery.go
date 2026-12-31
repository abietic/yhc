package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	maxReadGuardFileBytes  = 4 << 20
	maxReadGuardEntries    = 1024
	maxReadGuardTotalBytes = 64 << 20
)

var ErrReadGuardRecovery = errors.New("file read guard state is incomplete or changed")

type ReadGuardEntry struct {
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	IsPartial bool   `json:"is_partial"`
}

func (entry *ReadGuardEntry) UnmarshalJSON(raw []byte) error {
	var value struct {
		Path      *string `json:"path"`
		SHA256    *string `json:"sha256"`
		Size      *int64  `json:"size"`
		IsPartial *bool   `json:"is_partial"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&value) != nil || decoder.Decode(new(any)) != io.EOF || value.Path == nil || value.SHA256 == nil || value.Size == nil || value.IsPartial == nil {
		return ErrReadGuardRecovery
	}
	*entry = ReadGuardEntry{Path: *value.Path, SHA256: *value.SHA256, Size: *value.Size, IsPartial: *value.IsPartial}
	return nil
}

type ReadGuardSnapshot struct {
	Version int              `json:"version"`
	CWD     string           `json:"cwd"`
	Entries []ReadGuardEntry `json:"entries"`
}

type ReadGuardCapture struct {
	Version  int                `json:"version"`
	Complete bool               `json:"complete"`
	Snapshot *ReadGuardSnapshot `json:"snapshot,omitempty"`
}

type fileReadGuardsContextKey struct{}

// NewFileReadGuards creates an isolated owner. Existing callers continue using
// the process-global legacy guard unless they explicitly bind this owner.
func NewFileReadGuards() *FileReadGuards { return &FileReadGuards{m: make(map[string]*ReadFileEntry)} }

func WithFileReadGuards(ctx context.Context, guards *FileReadGuards) context.Context {
	return context.WithValue(ctx, fileReadGuardsContextKey{}, guards)
}

// BoundFileReadGuards returns only an explicit context owner, without the
// process-global compatibility fallback.
func BoundFileReadGuards(ctx context.Context) *FileReadGuards {
	if ctx != nil {
		if guards, ok := ctx.Value(fileReadGuardsContextKey{}).(*FileReadGuards); ok {
			return guards
		}
	}
	return nil
}

// WithDefaultFileReadGuards preserves an explicitly supplied recovery owner.
func WithDefaultFileReadGuards(ctx context.Context, guards *FileReadGuards) context.Context {
	if guards == nil || BoundFileReadGuards(ctx) != nil {
		return ctx
	}
	return WithFileReadGuards(ctx, guards)
}

// ForkFileReadGuards preserves this workspace's compatibility read credit in a
// private owner. Clearing restored paths then cannot reset another engine.
func ForkFileReadGuards(ctx context.Context, roots []string) *FileReadGuards {
	source := fileReadGuardsFromContext(ctx)
	source.RLock()
	defer source.RUnlock()
	result := NewFileReadGuards()
	result.root, result.restored = source.root, source.restored
	seen := 0
	for path, entry := range source.m {
		seen++
		if seen > maxReadGuardEntries {
			return NewFileReadGuards()
		}
		if entry == nil {
			continue
		}
		inside := false
		for _, root := range roots {
			if !filepath.IsAbs(root) {
				continue
			}
			rel, err := filepath.Rel(root, path)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				inside = true
				break
			}
		}
		if inside {
			if entry.paged && entry.pageOwner != readPageOwnerFromContext(ctx) {
				continue
			}
			copy := *entry
			copy.pages = nil
			result.m[path] = &copy
		}
	}
	return result
}

// Invalidate removes only the named paths from this explicit owner.
func (guards *FileReadGuards) Invalidate(paths ...string) {
	if guards == nil {
		return
	}
	guards.Lock()
	defer guards.Unlock()
	for _, path := range paths {
		delete(guards.m, filepath.Clean(path))
	}
	guards.revision++
}

func fileReadGuardsFromContext(ctx context.Context) *FileReadGuards {
	if ctx != nil {
		if guards, ok := ctx.Value(fileReadGuardsContextKey{}).(*FileReadGuards); ok && guards != nil {
			return guards
		}
	}
	return readFileState
}

func recordFileReadObserved(ctx context.Context, path string, partial bool, data []byte) {
	guards := fileReadGuardsFromContext(ctx)
	hash := sha256.Sum256(data)
	entry := &ReadFileEntry{Timestamp: time.Now().UnixMilli(), IsPartial: partial, sha256: hex.EncodeToString(hash[:]), size: int64(len(data))}
	guards.Lock()
	defer guards.Unlock()
	if previous := guards.m[path]; previous != nil && !previous.IsPartial && partial {
		// Preserve the exact earlier full-read evidence. A partial view of
		// changed bytes must not manufacture fresh complete-read authority.
		stamp := entry.Timestamp
		*entry = *previous
		entry.Timestamp = stamp
	}
	guards.m[path] = entry
	guards.revision++
}

func recordFileReadUnverified(ctx context.Context, path string, partial bool) {
	guards := fileReadGuardsFromContext(ctx)
	guards.Lock()
	defer guards.Unlock()
	guards.m[path] = &ReadFileEntry{Timestamp: time.Now().UnixMilli(), IsPartial: partial}
	guards.revision++
}

func hasFileBeenReadContext(ctx context.Context, path string) bool {
	_, ok := completeFileRead(ctx, path)
	return ok
}

// Return the same observation that was admitted. A concurrent Read must
// not silently substitute a newer version after this check.
func completeFileRead(ctx context.Context, path string) (ReadFileEntry, bool) {
	guards := fileReadGuardsFromContext(ctx)
	guards.RLock()
	value := guards.m[path]
	if value == nil || value.IsPartial {
		guards.RUnlock()
		return ReadFileEntry{}, false
	}
	entry, root, restored := *value, guards.root, guards.restored
	guards.RUnlock()
	if entry.paged && entry.pageOwner != readPageOwnerFromContext(ctx) {
		return ReadFileEntry{}, false
	}
	if !restored && !entry.paged {
		return entry, true
	}
	actual, err := readCurrentGuardFile(root, path, restored)
	return entry, err == nil && actual.SHA256 == entry.sha256 && actual.Size == entry.size
}

func (entry ReadFileEntry) matchesEditInput(data []byte) bool {
	// Explicit legacy RecordFileRead markers carry no byte observation.
	if entry.legacy {
		return true
	}
	if entry.size != int64(len(data)) {
		return false
	}
	hash := sha256.Sum256(data)
	return entry.sha256 == hex.EncodeToString(hash[:])
}

func readCurrentGuardFile(root, path string, restored bool) (ReadGuardEntry, error) {
	if !restored {
		var err error
		root, err = filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return ReadGuardEntry{}, err
		}
		path = filepath.Join(root, filepath.Base(path))
	}
	return readGuardFile(root, path)
}

// Snapshot verifies bytes against observations made by the actual file tools.
// It never reconstructs read credit from a path, timestamp or transcript text.
func (guards *FileReadGuards) Snapshot(cwd string) (ReadGuardSnapshot, error) {
	result := ReadGuardSnapshot{Version: 1, CWD: cwd, Entries: make([]ReadGuardEntry, 0)}
	if guards == nil || guards == readFileState {
		return result, ErrReadGuardRecovery
	}
	if readGuardRoot(cwd) != nil {
		return result, ErrReadGuardRecovery
	}
	guards.RLock()
	revision := guards.revision
	entries := make(map[string]ReadFileEntry, len(guards.m))
	for path, value := range guards.m {
		entries[path] = *value
	}
	guards.RUnlock()
	if len(entries) > maxReadGuardEntries {
		return result, ErrReadGuardRecovery
	}
	var total int64
	for path, entry := range entries {
		if entry.size < 0 || entry.size > maxReadGuardFileBytes || entry.size > maxReadGuardTotalBytes-total {
			return result, ErrReadGuardRecovery
		}
		total += entry.size
		actual, err := readGuardFile(cwd, path)
		if err != nil || actual.SHA256 != entry.sha256 || actual.Size != entry.size {
			return result, ErrReadGuardRecovery
		}
		actual.IsPartial = entry.IsPartial
		result.Entries = append(result.Entries, actual)
	}
	guards.RLock()
	changed := revision != guards.revision
	guards.RUnlock()
	if changed {
		return result, ErrReadGuardRecovery
	}
	slices.SortFunc(result.Entries, func(a, b ReadGuardEntry) int { return strings.Compare(a.Path, b.Path) })
	return result, nil
}

// RestoreFileReadGuards validates the whole snapshot before creating a new
// owner. It never merges with or mutates an existing/global guard map.
func RestoreFileReadGuards(snapshot ReadGuardSnapshot) (*FileReadGuards, error) {
	return RestoreFileReadGuardsExcluding(snapshot, nil)
}

// RestoreFileReadGuardsExcluding discards observations invalidated by a verified
// workspace restore. Every original entry is schema checked; excluded paths get
// no read credit. All retained entries still require exact current file bytes.
func RestoreFileReadGuardsExcluding(snapshot ReadGuardSnapshot, invalidated []string) (*FileReadGuards, error) {
	if snapshot.Version != 1 || snapshot.Entries == nil || len(snapshot.Entries) > maxReadGuardEntries || len(invalidated) > maxReadGuardEntries {
		return nil, ErrReadGuardRecovery
	}
	state := NewFileReadGuards()
	state.root, state.restored = snapshot.CWD, true
	previous := ""
	var total int64
	excluded := make(map[string]bool, len(invalidated))
	for _, path := range invalidated {
		if !validReadGuardRelative(path) {
			return nil, ErrReadGuardRecovery
		}
		excluded[path] = true
	}
	for _, entry := range snapshot.Entries {
		digest, hashErr := hex.DecodeString(entry.SHA256)
		if !validReadGuardRelative(entry.Path) || hashErr != nil || len(digest) != sha256.Size || hex.EncodeToString(digest) != entry.SHA256 || entry.Path <= previous || entry.Size < 0 || entry.Size > maxReadGuardFileBytes || entry.Size > maxReadGuardTotalBytes-total {
			return nil, ErrReadGuardRecovery
		}
		total += entry.Size
		previous = entry.Path
		if excluded[entry.Path] {
			continue
		}
		path := filepath.Join(snapshot.CWD, entry.Path)
		actual, err := readGuardFile(snapshot.CWD, path)
		if err != nil || actual.Path != entry.Path || actual.SHA256 != entry.SHA256 || actual.Size != entry.Size {
			return nil, ErrReadGuardRecovery
		}
		state.m[path] = &ReadFileEntry{Timestamp: time.Now().UnixMilli(), IsPartial: entry.IsPartial, sha256: entry.SHA256, size: entry.Size}
	}
	// Empty snapshots still require a canonical existing root.
	if err := readGuardRoot(snapshot.CWD); err != nil {
		return nil, err
	}
	return state, nil
}

func validReadGuardRelative(path string) bool {
	return path != "" && path != "." && path != ".." && !strings.ContainsRune(path, 0) && !filepath.IsAbs(path) && filepath.ToSlash(filepath.Clean(filepath.FromSlash(path))) == path && !strings.HasPrefix(path, "../")
}

func readGuardRoot(cwd string) error {
	canonical, err := filepath.EvalSymlinks(cwd)
	if err != nil || !filepath.IsAbs(cwd) || filepath.Clean(cwd) != cwd || canonical != cwd {
		return ErrReadGuardRecovery
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return ErrReadGuardRecovery
	}
	return nil
}

func readGuardFile(cwd, path string) (ReadGuardEntry, error) {
	var result ReadGuardEntry
	if readGuardRoot(cwd) != nil || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return result, ErrReadGuardRecovery
	}
	relative, err := filepath.Rel(cwd, path)
	if err != nil || relative == "." || relative == ".." || filepath.IsAbs(relative) || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return result, ErrReadGuardRecovery
	}
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return result, ErrReadGuardRecovery
	}
	defer root.Close() //nolint:errcheck // Read-only pinned root.
	parts := strings.Split(relative, string(filepath.Separator))
	for index := range parts {
		info, err := root.Lstat(filepath.Join(parts[:index+1]...))
		if err != nil || info.Mode()&os.ModeSymlink != 0 || index == len(parts)-1 && !info.Mode().IsRegular() || index < len(parts)-1 && !info.IsDir() {
			return result, ErrReadGuardRecovery
		}
	}
	file, err := openReadGuardFile(root, relative)
	if err != nil {
		return result, ErrReadGuardRecovery
	}
	defer file.Close() //nolint:errcheck // Read-only file, contents validated below.
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() > maxReadGuardFileBytes || !readGuardSingleOwner(file) {
		return result, ErrReadGuardRecovery
	}
	data, err := io.ReadAll(io.LimitReader(file, maxReadGuardFileBytes+1))
	after, statErr := root.Lstat(relative)
	if err != nil || statErr != nil || !os.SameFile(before, after) || before.Size() != int64(len(data)) || after.Size() != before.Size() || !before.ModTime().Equal(after.ModTime()) {
		return result, ErrReadGuardRecovery
	}
	hash := sha256.Sum256(data)
	return ReadGuardEntry{Path: filepath.ToSlash(relative), Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:])}, nil
}
