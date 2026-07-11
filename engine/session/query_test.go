package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/transcript"
)

func TestQuerySessionsCursorSurvivesMovingPages(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	for index, id := range []string{"oldest", "middle", "newest"} {
		writeQuerySession(t, dir, id, id+" prompt", base.Add(time.Duration(index)*time.Minute), nil)
	}

	query := SessionQuery{
		Scope:         SessionScopeCWD,
		CWD:           t.TempDir(),
		TranscriptDir: dir,
		Limit:         2,
	}
	first, err := QuerySessions(query)
	if err != nil {
		t.Fatal(err)
	}
	if got := querySessionIDs(first.Sessions); strings.Join(got, ",") != "newest,middle" {
		t.Fatalf("first page = %v", got)
	}
	if !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first page lacks continuation: %#v", first)
	}

	// A returned row moves ahead of the cursor and a new row appears ahead of it.
	// Neither may duplicate into the older continuation.
	newer := base.Add(10 * time.Minute)
	if err := os.Chtimes(filepath.Join(dir, "newest.jsonl"), newer, newer); err != nil {
		t.Fatal(err)
	}
	writeQuerySession(t, dir, "inserted", "inserted prompt", newer.Add(time.Minute), nil)
	query.Cursor = first.NextCursor
	second, err := QuerySessions(query)
	if err != nil {
		t.Fatal(err)
	}
	if got := querySessionIDs(second.Sessions); strings.Join(got, ",") != "oldest" {
		t.Fatalf("second page = %v", got)
	}
}

func TestQuerySessionsRejectsCursorFromDifferentQuery(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	writeQuerySession(t, dir, "one", "needle one", base, nil)
	writeQuerySession(t, dir, "two", "needle two", base.Add(time.Minute), nil)

	query := SessionQuery{Scope: SessionScopeCWD, CWD: t.TempDir(), TranscriptDir: dir, Limit: 1}
	page, err := QuerySessions(query)
	if err != nil {
		t.Fatal(err)
	}
	query.Cursor = page.NextCursor
	query.Filter.Search = "different"
	if _, err := QuerySessions(query); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatched cursor error = %v", err)
	}
}

func TestQuerySessionsScanCapBoundsSelectiveFilter(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	for index := 0; index < 5; index++ {
		prompt := "ordinary"
		if index == 0 {
			prompt = "needle"
		}
		writeQuerySession(t, dir, string(rune('a'+index)), prompt, base.Add(time.Duration(index)*time.Minute), nil)
	}

	query := SessionQuery{
		Scope:         SessionScopeCWD,
		CWD:           t.TempDir(),
		TranscriptDir: dir,
		Limit:         2,
		ScanLimit:     2,
		Filter:        ListFilter{Search: "needle"},
	}
	var sessions []SessionInfo
	for pageNumber := 0; pageNumber < 4; pageNumber++ {
		page, err := QuerySessions(query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Scanned > query.ScanLimit {
			t.Fatalf("page scanned %d candidates", page.Scanned)
		}
		sessions = append(sessions, page.Sessions...)
		if !page.HasMore {
			break
		}
		query.Cursor = page.NextCursor
	}
	if got := querySessionIDs(sessions); strings.Join(got, ",") != "a" {
		t.Fatalf("filtered sessions = %v", got)
	}
}

func TestQuerySessionsModelFilterUsesLiteMetadata(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	writeQuerySession(t, dir, "sonnet", "one", base, &SessionMetadataFull{Model: "claude-sonnet-4", Provider: "anthropic"})
	writeQuerySession(t, dir, "gpt", "two", base.Add(time.Minute), &SessionMetadataFull{Model: "gpt-5", Provider: "openai"})

	page, err := QuerySessions(SessionQuery{
		Scope:         SessionScopeCWD,
		CWD:           t.TempDir(),
		TranscriptDir: dir,
		Filter:        ListFilter{Model: "anthropic"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := querySessionIDs(page.Sessions); strings.Join(got, ",") != "sonnet" {
		t.Fatalf("model-filtered sessions = %v", got)
	}
	if page.Sessions[0].Model != "claude-sonnet-4" {
		t.Fatalf("model metadata = %#v", page.Sessions[0])
	}
}

func TestQuerySessionsScopesUseCatalogAndGitCommonDir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	subdir := filepath.Join(root, "nested")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	dirs := []string{
		filepath.Join(root, ".eino-agent", "transcripts"),
		filepath.Join(subdir, ".eino-agent", "transcripts"),
		filepath.Join(outside, ".eino-agent", "transcripts"),
	}
	base := time.Now().Add(-time.Hour)
	writeQuerySession(t, dirs[0], "root-session", "root", base, nil)
	writeQuerySession(t, dirs[1], "nested-session", "nested", base.Add(time.Minute), nil)
	writeQuerySession(t, dirs[2], "outside-session", "outside", base.Add(2*time.Minute), nil)
	catalog := filepath.Join(t.TempDir(), "roots.json")
	for index, cwd := range []string{root, subdir, outside} {
		if err := RegisterSessionRoot(catalog, cwd, dirs[index], base.Add(time.Duration(index)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}

	baseQuery := SessionQuery{CWD: root, TranscriptDir: dirs[0], CatalogPath: catalog, Limit: 20}
	baseQuery.Scope = SessionScopeCWD
	cwdPage, err := QuerySessions(baseQuery)
	if err != nil {
		t.Fatal(err)
	}
	if got := querySessionIDs(cwdPage.Sessions); strings.Join(got, ",") != "root-session" {
		t.Fatalf("cwd scope = %v", got)
	}

	baseQuery.Scope = SessionScopeRepository
	repositoryPage, err := QuerySessions(baseQuery)
	if err != nil {
		t.Fatal(err)
	}
	if got := querySessionIDs(repositoryPage.Sessions); strings.Join(got, ",") != "nested-session,root-session" {
		t.Fatalf("repository scope = %v", got)
	}

	baseQuery.Scope = SessionScopeAll
	allPage, err := QuerySessions(baseQuery)
	if err != nil {
		t.Fatal(err)
	}
	if got := querySessionIDs(allPage.Sessions); strings.Join(got, ",") != "outside-session,nested-session,root-session" {
		t.Fatalf("all scope = %v", got)
	}
}

func TestRegisterSessionRootUpdatesAtomicallyAndDeduplicates(t *testing.T) {
	catalog := filepath.Join(t.TempDir(), "roots.json")
	cwd := t.TempDir()
	dir := filepath.Join(cwd, "transcripts")
	first := time.Now().Add(-time.Hour).UTC()
	if err := RegisterSessionRoot(catalog, cwd, dir, first); err != nil {
		t.Fatal(err)
	}
	second := first.Add(time.Minute)
	if err := RegisterSessionRoot(catalog, cwd, dir, second); err != nil {
		t.Fatal(err)
	}
	roots, err := LoadSessionRoots(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 || !roots[0].UpdatedAt.Equal(second) {
		t.Fatalf("catalog roots = %#v", roots)
	}
	if matches, err := filepath.Glob(filepath.Join(filepath.Dir(catalog), ".session-roots-*.tmp")); err != nil || len(matches) != 0 {
		t.Fatalf("catalog temp files = %v, err=%v", matches, err)
	}
}

func writeQuerySession(t *testing.T, dir, id, prompt string, modified time.Time, metadata *SessionMetadataFull) {
	t.Helper()
	recorder := transcript.NewRecorder(id, dir)
	if err := recorder.Record([]*schema.Message{{Role: schema.User, Content: prompt}}, false); err != nil {
		t.Fatal(err)
	}
	if metadata != nil {
		metadata.SessionID = id
		if err := WriteSessionMetadata(recorder, metadata); err != nil {
			t.Fatal(err)
		}
	}
	if err := recorder.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(recorder.Path(), modified, modified); err != nil {
		t.Fatal(err)
	}
}

func querySessionIDs(sessions []SessionInfo) []string {
	ids := make([]string, 0, len(sessions))
	for _, info := range sessions {
		ids = append(ids, info.SessionID)
	}
	return ids
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}
