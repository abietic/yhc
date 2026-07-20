package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

// SessionService is the engine-owned facade for session discovery, resume,
// rename, and export. Entrypoints may project these outcomes, but they must not
// implement a second storage or live-state mutation path.
type SessionService struct {
	engine *QueryEngine
}

type sessionServiceSnapshot struct {
	sessionID     string
	cwd           string
	transcriptDir string
	catalogPath   string
	clock         func() time.Time
	recorder      *transcript.Recorder
}

// SessionRenameResult identifies the durable metadata mutation performed by
// Rename.
type SessionRenameResult struct {
	SessionID string
	Name      string
}

// SessionExportResult identifies the canonical persisted transcript export.
type SessionExportResult struct {
	SessionID    string
	Path         string
	MessageCount int
}

// SessionService returns the session facade owned by this QueryEngine.
func (e *QueryEngine) SessionService() *SessionService {
	if e == nil {
		return nil
	}
	return e.sessionService
}

// Query returns one bounded session page after refreshing the current root in
// the shared catalog.
func (s *SessionService) Query(ctx context.Context, query session.SessionQuery) (*session.SessionPage, error) {
	if s == nil || s.engine == nil {
		return nil, errors.New("session service is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("query sessions: %w", err)
	}
	snapshot := s.snapshot()
	if query.CWD == "" {
		query.CWD = snapshot.cwd
	}
	if query.TranscriptDir == "" {
		query.TranscriptDir = snapshot.transcriptDir
	}
	if query.CatalogPath == "" {
		query.CatalogPath = snapshot.catalogPath
	}
	now := time.Now()
	if snapshot.clock != nil {
		now = snapshot.clock()
	}
	if err := session.RegisterSessionRoot(
		query.CatalogPath,
		query.CWD,
		query.TranscriptDir,
		now,
	); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("query sessions: %w", err)
	}
	return session.QuerySessions(query)
}

// Resume restores the latest session in the current transcript store when
// sessionID is empty. Explicit IDs are resolved across every discoverable CWD
// root and rejected when more than one source has the same ID.
func (s *SessionService) Resume(ctx context.Context, sessionID string) (*session.ResumedSession, error) {
	return s.resumeForTurn(ctx, sessionID, "")
}

// ResumeInfo restores the exact transcript store and working directory carried
// by a selected session row.
func (s *SessionService) ResumeInfo(ctx context.Context, info session.SessionInfo) (*session.ResumedSession, error) {
	if strings.TrimSpace(info.SessionID) == "" {
		return nil, errors.New("session ID is required")
	}
	snapshot := s.snapshot()
	sourceDir := info.TranscriptDir
	if sourceDir == "" && info.TranscriptPath != "" {
		sourceDir = filepath.Dir(info.TranscriptPath)
	}
	if sourceDir == "" {
		sourceDir = snapshot.transcriptDir
	}
	projectDir := info.CWD
	if projectDir == "" {
		projectDir = snapshot.cwd
	}
	return s.resumeWithOptionsForTurn(ctx, session.ResumeOptions{
		SessionID:        info.SessionID,
		SessionDir:       sourceDir,
		ProjectDir:       projectDir,
		ValidateMessages: true,
	}, "")
}

func (s *SessionService) resumeForTurn(
	ctx context.Context,
	sessionID string,
	turnID string,
) (*session.ResumedSession, error) {
	if s == nil || s.engine == nil {
		return nil, errors.New("session service is unavailable")
	}
	sessionID = strings.TrimSpace(sessionID)
	snapshot := s.snapshot()
	if sessionID != "" {
		info, err := s.resolveSessionInfo(ctx, sessionID, snapshot)
		if err != nil {
			return nil, err
		}
		sourceDir := info.TranscriptDir
		if sourceDir == "" {
			sourceDir = filepath.Dir(info.TranscriptPath)
		}
		projectDir := info.CWD
		if projectDir == "" {
			projectDir = snapshot.cwd
		}
		return s.resumeWithOptionsForTurn(ctx, session.ResumeOptions{
			SessionID:        info.SessionID,
			SessionDir:       sourceDir,
			ProjectDir:       projectDir,
			ValidateMessages: true,
		}, turnID)
	}
	return s.resumeWithOptionsForTurn(ctx, session.ResumeOptions{
		SessionDir:       snapshot.transcriptDir,
		ProjectDir:       snapshot.cwd,
		ValidateMessages: true,
	}, turnID)
}

func (s *SessionService) resumeWithOptionsForTurn(
	ctx context.Context,
	opts session.ResumeOptions,
	turnID string,
) (*session.ResumedSession, error) {
	if s == nil || s.engine == nil {
		return nil, errors.New("session service is unavailable")
	}
	return s.engine.resumeSessionWithOptionsForTurn(ctx, opts, turnID)
}

func (s *SessionService) resolveSessionInfo(
	ctx context.Context,
	sessionID string,
	snapshot sessionServiceSnapshot,
) (session.SessionInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return session.SessionInfo{}, fmt.Errorf("resolve session: %w", err)
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return session.SessionInfo{}, errors.New("session ID is required")
	}

	roots, err := session.LoadSessionRoots(snapshot.catalogPath)
	if err != nil {
		return session.SessionInfo{}, fmt.Errorf("resolve session %s: %w", sessionID, err)
	}
	roots = append(roots, session.SessionRoot{
		CWD:           snapshot.cwd,
		TranscriptDir: snapshot.transcriptDir,
	})
	matches := make(map[string]session.SessionInfo)
	currentCWD := canonicalSessionDirectory(snapshot.cwd)
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return session.SessionInfo{}, fmt.Errorf("resolve session: %w", err)
		}
		if canonicalSessionDirectory(root.CWD) != currentCWD {
			continue
		}
		sourceDir := canonicalSessionDirectory(root.TranscriptDir)
		path := filepath.Join(sourceDir, sessionID+".jsonl")
		stat, statErr := os.Lstat(path)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			return session.SessionInfo{}, fmt.Errorf("stat session transcript: %w", statErr)
		}
		if !stat.Mode().IsRegular() {
			return session.SessionInfo{}, fmt.Errorf(
				"session transcript is not a regular file: %s",
				path,
			)
		}
		info, readErr := session.ReadSessionLite(path)
		if readErr != nil {
			return session.SessionInfo{}, fmt.Errorf("read session transcript: %w", readErr)
		}
		if info == nil {
			info = &session.SessionInfo{}
		}
		info.SessionID = sessionID
		info.TranscriptDir = sourceDir
		info.TranscriptPath = path
		if info.CWD == "" {
			info.CWD = root.CWD
		}
		matches[canonicalSessionDirectory(path)] = *info
	}
	if len(matches) > 1 {
		return session.SessionInfo{}, fmt.Errorf(
			"session ID %q is ambiguous across %d transcript roots",
			sessionID,
			len(matches),
		)
	}
	for _, info := range matches {
		return info, nil
	}
	return session.SessionInfo{}, fmt.Errorf("session %q was not found", sessionID)
}

// Rename appends a durable custom-title metadata record. An empty session ID
// targets the currently active session.
func (s *SessionService) Rename(
	ctx context.Context,
	sessionID string,
	name string,
) (*SessionRenameResult, error) {
	if s == nil || s.engine == nil {
		return nil, errors.New("session service is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("rename session: %w", err)
	}
	sessionID = strings.TrimSpace(sessionID)
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("session name is required")
	}

	info, active, err := s.mutationTarget(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	recorder, closeRecorder, err := s.recorderForTarget(info, active)
	if err != nil {
		return nil, err
	}
	if err := recorder.RecordMetadata("customTitle", name); err != nil {
		if closeRecorder {
			_ = recorder.Close()
		}
		return nil, fmt.Errorf("persist session name: %w", err)
	}
	if closeRecorder {
		if err := recorder.Close(); err != nil {
			return nil, fmt.Errorf("close renamed session transcript: %w", err)
		}
	} else if err := recorder.Flush(); err != nil {
		return nil, fmt.Errorf("flush session name: %w", err)
	}
	return &SessionRenameResult{SessionID: info.SessionID, Name: name}, nil
}

// Export writes the active persisted transcript for a session as canonical
// Markdown. An empty session ID targets the currently active session.
func (s *SessionService) Export(
	ctx context.Context,
	sessionID string,
	filename string,
) (*SessionExportResult, error) {
	if s == nil || s.engine == nil {
		return nil, errors.New("session service is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("export session: %w", err)
	}
	sessionID = strings.TrimSpace(sessionID)
	info, active, err := s.mutationTarget(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	recorder, closeRecorder, err := s.recorderForTarget(info, active)
	if err != nil {
		return nil, err
	}
	if closeRecorder {
		if err := recorder.Close(); err != nil {
			return nil, fmt.Errorf("close session transcript before export: %w", err)
		}
	} else if err := recorder.Flush(); err != nil {
		return nil, fmt.Errorf("flush active session before export: %w", err)
	}
	exported, err := session.ExportSession(session.ExportOptions{
		SessionID:        info.SessionID,
		Dir:              info.TranscriptDir,
		ProjectDir:       info.CWD,
		Format:           session.ExportMarkdown,
		IncludeToolCalls: true,
		IncludeMetadata:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("export session %s: %w", info.SessionID, err)
	}
	target := s.exportPath(info.SessionID, filename, s.snapshot())
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("export session: %w", err)
	}
	if err := writeSessionExportFile(target, []byte(exported.Content)); err != nil {
		return nil, fmt.Errorf("write session export: %w", err)
	}
	return &SessionExportResult{
		SessionID:    info.SessionID,
		Path:         target,
		MessageCount: exported.MessageCount,
	}, nil
}

func writeSessionExportFile(path string, data []byte) error {
	return writeSessionExportFileWithReplace(path, data, replaceSessionExportFile)
}

func writeSessionExportFileWithReplace(
	path string,
	data []byte,
	replace func(string, string) error,
) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("session export target is not a regular file: %s", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".eino-agent-export-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := temp.Chmod(0o644); err != nil {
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
	if err := replace(tempPath, path); err != nil {
		return err
	}
	return nil
}

func (s *SessionService) mutationTarget(
	ctx context.Context,
	sessionID string,
) (session.SessionInfo, bool, error) {
	snapshot := s.snapshot()
	if strings.TrimSpace(sessionID) == "" {
		if snapshot.sessionID == "" || snapshot.recorder == nil {
			return session.SessionInfo{}, false, errors.New("active session has no transcript recorder")
		}
		return session.SessionInfo{
			SessionID:      snapshot.sessionID,
			CWD:            snapshot.cwd,
			TranscriptDir:  snapshot.transcriptDir,
			TranscriptPath: snapshot.recorder.Path(),
		}, true, nil
	}
	info, err := s.resolveSessionInfo(ctx, sessionID, snapshot)
	if err != nil {
		return session.SessionInfo{}, false, err
	}
	current := s.snapshot()
	active := current.sessionID == info.SessionID &&
		canonicalSessionDirectory(current.transcriptDir) ==
			canonicalSessionDirectory(info.TranscriptDir)
	return info, active, nil
}

func (s *SessionService) recorderForTarget(
	info session.SessionInfo,
	active bool,
) (*transcript.Recorder, bool, error) {
	if active {
		s.engine.mu.Lock()
		recorder := s.engine.transcript
		sessionID := s.engine.config.SessionID
		transcriptDir := s.engine.config.TranscriptDir
		s.engine.mu.Unlock()
		if recorder == nil ||
			sessionID != info.SessionID ||
			canonicalSessionDirectory(transcriptDir) !=
				canonicalSessionDirectory(info.TranscriptDir) {
			return nil, false, errors.New("active session changed before operation")
		}
		if recorder.Path() == "" {
			return nil, false, errors.New("active session has no transcript recorder")
		}
		return recorder, false, nil
	}
	sourceDir := info.TranscriptDir
	if sourceDir == "" {
		sourceDir = filepath.Dir(info.TranscriptPath)
	}
	recorder := transcript.NewRecorder(info.SessionID, sourceDir)
	path := info.TranscriptPath
	if path == "" {
		path = recorder.Path()
	}
	if _, err := os.Stat(path); err != nil {
		return nil, false, fmt.Errorf("stat session transcript: %w", err)
	}
	return recorder, true, nil
}

func (s *SessionService) exportPath(
	sessionID string,
	filename string,
	snapshot sessionServiceSnapshot,
) string {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		now := time.Now()
		if snapshot.clock != nil {
			now = snapshot.clock()
		}
		filename = fmt.Sprintf(
			"eino-agent-session-%s-%s.md",
			safeSessionFilename(sessionID),
			now.UTC().Format("20060102-150405"),
		)
	}
	if filepath.Ext(filename) == "" {
		filename += ".md"
	} else if !strings.EqualFold(filepath.Ext(filename), ".md") {
		filename = strings.TrimSuffix(filename, filepath.Ext(filename)) + ".md"
	}
	if !filepath.IsAbs(filename) {
		filename = filepath.Join(snapshot.cwd, filename)
	}
	return filepath.Clean(filename)
}

func (s *SessionService) snapshot() sessionServiceSnapshot {
	if s == nil || s.engine == nil {
		return sessionServiceSnapshot{}
	}
	s.engine.mu.Lock()
	defer s.engine.mu.Unlock()
	return sessionServiceSnapshot{
		sessionID:     s.engine.config.SessionID,
		cwd:           s.engine.config.CWD,
		transcriptDir: s.engine.config.TranscriptDir,
		catalogPath:   s.engine.config.SessionCatalogPath,
		clock:         s.engine.config.Clock,
		recorder:      s.engine.transcript,
	}
}

func safeSessionFilename(sessionID string) string {
	var builder strings.Builder
	for _, char := range sessionID {
		switch {
		case char >= 'a' && char <= 'z',
			char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9',
			char == '-',
			char == '_':
			builder.WriteRune(char)
		}
		if builder.Len() == 32 {
			break
		}
	}
	if builder.Len() == 0 {
		return "session"
	}
	return builder.String()
}
