package tui

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	historyPkg "github.com/abietic/yhc/engine/history"
)

const (
	historyDir      = ".eino-agent"
	historyFileName = "history"
	maxHistoryLines = 500
)

func historyFilePath() string {
	return filepath.Join(".", historyDir, historyFileName)
}

// loadHistory reads the history file and returns entries (newest last).
// Falls back to the legacy plain-text format if no JSONL history manager
// is available, then tries the engine history manager for JSONL entries.
func loadHistory() []string {
	// Try engine history manager first (JSONL, project-scoped)
	configDir := filepath.Join(os.Getenv("HOME"), ".claude")
	cwd, _ := os.Getwd()
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	mgr := historyPkg.NewManager(configDir, cwd, "")
	if display := mgr.GetDisplayHistory(); len(display) > 0 {
		// GetDisplayHistory returns newest-first; callers expect newest-last.
		for i, j := 0, len(display)-1; i < j; i, j = i+1, j-1 {
			display[i], display[j] = display[j], display[i]
		}
		return display
	}

	// Fall back to legacy plain-text format
	f, err := os.Open(historyFilePath())
	if err != nil {
		return nil
	}
	defer f.Close() //nolint:errcheck

	var entries []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		entry := strings.ReplaceAll(line, "\\n", "\n")
		entry = strings.ReplaceAll(entry, "\\\\", "\\")
		entries = append(entries, entry)
	}
	if len(entries) > maxHistoryLines {
		entries = entries[len(entries)-maxHistoryLines:]
	}
	return entries
}

// saveHistoryEntry saves to both the engine JSONL history and legacy format.
func saveHistoryEntry(entry string) error {
	// Save to engine JSONL history (project-scoped, session-aware)
	configDir := filepath.Join(os.Getenv("HOME"), ".claude")
	cwd, _ := os.Getwd()
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	mgr := historyPkg.NewManager(configDir, cwd, "")
	mgr.AddSimple(entry)
	_ = mgr.Flush()

	// Also save to legacy format for backward compatibility
	path := historyFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck
	escaped := strings.ReplaceAll(entry, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\n", "\\n")
	_, err = f.WriteString(escaped + "\n")
	return err
}
