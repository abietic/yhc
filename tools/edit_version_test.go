package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditRejectsChangedReadVersion(t *testing.T) {
	for _, scope := range []string{"global", "scoped"} {
		t.Run(scope, func(t *testing.T) {
			ctx := WithSessionID(t.Context(), t.Name())
			if scope == "scoped" {
				ctx = WithFileReadGuards(ctx, NewFileReadGuards())
			}
			path := filepath.Join(t.TempDir(), "settings.txt")
			replace := func(content string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			read := func() {
				t.Helper()
				if _, err := ReadTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{"file_path": path})); err != nil {
					t.Fatal(err)
				}
			}
			edit := func(old, next string) error {
				t.Helper()
				_, err := EditTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{
					"file_path": path, "old_string": old, "new_string": next,
				}))
				return err
			}
			// The old value is still unique, but now belongs to a different field.
			replace("active=one\nbackup=two")
			read()
			const external = "active=two\nbackup=one"
			replace(external)
			reject := func() {
				t.Helper()
				err := edit("one", "new")
				if err == nil || !strings.Contains(err.Error(), "changed") || !strings.Contains(err.Error(), "Read") {
					t.Fatalf("expected a changed-version error requiring Read, got %v", err)
				}
				assertReadGuardBytes(t, path, external)
			}
			reject()
			if _, err := ReadTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{"file_path": path, "limit": 1})); err != nil {
				t.Fatal(err)
			}
			reject()
			read()
			if err := edit("active=two", "active=new"); err != nil {
				t.Fatal(err)
			}
			if err := edit("active=new", "active=end"); err != nil {
				t.Fatal(err)
			}
			assertReadGuardBytes(t, path, "active=end\nbackup=one")
			replace(external)
			reject()

			recordFileReadUnverified(ctx, path, false)
			if err := edit("one", "new"); err == nil {
				t.Fatal("unverified observation authorized an edit")
			}
			assertReadGuardBytes(t, path, external)
		})
	}
}

func TestEditAfterPagedRevalidationOfChangedFullRead(t *testing.T) {
	requirePagedReadVerification(t)
	ctx := WithFileReadGuards(WithSessionID(t.Context(), t.Name()), NewFileReadGuards())
	path := filepath.Join(t.TempDir(), "file.txt")
	if _, err := WriteTool().ExecuteCtx(ctx, fileToolInput(t, map[string]any{"file_path": path, "content": "before\ntarget"})); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("after\ntarget"), 0o600); err != nil {
		t.Fatal(err)
	}
	input := fileToolInput(t, map[string]any{"file_path": path, "old_string": "target", "new_string": "updated"})
	readPage(ctx, t, path, 0, 1, 2)
	if _, err := EditTool().ExecuteCtx(ctx, input); err == nil || !strings.Contains(err.Error(), "offset=1") {
		t.Fatalf("missing page should block edit with a hint: %v", err)
	}
	if result := readPage(ctx, t, path, 1, 1, 2); !strings.Contains(result, readCoverageNotice) {
		t.Fatalf("missing refreshed coverage: %s", result)
	}
	if _, err := EditTool().ExecuteCtx(ctx, input); err != nil {
		t.Fatal(err)
	}
	assertReadGuardBytes(t, path, "after\nupdated")
}
