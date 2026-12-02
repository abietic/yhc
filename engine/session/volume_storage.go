package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/abietic/yhc/engine/transcript"
)

// VolumeTransaction hydrates one private JSONL projection, runs apply while
// the provider holds its transaction, then commits or aborts that projection.
// It must not invoke apply after returning an error.
type VolumeTransaction = transcript.VolumeTransaction

// NewVolumeStorage adapts a versioned external volume to the complete session
// Storage contract. The host still owns the JSONL codec. A selected volume owns
// the private projection rooted below every logical transcript directory.
func NewVolumeStorage(name string, transact VolumeTransaction) Storage {
	if transact == nil {
		transact = func(context.Context, string, bool, func() error) error {
			return errors.New("session volume transaction is required")
		}
	}
	return volumeStorage{name: name, transact: transact}
}

type volumeStorage struct {
	name     string
	transact VolumeTransaction
	base     jsonlStorage
}

func (s volumeStorage) OpenRecorder(sessionID, dir string) (*transcript.Recorder, error) {
	if !isValidSessionFileID(sessionID) {
		return nil, errors.New("session ID is invalid")
	}
	physical, err := s.volumeDir(dir)
	if err != nil {
		return nil, err
	}
	// NewTransactionalRecorder preserves dir as the caller-visible identity and
	// directs every durable journal action through the provider transaction.
	return transcript.NewTransactionalRecorder(sessionID, dir, physical, s.transact)
}

func (s volumeStorage) Query(query SessionQuery) (page *SessionPage, err error) {
	query, physicalRoots, err := s.queryRoots(query)
	if err != nil {
		return nil, err
	}
	err = s.withRoots(physicalRoots, func() error {
		page, err = querySessionsWithRoots(query, physicalRoots)
		return err
	})
	return page, err
}

func (s volumeStorage) Resolve(query SessionQuery, id string) (info SessionInfo, err error) {
	id = strings.TrimSpace(id)
	if !isValidSessionFileID(id) {
		return SessionInfo{}, errors.New("invalid session ID")
	}
	_, physicalRoots, err := s.queryRoots(query)
	if err != nil {
		return SessionInfo{}, err
	}
	err = s.withRoots(physicalRoots, func() error {
		info, err = resolveSessionWithRoots(id, physicalRoots)
		return err
	})
	return info, err
}

func (s volumeStorage) InspectRecent(info SessionInfo, limit int) (result *transcript.RecentResult, err error) {
	err = s.withInfo(context.Background(), info, false, func() error { result, err = s.base.InspectRecent(info, limit); return err })
	return result, err
}

func (s volumeStorage) InspectFull(info SessionInfo) (result *transcript.LoadResult, err error) {
	err = s.withInfo(context.Background(), info, false, func() error { result, err = s.base.InspectFull(info); return err })
	return result, err
}

func (s volumeStorage) Export(opts ExportOptions) (result *ExportResult, err error) {
	if !isValidSessionFileID(opts.SessionID) {
		return nil, errors.New("invalid session ID")
	}
	dir, err := s.optionDir(opts.Dir, opts.ProjectDir)
	if err != nil {
		return nil, err
	}
	opts.Dir = dir
	err = s.transact(context.Background(), dir, false, func() error { result, err = s.base.Export(opts); return err })
	return result, err
}

func (s volumeStorage) Replay(ctx context.Context, opts ResumeOptions) (result *SessionReplaySnapshot, err error) {
	if opts.SessionID != "" && !isValidSessionFileID(opts.SessionID) {
		return nil, errors.New("invalid session ID")
	}
	opts, dir, err := s.resumeOptions(opts)
	if err != nil {
		return nil, err
	}
	err = s.transact(ctx, dir, false, func() error { result, err = s.base.Replay(ctx, opts); return err })
	return result, err
}

func (s volumeStorage) Resume(ctx context.Context, opts ResumeOptions) (result *ResumedSession, err error) {
	if opts.SessionID != "" && !isValidSessionFileID(opts.SessionID) {
		return nil, errors.New("invalid session ID")
	}
	opts, dir, err := s.resumeOptions(opts)
	if err != nil {
		return nil, err
	}
	err = s.transact(ctx, dir, false, func() error { result, err = s.base.Resume(ctx, opts); return err })
	return result, err
}

func (s volumeStorage) Fork(opts BranchOptions) (result *BranchResult, err error) {
	if !isValidSessionFileID(opts.SourceSessionID) || (opts.NewSessionID != "" && !isValidSessionFileID(opts.NewSessionID)) {
		return nil, errors.New("invalid session ID")
	}
	dir, err := s.optionDir(opts.Dir, opts.ProjectDir)
	if err != nil {
		return nil, err
	}
	opts.Dir = dir
	err = s.transact(opts.Context, dir, true, func() error { result, err = s.base.Fork(opts); return err })
	return result, err
}

func (s volumeStorage) Delete(opts DeleteOptions) (result *DeleteResult, err error) {
	dir, err := s.optionDir(opts.Dir, opts.ProjectDir)
	if err != nil {
		return nil, err
	}
	opts.Dir = dir
	opts.transcriptOnly = true
	ctx := context.Background()
	err = s.transact(ctx, dir, true, func() error { result, err = s.base.Delete(opts); return err })
	if err != nil {
		return nil, err
	}
	opts.transcriptOnly, opts.cleanupOnly = false, true
	var cleaned *DeleteResult
	err = s.transact(ctx, dir, false, func() error { cleaned, err = s.base.Delete(opts); return err })
	if cleaned != nil {
		cleaned.TranscriptRemoved = result.TranscriptRemoved
		cleaned.BytesFreed = result.BytesFreed
		cleaned.ParentUpdated = result.ParentUpdated
		result = cleaned
	}
	if err != nil && !errors.Is(err, ErrSessionCleanupPending) {
		err = &CleanupPendingError{SessionID: opts.SessionID, Cause: err}
	}
	return result, err
}

func (s volumeStorage) ListBranches(parentID, dir string) (result []string, err error) {
	dir, err = s.volumeDir(dir)
	if err != nil {
		return nil, err
	}
	err = s.transact(context.Background(), dir, false, func() error { result, err = s.base.ListBranches(parentID, dir); return err })
	return result, err
}

func (s volumeStorage) AdmitResume(ctx context.Context, request ResumeAdmissionRequest) (SessionInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return SessionInfo{}, err
	}
	if strings.TrimSpace(request.CWD) == "" {
		return SessionInfo{}, errors.New("session resume CWD is invalid")
	}
	cwd, err := canonicalPath(request.CWD)
	if err != nil {
		return SessionInfo{}, err
	}
	logical := GetSessionDir(cwd)
	info, err := s.Resolve(SessionQuery{Scope: SessionScopeCWD, CWD: cwd, TranscriptDir: logical, CatalogPath: request.CatalogPath, LegacyCatalogPath: request.LegacyCatalogPath}, request.SessionID)
	if err != nil {
		return SessionInfo{}, fmt.Errorf("resolve session %s: %w", request.SessionID, err)
	}
	if err := s.AdmitResolved(ctx, ResolvedResumeAdmissionRequest{Info: info, CatalogPath: request.CatalogPath, UserRoots: request.UserRoots}); err != nil {
		return SessionInfo{}, err
	}
	canonical, err := s.volumeDir(logical)
	if err != nil || !samePath(info.TranscriptDir, canonical) || !samePath(info.sourceCWD, cwd) {
		return SessionInfo{}, importUnsafe(errors.New("session resume source is not canonical"))
	}
	return info, nil
}

func (s volumeStorage) AdmitResolved(ctx context.Context, request ResolvedResumeAdmissionRequest) error {
	return s.withInfo(ctx, request.Info, false, func() error { return s.base.AdmitResolved(ctx, request) })
}

func (s volumeStorage) DiscardFork(branch BranchResult, parentID, operationID string) (removed bool, err error) {
	dir, err := s.physicalDir(filepath.Dir(branch.TranscriptPath))
	if err != nil {
		return false, err
	}
	err = s.transact(context.Background(), dir, true, func() error { removed, err = s.base.DiscardFork(branch, parentID, operationID); return err })
	return removed && err == nil, err
}

func (s volumeStorage) ValidateMessagePage(path string, page *transcript.MessagePageResult) (err error) {
	dir, err := s.transcriptDirectory(path)
	if err != nil {
		return err
	}
	return s.transact(context.Background(), dir, false, func() error { return s.base.ValidateMessagePage(path, page) })
}

func (s volumeStorage) LoadMessagePage(request transcript.MessagePageRequest) (result *transcript.MessagePageResult, err error) {
	dir, err := s.transcriptDirectory(request.Path)
	if err != nil {
		return nil, err
	}
	err = s.transact(context.Background(), dir, false, func() error { result, err = s.base.LoadMessagePage(request); return err })
	return result, err
}

func (s volumeStorage) RecoveryCandidates(dir string, limit int) (result []RecoveryCandidate, warnings []string, err error) {
	dir, err = s.volumeDir(dir)
	if err != nil {
		return nil, nil, err
	}
	err = s.transact(context.Background(), dir, false, func() error { result, warnings, err = s.base.RecoveryCandidates(dir, limit); return err })
	return result, warnings, err
}

func (s volumeStorage) resumeOptions(opts ResumeOptions) (ResumeOptions, string, error) {
	logical := opts.SessionDir
	if logical == "" {
		logical = GetSessionDir(opts.ProjectDir)
	}
	physical, err := s.volumeDir(logical)
	if err != nil {
		return opts, "", err
	}
	opts.SessionDir = physical
	return opts, physical, nil
}

func (s volumeStorage) optionDir(dir, project string) (string, error) {
	if dir == "" {
		dir = GetSessionDir(project)
	}
	return s.volumeDir(dir)
}

func (s volumeStorage) withInfo(ctx context.Context, info SessionInfo, write bool, apply func() error) error {
	if !isValidSessionFileID(info.SessionID) || filepath.Base(info.TranscriptPath) != info.SessionID+".jsonl" {
		return errors.New("session info does not identify a valid volume transcript")
	}
	dir, err := s.physicalDir(filepath.Dir(info.TranscriptPath))
	if err != nil {
		return err
	}
	if info.TranscriptDir != "" && !samePath(dir, info.TranscriptDir) {
		return errors.New("inconsistent session transcript directory")
	}
	return s.transact(ctx, dir, write, apply)
}

// projectQueryRoots already de-duplicates provider directories. Always acquire
// them in a common order, including when the caller's active root changes.
func (s volumeStorage) withRoots(roots []sessionQueryRoot, apply func() error) error {
	dirs := make([]string, len(roots))
	for i, root := range roots {
		dirs[i] = root.TranscriptDir
	}
	sort.Strings(dirs)
	var enter func(int) error
	enter = func(i int) error {
		if i == len(dirs) {
			return apply()
		}
		return s.transact(context.Background(), dirs[i], false, func() error { return enter(i + 1) })
	}
	return enter(0)
}

func (s volumeStorage) volumeDir(dir string) (string, error) {
	return VolumeDirectory(s.name, dir)
}

func (s volumeStorage) transcriptDirectory(path string) (string, error) {
	id, ok := strings.CutSuffix(filepath.Base(path), ".jsonl")
	if !ok || !isValidSessionFileID(id) || filepath.Clean(path) != path {
		return "", errors.New("invalid projected transcript path")
	}
	return s.physicalDir(filepath.Dir(path))
}

func (s volumeStorage) physicalDir(dir string) (string, error) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if !filepath.IsAbs(dir) || filepath.Base(dir) != s.name || filepath.Base(filepath.Dir(dir)) != ".yhc-storage" || containsVolumeMarker(filepath.Dir(filepath.Dir(dir))) {
		return "", errors.New("session path is outside the selected volume")
	}
	return dir, nil
}

func containsVolumeMarker(path string) bool {
	for {
		if filepath.Base(path) == ".yhc-storage" {
			return true
		}
		next := filepath.Dir(path)
		if next == path {
			return false
		}
		path = next
	}
}

// VolumeDirectory returns the provider-owned projection directory for a
// logical transcript directory. It accepts the exact directory it returned on
// an earlier call, which lets callers retain physical file identity across
// recorder, paging, and sidecar operations. Other provider namespaces fail
// closed instead of falling back to the host JSONL root.
func VolumeDirectory(name, dir string) (string, error) {
	name = strings.TrimSpace(name)
	if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:\x00") || filepath.Base(name) != name || name == "." || name == ".yhc-storage" {
		return "", errors.New("session volume name is invalid")
	}
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "." || dir == "" || !filepath.IsAbs(dir) {
		return "", errors.New("session volume directory is invalid")
	}
	if filepath.Base(dir) == name && filepath.Base(filepath.Dir(dir)) == ".yhc-storage" && !containsVolumeMarker(filepath.Dir(filepath.Dir(dir))) {
		return dir, nil
	}
	if containsVolumeMarker(dir) {
		return "", errors.New("session directory belongs to another volume")
	}
	return filepath.Join(dir, ".yhc-storage", name), nil
}

func (s volumeStorage) queryRoots(query SessionQuery) (SessionQuery, []sessionQueryRoot, error) {
	query = normalizeSessionQuery(query)
	roots, err := querySessionRoots(query)
	if err != nil {
		return query, nil, err
	}
	if query.TranscriptDir == "" {
		query.TranscriptDir = GetSessionDir(query.CWD)
	}
	query.TranscriptDir, err = s.volumeDir(query.TranscriptDir)
	if err != nil {
		return query, nil, err
	}
	physical, err := s.projectQueryRoots(query, roots)
	return query, physical, err
}

func (s volumeStorage) projectQueryRoots(query SessionQuery, roots []sessionQueryRoot) ([]sessionQueryRoot, error) {
	activeLogical := query.TranscriptDir
	if physical, err := s.physicalDir(activeLogical); err == nil {
		activeLogical = filepath.Dir(filepath.Dir(physical))
	}
	activeLogical = filepath.Clean(activeLogical)
	physicalRoots := make([]sessionQueryRoot, 0, len(roots))
	seen := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		physical, err := s.volumeDir(root.TranscriptDir)
		if err != nil {
			return nil, err
		}
		// Catalog roots can name projects where this provider has never been
		// selected. Do not start a provider or create an empty DB merely while
		// listing another project. The active root remains eligible for first use.
		if !samePath(root.TranscriptDir, activeLogical) {
			if _, statErr := os.Stat(physical); errors.Is(statErr, os.ErrNotExist) {
				continue
			} else if statErr != nil {
				return nil, fmt.Errorf("stat session volume root: %w", statErr)
			}
		}
		if _, exists := seen[physical]; exists {
			continue
		}
		seen[physical] = struct{}{}
		root.TranscriptDir = physical
		physicalRoots = append(physicalRoots, root)
	}
	return physicalRoots, nil
}
