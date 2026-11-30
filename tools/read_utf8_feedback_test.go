package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadLongUnicodeLineRemainsExactEditEvidence(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{name: "two-byte", source: "x" + strings.Repeat("é", 1000)},
		{name: "three-byte", source: strings.Repeat("界", 668)},
		{name: "four-byte", source: "x" + strings.Repeat("🙂", 500)},
		{name: "boundary", source: strings.Repeat("x", 1999) + "🙂"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source.txt")
			if err := os.WriteFile(path, []byte(tc.source), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx := WithFileReadGuards(t.Context(), NewFileReadGuards())
			result, err := ReadTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{"file_path": path}))
			if err != nil {
				t.Fatal(err)
			}
			if !utf8.ValidString(result) {
				t.Error("Read split a UTF-8 rune at its per-line byte limit")
			}
			_, text, ok := strings.Cut(strings.TrimSuffix(result, "\n"), "→")
			if !ok || !strings.HasSuffix(text, "...") {
				t.Fatal("missing line prefix or established truncation marker")
			}
			text = strings.TrimSuffix(text, "...")
			if len(text) > maxCharsPerLine {
				t.Fatal("line preview exceeded the existing byte limit")
			}
			// A provider JSON round-trip must not introduce replacement runes
			// that prevent exact Edit matching against the original source.
			wire, err := json.Marshal(text)
			if err != nil {
				t.Fatal(err)
			}
			var shown string
			if err := json.Unmarshal(wire, &shown); err != nil {
				t.Fatal(err)
			}
			if shown != text || !strings.HasPrefix(tc.source, shown) {
				t.Fatal("model-visible preview is not an exact source prefix")
			}
			_, err = EditTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{
				"file_path": path, "old_string": shown, "new_string": "updated",
			}))
			if err != nil {
				t.Fatalf("exact displayed prefix could not be edited: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "updated"+tc.source[len(shown):] {
				t.Fatal("Edit did not preserve the undisplayed suffix")
			}
		})
	}
}

func TestReadContinuesWithinLongLine(t *testing.T) {
	part1 := strings.Repeat("a", 1999)
	part2 := "🙂" + strings.Repeat("b", 1996)
	part3 := "diagnostic-in-the-middle"
	source := "previous line\n" + part1 + part2 + part3 + "\nnext line"
	path := filepath.Join(t.TempDir(), "output.txt")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	guards := NewFileReadGuards()
	ctx := WithFileReadGuards(t.Context(), guards)
	read := ReadTool()
	if _, err := read.ExecuteCtx(ctx, fileToolInput(t, map[string]any{"file_path": path, "limit": 1})); err != nil {
		t.Fatal(err)
	}
	before := guards.revision
	for _, tc := range []struct {
		offset int
		text   string
		status string
	}{
		{0, part1, "Next byte_offset=1999."},
		{1999, part2, "Next byte_offset=3999."},
		{3999, part3, "End of line."},
	} {
		result, err := read.ExecuteCtx(ctx, fileToolInput(t, map[string]any{
			"file_path": path, "line": 2, "byte_offset": tc.offset,
		}))
		if err != nil {
			t.Fatal(err)
		}
		firstLine, status, _ := strings.Cut(result, "\n")
		if firstLine != "     2→"+tc.text || !strings.Contains(status, tc.status) || !utf8.ValidString(result) {
			t.Fatalf("byte_offset=%d returned incorrect text or continuation (%d bytes, expected status %q)", tc.offset, len(firstLine), tc.status)
		}
	}
	if guards.revision != before {
		t.Fatal("byte-range observation changed the existing read coverage")
	}
	_, err := WriteTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{
		"file_path": path, "content": "replacement",
	}))
	if err == nil || !strings.Contains(err.Error(), "not been fully read") {
		t.Fatalf("byte-range observation authorized a whole-file write: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != source {
		t.Fatal("read or denied write changed the source")
	}
}

func TestReadLineByteOffsetRejectsAmbiguousOrInvalidRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(path, []byte("a🙂b"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"missing line", map[string]any{"byte_offset": 0}, "positive line number"},
		{"negative offset", map[string]any{"line": 1, "byte_offset": -1}, "must be non-negative"},
		{"conflicting window", map[string]any{"line": 1, "byte_offset": 0, "limit": 1}, "cannot be used with"},
		{"out of range line", map[string]any{"line": 2, "byte_offset": 0}, "beyond the file"},
		{"out of range byte", map[string]any{"line": 1, "byte_offset": 7}, "beyond the line"},
		{"mid-rune", map[string]any{"line": 1, "byte_offset": 2}, "character boundary"},
		{"PDF", map[string]any{"file_path": path + ".pdf", "line": 1, "byte_offset": 0}, "requires a text file"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.params["file_path"] == nil {
				tt.params["file_path"] = path
			}
			_, err := ReadTool().ExecuteCtx(t.Context(), fileToolInput(t, tt.params))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, expected %q", err, tt.want)
			}
		})
	}
}

func FuzzFormatReadResultPreservesUTF8(f *testing.F) {
	f.Add("ordinary line")
	f.Add("x" + strings.Repeat("🙂", 500))
	f.Add(strings.Repeat("界", 668))
	f.Fuzz(func(t *testing.T, line string) {
		if !utf8.ValidString(line) || len(line) > 256<<10 {
			t.Skip()
		}
		got := formatReadResult("source", 0, []string{line})
		if !utf8.ValidString(got) {
			t.Fatal("valid source produced invalid UTF-8 feedback")
		}
		shown := strings.TrimSuffix(strings.TrimPrefix(got, "     1→"), "\n")
		if len(line) <= maxCharsPerLine {
			if shown != line {
				t.Fatal("untruncated source changed")
			}
			return
		}
		if !strings.HasSuffix(shown, "...") {
			t.Fatal("long line lost its truncation marker")
		}
		prefix := strings.TrimSuffix(shown, "...")
		if len(prefix) > maxCharsPerLine || !strings.HasPrefix(line, prefix) {
			t.Fatal("preview changed source bytes or exceeded its budget")
		}
	})
}
