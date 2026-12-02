package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// All commands use the same executable and isolated user profile. Deleting a
// derived projection between processes proves the database owns the transcript.
func TestInstalledSQLiteSessionStorageAcrossProcesses(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("SQLite example requires Python 3")
	}
	s, _, files := loadFixture(t, "permission-rejection")
	root, repo := scenarioRepo(t, files)
	binary := e2eBinary(t)
	pkg, err := filepath.Abs(filepath.Join("..", "..", "examples", "plugins", "sqlite-session"))
	if err != nil {
		t.Fatal(err)
	}
	admin := func(wantOK bool, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, args...)
		cmd.Dir = repo
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(root, "home"), "XDG_CONFIG_HOME=" + filepath.Join(root, "cfg"), "XDG_CACHE_HOME=" + filepath.Join(root, "cache"), "TMPDIR=" + filepath.Join(root, "tmp"), "CLAUDE_TRANSCRIPT_DIR=" + filepath.Join(root, "transcripts")}
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantOK {
			t.Fatalf("%s %s success=%v, expected %v: %s", args[0], args[1], err == nil, wantOK, out)
		}
		return out
	}
	const module = "package.sqlite-session.persistence"
	create := func(label string) string {
		t.Helper()
		upstream := newProvider(t, providerScript{SchemaVersion: 1, Steps: []providerStep{{Kind: "final", Text: label}}}, s.Tools)
		defer upstream.server.Close()
		first, err := runInvocation(t.Context(), t, binary, root, repo, s, upstream.server.URL)
		if err != nil || first.Output != label || first.SessionID == "" {
			t.Fatalf("create %s: %v, status=%s", label, err, first.Status)
		}
		return first.SessionID
	}
	defaultID := create("default history")
	runPluginCommand(t, root, repo, binary, "install", pkg)
	runPluginCommand(t, root, repo, binary, "select", "persistence", module)
	id := create("sqlite history")
	admin(false, "plugins", "uninstall", "sqlite-session")
	admin(false, "sessions", "resume", defaultID)
	var projection string
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.Name() == id+".jsonl" && filepath.Base(filepath.Dir(path)) == "sqlite-session" {
			projection = path
		}
		return err
	})
	if err != nil || projection == "" {
		t.Fatalf("locate external session: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(projection), ".yhc-session-store.sqlite3")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(projection); err != nil {
		t.Fatal(err)
	}
	list := admin(true, "sessions", "list", "--output-format", "json")
	if !bytes.Contains(list, []byte(id)) || bytes.Contains(list, []byte(defaultID)) {
		t.Fatal("wrong active store listing")
	}
	exported := filepath.Join(repo, "export.md")
	admin(true, "sessions", "export", id, exported)
	markdown, err := os.ReadFile(exported)
	if err != nil || !bytes.Contains(markdown, []byte("sqlite history")) {
		t.Fatalf("export did not recover SQLite history: %v", err)
	}
	admin(true, "sessions", "resume", id)
	out := admin(true, "sessions", "fork", id, "from-sqlite", "--output-format", "json")
	var child struct {
		Result struct {
			ID string `json:"session_id"`
		}
	}
	if err := json.Unmarshal(out, &child); err != nil || child.Result.ID == "" || child.Result.ID == id {
		t.Fatalf("invalid fork result: %v", err)
	}
	admin(true, "sessions", "resume", child.Result.ID)
	admin(true, "sessions", "delete", child.Result.ID)
	admin(false, "sessions", "resume", child.Result.ID)
	runPluginCommand(t, root, repo, binary, "select", "persistence", "yhc.jsonl")
	runPluginCommand(t, root, repo, binary, "uninstall", "sqlite-session")
	admin(true, "sessions", "resume", defaultID)
	admin(false, "sessions", "resume", id)
	runPluginCommand(t, root, repo, binary, "install", pkg)
	runPluginCommand(t, root, repo, binary, "select", "persistence", module)
	admin(true, "sessions", "resume", id)
	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(projection))), id+".jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SQLite transcript escaped into default directory: %v", err)
	}
}
