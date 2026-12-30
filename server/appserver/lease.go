package appserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/abietic/yhc/internal/identity"
	"github.com/abietic/yhc/internal/statepath"
)

type sessionLease struct {
	file *os.File
	path string
}

// Fresh sessions create state relative to the admitted project. Keep the
// same directory handle through creation of the lease.
func createProjectSessionLease(cwd, transcriptDir, sessionID, serverID string) (*sessionLease, error) {
	rel, err := filepath.Rel(cwd, transcriptDir)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return nil, fmt.Errorf("invalid project transcript directory")
	}
	project, err := os.OpenRoot(cwd)
	if errors.Is(err, fs.ErrPermission) && rel == filepath.Join(identity.ProjectDirName, "transcripts") {
		project, err = openStateInSearchOnlyProject(cwd)
		rel = "transcripts"
	}
	if err != nil {
		return nil, fmt.Errorf("open session project: %w", err)
	}
	defer project.Close()
	if err := project.MkdirAll(rel, 0o700); err != nil {
		return nil, fmt.Errorf("create project transcript directory: %w", err)
	}
	root, err := project.OpenRoot(rel)
	if err != nil {
		return nil, fmt.Errorf("open project transcripts: %w", err)
	}
	defer root.Close()
	return lockSessionAt(root, transcriptDir, sessionID, serverID)
}

// OpenRoot needs read access on Unix, even when the workspace only needs
// to be searchable. Bind the fixed state child before any nested writes.
// Mkdir operates on a single component and never follows an existing link.
func openStateInSearchOnlyProject(cwd string) (*os.Root, error) {
	const name = identity.ProjectDirName
	roots, err := statepath.ProjectRoots(cwd)
	if err != nil || roots.Canonical != filepath.Join(cwd, name) {
		return nil, fmt.Errorf("project state path changed")
	}
	parent := os.DirFS(cwd)
	info, err := fs.Lstat(parent, name)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(roots.Canonical, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		info, err = fs.Lstat(parent, name)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("invalid project state directory")
	}
	root, err := os.OpenRoot(roots.Canonical)
	if err != nil {
		return nil, err
	}
	opened, statErr := root.Stat(".")
	current, err := fs.Lstat(parent, name)
	if statErr != nil || err != nil || !os.SameFile(info, opened) || !os.SameFile(current, opened) {
		_ = root.Close()
		return nil, fmt.Errorf("project state directory changed")
	}
	return root, nil
}

// A resume must use its admitted catalog directory, never derive it from CWD.
func acquireSessionLease(transcriptDir, sessionID, serverID string) (*sessionLease, error) {
	transcriptDir = strings.TrimSpace(transcriptDir)
	if transcriptDir == "" {
		return nil, fmt.Errorf("session lease directory is empty")
	}
	transcriptRoot, err := filepath.Abs(transcriptDir)
	if err != nil {
		return nil, fmt.Errorf("resolve session lease root: %w", err)
	}
	root, err := os.OpenRoot(transcriptRoot)
	if err != nil {
		return nil, fmt.Errorf("open transcript directory: %w", err)
	}
	defer root.Close()
	return lockSessionAt(root, transcriptRoot, sessionID, serverID)
}

func lockSessionAt(root *os.Root, transcriptRoot, sessionID, serverID string) (*sessionLease, error) {
	sessionID = strings.TrimSpace(sessionID)
	sessionComponent := filepath.Base(sessionID)
	if sessionID == "" ||
		sessionComponent != sessionID || sessionComponent == "." ||
		sessionComponent == ".." || !filepath.IsLocal(sessionComponent) {
		return nil, fmt.Errorf("session lease identity is invalid")
	}
	if err := root.MkdirAll(sessionComponent, 0o700); err != nil {
		return nil, fmt.Errorf("create session lease directory: %w", err)
	}
	session, err := root.OpenRoot(sessionComponent)
	if err != nil {
		return nil, fmt.Errorf("open session lease directory: %w", err)
	}
	defer session.Close()
	// A lease belongs to this session, never to a sibling reached via a link.
	entry, err := root.Lstat(sessionComponent)
	opened, statErr := session.Stat(".")
	if err != nil || statErr != nil || !entry.IsDir() || !os.SameFile(entry, opened) {
		return nil, fmt.Errorf("session lease directory is not the admitted directory")
	}
	const name = ".app-server.lock"
	path := filepath.Join(transcriptRoot, sessionComponent, name)
	// Exclusive creation must not follow a dangling link. A losing creator
	// may open an existing regular file, but must never create its target.
	file, err := session.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrExist) {
		info, statErr := session.Lstat(name)
		if statErr != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("invalid existing session lease")
		}
		file, err = session.OpenFile(name, os.O_RDWR, 0)
	}
	if err != nil {
		return nil, fmt.Errorf("open session lease: %w", err)
	}
	entry, err = session.Lstat(name)
	opened, statErr = file.Stat()
	if err != nil || statErr != nil || !entry.Mode().IsRegular() || !os.SameFile(entry, opened) {
		_ = file.Close()
		return nil, fmt.Errorf("session lease is not a regular lock file")
	}
	if err := lockSessionFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("session %s already has an active app-server owner: %w", sessionID, err)
	}

	record, err := json.Marshal(struct {
		PID        int       `json:"pid"`
		ServerID   string    `json:"server_id"`
		AcquiredAt time.Time `json:"acquired_at"`
	}{
		PID:        os.Getpid(),
		ServerID:   serverID,
		AcquiredAt: time.Now().UTC(),
	})
	if err != nil {
		_ = unlockSessionFile(file)
		_ = file.Close()
		return nil, fmt.Errorf("encode session lease: %w", err)
	}
	if err := file.Truncate(0); err != nil {
		_ = unlockSessionFile(file)
		_ = file.Close()
		return nil, fmt.Errorf("truncate session lease: %w", err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		_ = unlockSessionFile(file)
		_ = file.Close()
		return nil, fmt.Errorf("rewind session lease: %w", err)
	}
	if _, err := file.Write(append(record, '\n')); err != nil {
		_ = unlockSessionFile(file)
		_ = file.Close()
		return nil, fmt.Errorf("write session lease: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = unlockSessionFile(file)
		_ = file.Close()
		return nil, fmt.Errorf("sync session lease: %w", err)
	}
	return &sessionLease{file: file, path: path}, nil
}

func (l *sessionLease) close() error {
	if l == nil || l.file == nil {
		return nil
	}
	unlockErr := unlockSessionFile(l.file)
	closeErr := l.file.Close()
	l.file = nil
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}
