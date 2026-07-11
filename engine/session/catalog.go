package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	sessionCatalogVersion = 1
	catalogLockTimeout    = 10 * time.Second
)

// SessionRoot identifies one project-local transcript store. The catalog makes
// project-local persistence discoverable without recursively scanning the home
// directory whenever the resume picker opens.
type SessionRoot struct {
	CWD           string    `json:"cwd"`
	TranscriptDir string    `json:"transcript_dir"`
	RepositoryKey string    `json:"repository_key,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type sessionCatalogFile struct {
	Version int           `json:"version"`
	Roots   []SessionRoot `json:"roots"`
}

// DefaultCatalogPath returns the user-level root catalog used by CLI entrypoints.
// Tests and embedded callers can leave QueryEngineConfig.SessionCatalogPath
// empty to avoid user-level filesystem writes.
func DefaultCatalogPath() string {
	if path := strings.TrimSpace(os.Getenv("EINO_AGENT_SESSION_CATALOG")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".eino-agent", "session-roots.json")
}

// RegisterSessionRoot atomically records or refreshes a transcript store.
func RegisterSessionRoot(catalogPath, cwd, transcriptDir string, now time.Time) error {
	if strings.TrimSpace(catalogPath) == "" || strings.TrimSpace(transcriptDir) == "" {
		return nil
	}
	canonicalCWD, err := canonicalPath(cwd)
	if err != nil {
		return fmt.Errorf("canonicalize session cwd: %w", err)
	}
	canonicalTranscriptDir, err := canonicalPath(transcriptDir)
	if err != nil {
		return fmt.Errorf("canonicalize transcript dir: %w", err)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	root := SessionRoot{
		CWD:           canonicalCWD,
		TranscriptDir: canonicalTranscriptDir,
		RepositoryKey: repositoryKey(canonicalCWD),
		UpdatedAt:     now.UTC(),
	}

	if err := os.MkdirAll(filepath.Dir(catalogPath), 0o700); err != nil {
		return fmt.Errorf("create session catalog dir: %w", err)
	}
	unlock, err := acquireCatalogLock(catalogPath+".lock", catalogLockTimeout)
	if err != nil {
		return err
	}
	defer unlock()

	roots, err := LoadSessionRoots(catalogPath)
	if err != nil {
		return err
	}
	replaced := false
	for i := range roots {
		if samePath(roots[i].TranscriptDir, root.TranscriptDir) {
			roots[i] = root
			replaced = true
			break
		}
	}
	if !replaced {
		roots = append(roots, root)
	}
	sort.Slice(roots, func(i, j int) bool {
		if !roots[i].UpdatedAt.Equal(roots[j].UpdatedAt) {
			return roots[i].UpdatedAt.After(roots[j].UpdatedAt)
		}
		return roots[i].TranscriptDir < roots[j].TranscriptDir
	})
	return writeSessionCatalog(catalogPath, roots)
}

// LoadSessionRoots returns a defensive copy of the registered transcript roots.
func LoadSessionRoots(catalogPath string) ([]SessionRoot, error) {
	if strings.TrimSpace(catalogPath) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(catalogPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read session catalog: %w", err)
	}
	var catalog sessionCatalogFile
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("decode session catalog: %w", err)
	}
	if catalog.Version != sessionCatalogVersion {
		return nil, fmt.Errorf("unsupported session catalog version %d", catalog.Version)
	}
	return append([]SessionRoot(nil), catalog.Roots...), nil
}

func writeSessionCatalog(path string, roots []SessionRoot) error {
	data, err := json.MarshalIndent(sessionCatalogFile{Version: sessionCatalogVersion, Roots: roots}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode session catalog: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".session-roots-*.tmp")
	if err != nil {
		return fmt.Errorf("create session catalog temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) //nolint:errcheck
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		if runtime.GOOS != "windows" {
			return fmt.Errorf("replace session catalog: %w", err)
		}
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("replace session catalog: %w", err)
		}
		if retryErr := os.Rename(tmpPath, path); retryErr != nil {
			return fmt.Errorf("replace session catalog: %w", retryErr)
		}
	}
	return nil
}

func acquireCatalogLock(path string, staleAfter time.Duration) (func(), error) {
	for attempt := 0; attempt < 20; attempt++ {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(file, "%d", os.Getpid())
			_ = file.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("lock session catalog: %w", err)
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > staleAfter {
			_ = os.Remove(path)
			continue
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil, errors.New("timed out locking session catalog")
}

func canonicalPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		path = "."
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if resolved, resolveErr := filepath.EvalSymlinks(abs); resolveErr == nil {
		return filepath.Clean(resolved), nil
	}
	return abs, nil
}

func samePath(left, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}

func repositoryKey(cwd string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "-C", cwd, "rev-parse", "--git-common-dir")
	command.Stderr = nil
	output, err := command.Output()
	if err != nil {
		return ""
	}
	path := strings.TrimSpace(string(output))
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	canonical, err := canonicalPath(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return canonical
}
