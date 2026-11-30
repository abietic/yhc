package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGrepToolRejectsCanceledContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("match me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	input := fileToolInput(t, map[string]any{"path": path, "pattern": "match me"})
	result, err := GrepTool().ExecuteCtx(ctx, input)
	if result != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("Grep output = %q, err = %v; want cancellation with no results", result, err)
	}
}

func TestGrepToolBasicSearch(t *testing.T) {
	// Create a temp directory with test files
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "hello.go"), []byte("package main\n\nfunc hello() {\n\treturn\n}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "world.go"), []byte("package main\n\nfunc world() {\n\treturn\n}\n"), 0o644)

	grep := GrepTool()
	if grep.Execute == nil {
		t.Fatal("GrepTool has no Execute function")
		return
	}

	// Test files_with_matches mode (default)
	result, err := grep.Execute(`{"pattern": "func", "path": "` + dir + `"}`)
	if err != nil {
		t.Fatalf("GrepTool failed: %v", err)
		return
	}
	if !strings.Contains(result, "hello.go") {
		t.Errorf("expected result to contain hello.go, got: %s", result)
	}
	if !strings.Contains(result, "world.go") {
		t.Errorf("expected result to contain world.go, got: %s", result)
	}
}

func TestGrepToolContentMode(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "test.txt"), []byte("line one\nline two\nline three\n"), 0o644)

	grep := GrepTool()

	result, err := grep.Execute(`{"pattern": "two", "path": "` + dir + `", "output_mode": "content"}`)
	if err != nil {
		t.Fatalf("GrepTool content mode failed: %v", err)
		return
	}
	if !strings.Contains(result, "two") {
		t.Errorf("expected result to contain 'two', got: %s", result)
	}
}

func TestGrepToolColumnLocatesOmittedLongMatchForRead(t *testing.T) {
	const marker = "DIAGNOSTIC_MARKER"
	path := filepath.Join(t.TempDir(), "retained.log")
	prefix := strings.Repeat("汉", 1000)
	data := "ordinary line\n" + prefix + marker + strings.Repeat("x", 5000) + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"path": path, "pattern": marker, "output_mode": "content"}
	grep := GrepTool()
	ordinary, err := grep.Execute(fileToolInput(t, args))
	if err != nil || !strings.HasPrefix(ordinary, "2:[Omitted long") {
		t.Fatalf("default output changed: %q, %v", ordinary, err)
	}

	args["column"] = true
	result, err := grep.Execute(fileToolInput(t, args))
	parts := strings.SplitN(result, ":", 3)
	if err != nil || len(parts) != 3 || parts[0] != "2" || !strings.HasPrefix(parts[2], "[Omitted long") {
		t.Fatalf("expected line, byte column, and bounded omission message, got %q, %v", result, err)
	}
	column, err := strconv.Atoi(parts[1])
	if err != nil || column != len(prefix)+1 {
		t.Fatalf("column = %d, %v, want %d", column, err, len(prefix)+1)
	}
	chunk, err := ReadTool().Execute(fileToolInput(t, map[string]any{
		"file_path": path, "line": 2, "byte_offset": column - 1,
	}))
	if err != nil || !strings.Contains(chunk, "2→"+marker) {
		t.Fatalf("Read did not recover the match at the reported column: %q, %v", chunk, err)
	}
}

func TestGrepToolContentPreservesWhitespace(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		pattern string
		want    string
	}{
		{"source indentation and trailing space", "    field: true\t\n    field: false  \n", "field:", "    field: true\t\n    field: false  "},
		{"whitespace-only line", " \t\n", `^\s+$`, " \t\n[Matching lines contain only whitespace]"},
		{"empty line", "\n", "^$", "\n[Matching lines contain only whitespace]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "input.txt")
			if err := os.WriteFile(path, []byte(tc.input), 0o600); err != nil {
				t.Fatal(err)
			}
			result, err := GrepTool().Execute(fileToolInput(t, map[string]any{
				"path": path, "pattern": tc.pattern, "output_mode": "content", "-n": false,
			}))
			if err != nil || result != tc.want {
				t.Fatalf("Grep result = %q, %v; want %q", result, err, tc.want)
			}
		})
	}
}

func TestGrepToolCountMode(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "test.txt"), []byte("apple\napple\norange\napple\n"), 0o644)

	grep := GrepTool()

	result, err := grep.Execute(`{"pattern": "apple", "path": "` + dir + `", "output_mode": "count"}`)
	if err != nil {
		t.Fatalf("GrepTool count mode failed: %v", err)
		return
	}
	if !strings.HasSuffix(result, "\n\nFound 3 total occurrences across 1 file.") {
		t.Errorf("incorrect count summary: %q", result)
	}
}

func TestGrepToolCountModeSingleFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(path, []byte("apple\napple\norange\napple\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := GrepTool().Execute(fileToolInput(t, map[string]any{
		"pattern": "apple", "path": path, "output_mode": "count",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if result != "3\n\nFound 3 total occurrences across 1 file." {
		t.Fatalf("incorrect single-file count: %q", result)
	}
}

func TestGrepToolNoMatches(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "test.txt"), []byte("hello world\n"), 0o644)

	grep := GrepTool()

	result, err := grep.Execute(`{"pattern": "nonexistent_xyz", "path": "` + dir + `"}`)
	if err != nil {
		t.Fatalf("GrepTool no matches should not error: %v", err)
		return
	}
	if !strings.Contains(result, "No files found") {
		t.Errorf("expected 'No files found', got: %s", result)
	}
}

func TestGrepToolCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "test.txt"), []byte("Hello World\n"), 0o644)

	grep := GrepTool()

	// Case sensitive - should not match
	result, err := grep.Execute(`{"pattern": "hello", "path": "` + dir + `"}`)
	if err != nil {
		t.Fatalf("GrepTool failed: %v", err)
		return
	}
	if strings.Contains(result, "test.txt") {
		t.Errorf("case-sensitive search should not match 'Hello' with 'hello'")
	}

	// Case insensitive - should match
	result, err = grep.Execute(`{"pattern": "hello", "path": "` + dir + `", "-i": true}`)
	if err != nil {
		t.Fatalf("GrepTool case-insensitive failed: %v", err)
		return
	}
	if !strings.Contains(result, "test.txt") {
		t.Errorf("case-insensitive search should match 'Hello' with 'hello', got: %s", result)
	}
}

func TestGrepToolGlobFilter(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "hello.go"), []byte("func main() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("func main() {}\n"), 0o644)

	grep := GrepTool()

	result, err := grep.Execute(`{"pattern": "func", "path": "` + dir + `", "glob": "*.go"}`)
	if err != nil {
		t.Fatalf("GrepTool glob filter failed: %v", err)
		return
	}
	if !strings.Contains(result, "hello.go") {
		t.Errorf("expected hello.go in results, got: %s", result)
	}
	if strings.Contains(result, "hello.txt") {
		t.Errorf("should not contain hello.txt when glob is *.go, got: %s", result)
	}
}

func TestGrepToolPatternRequired(t *testing.T) {
	grep := GrepTool()
	_, err := grep.Execute(`{"path": "/tmp"}`)
	if err == nil {
		t.Error("expected error when pattern is empty")
	}
}

func TestGrepToolInvalidPath(t *testing.T) {
	grep := GrepTool()
	_, err := grep.Execute(`{"pattern": "test", "path": "/nonexistent_path_xyz_123"}`)
	if err == nil {
		t.Error("expected error for non-existent path")
	}
}

func TestGrepToolHeadLimit(t *testing.T) {
	dir := t.TempDir()
	// Create many files
	for i := 0; i < 10; i++ {
		name := filepath.Join(dir, "file"+strings.Repeat("x", i)+".txt")
		_ = os.WriteFile(name, []byte("searchterm\n"), 0o644)
	}

	grep := GrepTool()

	result, err := grep.Execute(`{"pattern": "searchterm", "path": "` + dir + `", "head_limit": 3}`)
	if err != nil {
		t.Fatalf("GrepTool head_limit failed: %v", err)
		return
	}
	// Count file entries in result
	lines := strings.Split(strings.TrimSpace(result), "\n")
	// First line is "Found N files (limit: 3)" header
	fileCount := 0
	for _, line := range lines {
		if strings.HasSuffix(line, ".txt") {
			fileCount++
		}
	}
	if fileCount > 3 {
		t.Errorf("expected at most 3 files with head_limit=3, got %d files in: %s", fileCount, result)
	}
}

func TestGrepToolRegistered(t *testing.T) {
	reg := NewRegistry()
	RegisterDefaults(reg)
	_, ok := reg.Get("Grep")
	if !ok {
		t.Error("Grep tool not found in registry")
	}
}

func TestGrepToolTruncatesBeforePartialUTF8Rune(t *testing.T) {
	line := strings.Repeat("a", 399)
	prefix := strings.Repeat(line+"\n", 49) + line
	file := filepath.Join(t.TempDir(), "matches.txt")
	if err := os.WriteFile(file, []byte(prefix+"界\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	result, err := GrepTool().Execute(`{"pattern":"a","path":` + string(path) + `,"output_mode":"content","-n":false}`)
	if err != nil {
		t.Fatal(err)
	}
	want := prefix + "\n\n[Output truncated at 20000 characters]"
	if result != want {
		t.Fatalf("unexpected Grep preview: got %d bytes, want the %d-byte preview ending before the partial rune", len(result), len(want))
	}
}
