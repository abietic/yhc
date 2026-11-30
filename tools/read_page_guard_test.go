package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadPagesEditGuard(t *testing.T) {
	requirePagedReadVerification(t)
	type page struct{ offset, limit int }
	for _, tc := range []struct {
		name         string
		lines        int
		pages        []page
		changeBefore int
		changeAfter  bool
		clippedLine  int
		allow        bool
	}{
		{name: "overlapping-111-lines", lines: 111, pages: []page{{0, 80}, {75, 36}}, allow: true},
		{name: "above-single-read-limit", lines: 2001, pages: []page{{0, 2000}, {2000, 1}}, allow: true},
		{name: "out-of-order", lines: 8, pages: []page{{5, 3}, {0, 2}, {2, 3}}, allow: true},
		{name: "gap", lines: 8, pages: []page{{0, 3}, {4, 4}}},
		{name: "changed-between-pages", lines: 8, pages: []page{{0, 4}, {4, 4}}, changeBefore: 1},
		{name: "changed-after-pages", lines: 8, pages: []page{{0, 4}, {4, 4}}, changeAfter: true},
		{name: "truncated-line", lines: 8, pages: []page{{0, 4}, {4, 4}}, clippedLine: 2},
	} {
		for _, scoped := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/scoped=%t", tc.name, scoped), func(t *testing.T) {
				root, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(root, "source.txt")
				lines := make([]string, tc.lines)
				for i := range lines {
					lines[i] = fmt.Sprintf("line %d", i+1)
				}
				lines[0] = "unique edit target"
				if tc.clippedLine > 0 {
					lines[tc.clippedLine] = strings.Repeat("x", 2100)
				}
				content := strings.Join(lines, "\n")
				write := func() {
					t.Helper()
					if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				write()
				change := func() {
					content = strings.Replace(content, "line 2", "modified externally", 1)
					write()
				}
				ctx := WithSessionID(t.Context(), t.Name())
				if scoped {
					ctx = WithFileReadGuards(ctx, NewFileReadGuards())
				}
				for i, p := range tc.pages {
					if tc.changeBefore > 0 && i == tc.changeBefore {
						change()
					}
					result := readPage(ctx, t, path, p.offset, p.limit, tc.lines)
					complete := strings.Contains(result, "[Read coverage complete across calls for this file.]")
					if complete != (i == len(tc.pages)-1 && (tc.allow || tc.changeAfter)) {
						t.Error("coverage notice did not match the pages shown")
					}
				}
				if tc.changeAfter {
					change()
				}
				_, err = EditTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{
					"file_path": path, "old_string": "unique edit target", "new_string": "updated",
				}))
				if tc.allow {
					content = strings.Replace(content, "unique edit target", "updated", 1)
				}
				actual, readErr := os.ReadFile(path)
				if readErr != nil || string(actual) != content {
					t.Errorf("actual file differs from the expected mutation outcome: read error %v", readErr)
				}
				if (err == nil) != tc.allow {
					t.Errorf("edit allowed=%t want=%t: %v", err == nil, tc.allow, err)
				}
			})
		}
	}
}

func TestReadGuardFileEndingInNewline(t *testing.T) {
	requirePagedReadVerification(t)
	original := "edit target\n" + strings.Repeat("source line\n", 119)
	for _, tc := range []struct {
		name      string
		content   string
		split     bool
		change    bool
		allowEdit bool
	}{
		{name: "last source line observed", content: original, allowEdit: true},
		{name: "last source line observed across pages", content: original, split: true, allowEdit: true},
		{name: "last source line missing", content: original + "unseen"},
		{name: "real blank line missing", content: original + "\n"},
		{name: "source line clipped", content: strings.Replace(original, "source line", strings.Repeat("x", 2100), 1)},
		{name: "file changed after read", content: original, change: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source.txt")
			write := func(content string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write(tc.content)
			ctx := WithFileReadGuards(WithSessionID(t.Context(), t.Name()), NewFileReadGuards())
			read := func(offset, limit int) {
				t.Helper()
				if _, err := ReadTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{
					"file_path": path, "offset": offset, "limit": limit,
				})); err != nil {
					t.Fatal(err)
				}
			}
			if tc.split {
				read(0, 50)
				read(50, 70)
			} else {
				read(0, 120)
			}
			expected := tc.content
			if tc.change {
				expected += "new line\n"
				write(expected)
			}
			_, err := EditTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{
				"file_path": path, "old_string": "edit target", "new_string": "updated",
			}))
			if (err == nil) != tc.allowEdit {
				t.Fatalf("edit allowed=%t want=%t: %v", err == nil, tc.allowEdit, err)
			}
			if tc.allowEdit {
				expected = strings.Replace(expected, "edit target", "updated", 1)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != expected {
				t.Fatalf("file differs from expected edit outcome: %v", err)
			}
		})
	}
}

func TestReadGuardCombinesLinePagesAndLongLineChunks(t *testing.T) {
	requirePagedReadVerification(t)
	for _, name := range []string{"complete", "skipped-chunk", "changed-file", "different-owner"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source.txt")
			source := "edit target\n" + strings.Repeat("x", 1999) +
				"🙂" + strings.Repeat("y", 1996) + "tail\nlast line\n"
			write := func() {
				t.Helper()
				if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write()
			ctx := WithFileReadGuards(WithSessionID(t.Context(), "read-chunks"), NewFileReadGuards())
			readPage(ctx, t, path, 0, 2, 4)
			readPage(ctx, t, path, 2, 1, 4)

			edit := EditTool()
			input := fileToolInput(t, map[string]any{
				"file_path": path, "old_string": "edit target", "new_string": "updated",
			})
			if _, err := edit.ExecuteCtx(ctx, input); err == nil || !strings.Contains(err.Error(), "line=2 and byte_offset=1999") {
				t.Fatalf("expected long-line continuation hint before Edit: %v", err)
			}

			chunkCtx := ctx
			if name == "changed-file" {
				source = strings.Replace(source, "last line", "changed line", 1)
				write()
			}
			if name == "different-owner" {
				chunkCtx = WithAgentID(ctx, "other-agent")
			}
			// Cover the suffix first, leaving a gap at the UTF-8 boundary.
			offsets := []int{3999}
			if name != "skipped-chunk" {
				offsets = append(offsets, 1999)
			}
			for i, offset := range offsets {
				result, err := ReadTool().ExecuteCtx(chunkCtx, fileToolInput(t, map[string]any{
					"file_path": path, "line": 2, "byte_offset": offset,
				}))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(result, readCoverageNotice) != (name == "complete" && i == 1) {
					t.Fatal("coverage notice did not match the observed byte ranges")
				}
			}
			_, err := edit.ExecuteCtx(ctx, input)
			if (err == nil) != (name == "complete") {
				t.Fatalf("Edit admission for %s: %v", name, err)
			}
			if name == "complete" {
				source = strings.Replace(source, "edit target", "updated", 1)
			}
			if actual, err := os.ReadFile(path); err != nil || string(actual) != source {
				t.Fatalf("changed unexpected bytes: %v", err)
			}
		})
	}
}

func TestReadGuardRejectionGivesNextMissingPage(t *testing.T) {
	requirePagedReadVerification(t)
	for _, tool := range []ToolImpl{EditTool(), WriteTool()} {
		t.Run(tool.Info.Name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "file.txt")
			original := "one\ntwo\nthree\nfour\nfive\nsix"
			if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx := WithFileReadGuards(WithSessionID(t.Context(), t.Name()), NewFileReadGuards())
			readPage(ctx, t, path, 0, 2, 6)
			readPage(ctx, t, path, 4, 2, 6)

			input := fileToolInput(t, map[string]any{
				"file_path": path, "old_string": "one", "new_string": "updated", "content": "updated",
			})
			_, err := tool.ExecuteCtx(ctx, input)
			if err == nil || !strings.Contains(err.Error(), "offset=2 and limit=2") {
				t.Fatalf("rejection must suggest the missing two lines: %v", err)
			}
			if actual, err := os.ReadFile(path); err != nil || string(actual) != original {
				t.Fatalf("rejected mutation changed file: %v", err)
			}

			readPage(ctx, t, path, 2, 2, 6)
			if _, err := tool.ExecuteCtx(ctx, input); err != nil {
				t.Fatalf("reading the suggested range must complete coverage: %v", err)
			}
		})
	}
}

func TestReadGuardMissingPageHintRequiresCurrentBytesAndOwner(t *testing.T) {
	requirePagedReadVerification(t)
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree"), 0o600); err != nil {
		t.Fatal(err)
	}
	owner := WithFileReadGuards(WithSessionID(t.Context(), "read-hint-session"), NewFileReadGuards())
	reader := WithAgentID(owner, "reader")
	other := WithAgentID(owner, "other")
	readPage(reader, t, path, 0, 1, 3)
	input := fileToolInput(t, map[string]any{"file_path": path, "old_string": "one", "new_string": "updated"})
	rejectWithoutHint := func(ctx context.Context) {
		t.Helper()
		_, err := EditTool().ExecuteCtx(ctx, input)
		if err == nil || !strings.Contains(err.Error(), "not been fully read") || strings.Contains(err.Error(), "offset=") {
			t.Fatalf("must reject without exposing stale or unrelated page coverage: %v", err)
		}
	}
	rejectWithoutHint(other)
	if err := os.WriteFile(path, []byte("won\ntwo\nthree"), 0o600); err != nil {
		t.Fatal(err)
	}
	rejectWithoutHint(reader)
}

func TestReadGuardMissingPageHintRespectsReadLimit(t *testing.T) {
	requirePagedReadVerification(t)
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 2*maxLinesToRead)+"last"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := WithFileReadGuards(WithSessionID(t.Context(), t.Name()), NewFileReadGuards())
	readPage(ctx, t, path, 2*maxLinesToRead, 1, 2*maxLinesToRead+1)
	input := fileToolInput(t, map[string]any{"file_path": path, "old_string": "last", "new_string": "updated"})
	tool := EditTool()
	for _, offset := range []int{0, maxLinesToRead} {
		_, err := tool.ExecuteCtx(ctx, input)
		if hint := fmt.Sprintf("offset=%d and limit=%d", offset, maxLinesToRead); err == nil || !strings.Contains(err.Error(), hint) {
			t.Fatalf("expected capped next page at offset %d: %v", offset, err)
		}
		readPage(ctx, t, path, offset, maxLinesToRead, 2*maxLinesToRead+1)
	}
	if _, err := tool.ExecuteCtx(ctx, input); err != nil {
		t.Fatalf("reading both capped pages must complete coverage: %v", err)
	}
}

func TestPagedReadWriteGuardsRemainSessionScoped(t *testing.T) {
	requirePagedReadVerification(t)
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree"), 0o600); err != nil {
		t.Fatal(err)
	}
	reader := WithSessionID(t.Context(), "reader-session")
	other := WithSessionID(t.Context(), "other-session")
	writeInput := fileToolInput(t, map[string]any{"file_path": path, "content": "replacement"})
	readPage(reader, t, path, 0, 2, 3)
	readPage(other, t, path, 2, 1, 3)
	if _, err := WriteTool().ExecuteCtx(other, writeInput); err == nil {
		t.Fatal("write admitted with pages from different sessions")
	}
	readPage(reader, t, path, 0, 2, 3)
	readPage(reader, t, path, 2, 1, 3)
	if _, err := WriteTool().ExecuteCtx(other, writeInput); err == nil {
		t.Fatal("write reused another session's verified page coverage")
	}
	if _, err := WriteTool().ExecuteCtx(reader, writeInput); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "replacement" {
		t.Fatal("same-session complete evidence did not permit overwrite")
	}
}

func TestPagedReadDoesNotMixAgentIdentitiesInSharedOwner(t *testing.T) {
	requirePagedReadVerification(t)
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree"), 0o600); err != nil {
		t.Fatal(err)
	}
	owner := WithFileReadGuards(WithSessionID(t.Context(), "shared-session"), NewFileReadGuards())
	first := WithAgentID(WithThreadID(owner, "one-thread"), "one-agent")
	other := WithAgentID(WithThreadID(owner, "other-thread"), "other-agent")
	readPage(first, t, path, 0, 2, 3)
	readPage(other, t, path, 2, 1, 3)
	if hasFileBeenReadContext(other, path) {
		t.Fatal("another Agent's partial read supplied page coverage")
	}
	readPage(first, t, path, 0, 2, 3)
	readPage(first, t, path, 2, 1, 3)
	if !hasFileBeenReadContext(first, path) || hasFileBeenReadContext(other, path) {
		t.Fatal("completed coverage escaped the original Thread and Agent")
	}
}

func TestIncompleteReadPagesDoNotSurviveColdRestore(t *testing.T) {
	requirePagedReadVerification(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "file.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree"), 0o600); err != nil {
		t.Fatal(err)
	}
	owner := NewFileReadGuards()
	ctx := WithFileReadGuards(t.Context(), owner)
	readPage(ctx, t, path, 0, 2, 3)
	snapshot, err := owner.Snapshot(root)
	if err != nil || len(snapshot.Entries) != 1 || !snapshot.Entries[0].IsPartial {
		t.Fatalf("incomplete page coverage was not captured as partial: %v", err)
	}
	fresh, err := RestoreFileReadGuards(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	cold := WithFileReadGuards(t.Context(), fresh)
	readPage(cold, t, path, 2, 1, 3)
	if hasFileBeenReadContext(cold, path) {
		t.Fatal("recovered partial state contributed a previously read range")
	}
	readPage(cold, t, path, 0, 2, 3)
	if !hasFileBeenReadContext(cold, path) {
		t.Fatal("all pages were observed again in the restored owner")
	}
}

func readPage(ctx context.Context, t *testing.T, path string, offset, limit, total int) string {
	t.Helper()
	text, err := ReadTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{
		"file_path": path, "offset": offset, "limit": limit,
	}))
	want := fmt.Sprintf("[Partial Read: lines %d-%d of %d.]", offset+1, offset+limit, total)
	if err != nil || !strings.Contains(text, want) {
		t.Fatalf("Read did not report the expected range %s: %v", want, err)
	}
	return text
}

func requirePagedReadVerification(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("paged reads require verified file evidence")
	}
}
