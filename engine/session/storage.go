package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/transcript"
)

// Storage is the durable session boundary used by host composition. It keeps
// session actions on one selected backend while leaving the package-level
// functions as the JSONL compatibility entrypoints.
type Storage interface {
	OpenRecorder(sessionID, dir string) (*transcript.Recorder, error)
	Query(SessionQuery) (*SessionPage, error)
	Resolve(SessionQuery, string) (SessionInfo, error)
	InspectRecent(SessionInfo, int) (*transcript.RecentResult, error)
	InspectFull(SessionInfo) (*transcript.LoadResult, error)
	Export(ExportOptions) (*ExportResult, error)
	Replay(context.Context, ResumeOptions) (*SessionReplaySnapshot, error)
	Resume(context.Context, ResumeOptions) (*ResumedSession, error)
	Fork(BranchOptions) (*BranchResult, error)
	ListBranches(parentSessionID, dir string) ([]string, error)
	Delete(DeleteOptions) (*DeleteResult, error)
	AdmitResume(context.Context, ResumeAdmissionRequest) (SessionInfo, error)
	AdmitResolved(context.Context, ResolvedResumeAdmissionRequest) error
	// DiscardFork reports removal even if confirming durability subsequently fails.
	DiscardFork(branch BranchResult, parentID, operationID string) (removed bool, err error)
	ValidateMessagePage(string, *transcript.MessagePageResult) error
	LoadMessagePage(transcript.MessagePageRequest) (*transcript.MessagePageResult, error)
	RecoveryCandidates(dir string, limit int) ([]RecoveryCandidate, []string, error)
}

// RecoveryCandidate is one bounded durable-session candidate selected by a
// storage backend for orphan child recovery. The host reopens it through the
// same backend instead of inferring a physical transcript path.
type RecoveryCandidate struct {
	SessionID string
	Modified  time.Time
}

type jsonlStorage struct {
	factory transcript.RecorderFactory
}

// NewJSONLStorage creates the default JSONL session backend. The supplied
// factory is used for every recorder-backed action, including source and child
// recorders during a fork. Temporary actions retain a shared factory handle
// until their reads or publication checks finish.
func NewJSONLStorage(factory transcript.RecorderFactory) Storage {
	return jsonlStorage{factory: factory}
}

func (s jsonlStorage) OpenRecorder(sessionID, dir string) (*transcript.Recorder, error) {
	return transcript.NewRecorderFromFactory(s.factory, sessionID, dir)
}

func openActionRecorder(factory transcript.RecorderFactory, id, dir string) (*transcript.Recorder, error) {
	rec, err := transcript.NewRecorderFromFactory(factory, id, dir)
	if err != nil {
		return nil, err
	}
	return rec.RetainHandle(), nil
}

func (s jsonlStorage) Query(query SessionQuery) (*SessionPage, error) { return QuerySessions(query) }

func (s jsonlStorage) Resolve(query SessionQuery, id string) (SessionInfo, error) {
	return ResolveSession(query, id)
}

func (s jsonlStorage) InspectRecent(info SessionInfo, limit int) (*transcript.RecentResult, error) {
	return inspectRecentWithFactory(info, limit, s.factory)
}

func (s jsonlStorage) InspectFull(info SessionInfo) (*transcript.LoadResult, error) {
	return inspectFullWithFactory(info, s.factory)
}

func (s jsonlStorage) Export(opts ExportOptions) (*ExportResult, error) {
	return exportSessionWithFactory(opts, s.factory)
}

func (s jsonlStorage) Replay(ctx context.Context, opts ResumeOptions) (*SessionReplaySnapshot, error) {
	return loadSessionReplaySnapshotWithFactory(ctx, opts, s.factory)
}

func (s jsonlStorage) Resume(ctx context.Context, opts ResumeOptions) (*ResumedSession, error) {
	return resumeSessionWithFactory(ctx, opts, s.factory)
}

func (s jsonlStorage) Fork(opts BranchOptions) (*BranchResult, error) {
	opts.RecorderFactory = s.factory
	return BranchSession(opts)
}

func (s jsonlStorage) Delete(opts DeleteOptions) (*DeleteResult, error) { return DeleteSession(opts) }

func (s jsonlStorage) ListBranches(parentSessionID, dir string) ([]string, error) {
	return listBranchesWithFactory(parentSessionID, dir, s.factory)
}

func (s jsonlStorage) AdmitResume(ctx context.Context, request ResumeAdmissionRequest) (SessionInfo, error) {
	return AdmitSessionResume(ctx, request)
}

func (s jsonlStorage) AdmitResolved(ctx context.Context, request ResolvedResumeAdmissionRequest) error {
	return AdmitResolvedSessionResume(ctx, request)
}

func (s jsonlStorage) LoadMessagePage(request transcript.MessagePageRequest) (*transcript.MessagePageResult, error) {
	return transcript.LoadMessagePage(request)
}

func (s jsonlStorage) RecoveryCandidates(dir string, limit int) ([]RecoveryCandidate, []string, error) {
	if limit <= 0 {
		return nil, nil, errors.New("session recovery scan limit must be positive")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("scan session storage: %w", err)
	}
	candidates := make([]RecoveryCandidate, 0, len(entries))
	warnings := make([]string, 0)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		sessionID := strings.TrimSuffix(name, ".jsonl")
		if sessionID == "" || sessionID == "." || sessionID == ".." ||
			filepath.Base(sessionID) != sessionID || strings.ContainsAny(sessionID, `/\\`) {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			warnings = append(warnings, fmt.Sprintf("ignored non-regular durable child Session %s", sessionID))
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			warnings = append(warnings, fmt.Sprintf("ignored unreadable durable child Session %s", sessionID))
			continue
		}
		candidates = append(candidates, RecoveryCandidate{SessionID: sessionID, Modified: info.ModTime()})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Modified.Equal(candidates[j].Modified) {
			return candidates[i].SessionID < candidates[j].SessionID
		}
		return candidates[i].Modified.After(candidates[j].Modified)
	})
	if len(candidates) > limit {
		warnings = append(warnings, fmt.Sprintf("durable child Session scan exceeded %d transcripts; orphan discovery inspected the newest bounded set", limit))
		candidates = candidates[:limit]
	}
	return candidates, warnings, nil
}

// ValidateMessagePage rejects replacement or truncation after a child-generation read.
func (s jsonlStorage) ValidateMessagePage(path string, page *transcript.MessagePageResult) error {
	current, err := os.Lstat(path)
	if page == nil || page.FileInfo == nil || err != nil || !current.Mode().IsRegular() ||
		!os.SameFile(page.FileInfo, current) || current.Size() < page.SnapshotSize {
		return transcript.ErrTranscriptRevisionChanged
	}
	return nil
}

// DiscardFork removes one operation-owned child after validating its durable
// lineage. Host-local WorkBoard cleanup and cached fork bookkeeping remain at
// the engine boundary.
func (s jsonlStorage) DiscardFork(branch BranchResult, parentID, operationID string) (removed bool, err error) {
	if branch.NewSessionID == "" || branch.TranscriptPath == "" {
		return false, errors.New("fork rollback requires a child session and transcript path")
	}
	info, err := os.Lstat(branch.TranscriptPath)
	if err != nil {
		return false, fmt.Errorf("inspect fork before rollback: %w", err)
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("refusing to remove a fork target that is not a regular file")
	}
	recorder, err := openActionRecorder(s.factory, branch.NewSessionID, filepath.Dir(branch.TranscriptPath))
	if err != nil {
		return false, fmt.Errorf("create fork rollback recorder: %w", err)
	}
	checkErr := validateForkRollbackRecorder(recorder, branch, parentID, operationID)
	if err := errors.Join(checkErr, recorder.ReleaseHandle(false)); err != nil {
		return false, err
	}
	recorderInfo, err := os.Lstat(branch.TranscriptPath)
	if err != nil {
		return false, fmt.Errorf("inspect recorder fork target: %w", err)
	}
	if !os.SameFile(info, recorderInfo) {
		return false, errors.New("fork rollback recorder target identity changed")
	}
	if err := os.Remove(branch.TranscriptPath); err != nil {
		return false, err
	}
	if runtime.GOOS == "windows" {
		return true, nil
	}
	directory, err := os.Open(filepath.Dir(branch.TranscriptPath))
	if err != nil {
		return true, fmt.Errorf("fork removed but rollback durability is uncertain: %w", err)
	}
	defer directory.Close() //nolint:errcheck
	if err := directory.Sync(); err != nil {
		return true, fmt.Errorf("fork removed but rollback durability is uncertain: %w", err)
	}
	return true, nil
}

func validateForkRollbackRecorder(recorder *transcript.Recorder, branch BranchResult, parentID, operationID string) error {
	if recorder.Path() == "" || filepath.Clean(recorder.Path()) != filepath.Clean(branch.TranscriptPath) {
		return errors.New("fork rollback recorder does not own the target transcript")
	}
	loaded, err := recorder.LoadFull()
	if err != nil {
		return fmt.Errorf("load fork before rollback: %w", err)
	}
	actualOperationID := ""
	actualParentID := ""
	for _, metadata := range loaded.Metadata {
		switch metadata.Key {
		case "fork_operation_id":
			actualOperationID = metadata.Value
		case "parent_session_id":
			actualParentID = metadata.Value
		}
	}
	fullMetadata := ReadSessionMetadataFull(loaded)
	if actualOperationID == "" || actualOperationID != operationID {
		return errors.New("refusing to remove fork without the matching operation marker")
	}
	if parentID == "" || actualParentID != parentID || fullMetadata == nil ||
		fullMetadata.SessionID != branch.NewSessionID || fullMetadata.ParentSessionID != parentID {
		return errors.New("refusing to remove fork without matching child lineage")
	}
	return nil
}
