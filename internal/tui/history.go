package tui

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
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
// Returns nil if the file does not exist.
func loadHistory() []string {
	f, err := os.Open(historyFilePath())
	if err != nil {
		return nil
	}
	defer f.Close()

	var entries []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		// Unescape: \\\\ -> \\, \\n -> \n
		entry := strings.ReplaceAll(line, "\\n", "\n")
		entry = strings.ReplaceAll(entry, "\\\\", "\\")
		entries = append(entries, entry)
	}
	if len(entries) > maxHistoryLines {
		entries = entries[len(entries)-maxHistoryLines:]
	}
	return entries
}

// saveHistoryEntry appends a single entry to the history file.
// Creates the directory and file if they don't exist.
func saveHistoryEntry(entry string) error {
	path := historyFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	// Escape: \\ -> \\\\, \n -> \\n
	escaped := strings.ReplaceAll(entry, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\n", "\\n")
	_, err = f.WriteString(escaped + "\n")
	return err
}
