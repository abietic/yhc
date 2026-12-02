package plugins

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

func TestStorageProcessTransactionFailures(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires Python 3")
	}
	const peer = `import json,os,sys,time
def receive():
    return json.loads(sys.stdin.readline())
def ack():
    print('{"version":1,"status":"ok"}',flush=True)
assert receive()['op']=='hello'
assert 'YHC_STORAGE_TEST_SECRET' not in os.environ
ack()
assert receive()['op']=='begin'
ack()
op=receive()['op']
`
	t.Setenv("YHC_STORAGE_TEST_SECRET", "fixture")
	dir := filepath.Join(t.TempDir(), ".yhc-storage", "unit")
	fail := errors.New("codec failure")
	for _, tc := range []struct {
		name, code        string
		applyErr, errorIs error
		uncertain         bool
	}{
		{"acknowledged", "assert op=='commit'\nack()", nil, nil, false},
		{"aborted", "assert op=='abort'\nack()", fail, fail, false},
		{"lost-commit", "os._exit(1)", nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := storageProcess{"unit", []byte(peer + tc.code), 2 * time.Second}
			called := false
			err := p.transact(t.Context(), dir, true, func() error { called = true; return tc.applyErr })
			if !called || transcript.IsDurabilityUncertain(err) != tc.uncertain || (tc.errorIs != nil && !errors.Is(err, tc.errorIs)) || (tc.errorIs == nil && !tc.uncertain && err != nil) {
				t.Fatalf("apply=%v result=%v", called, err)
			}
		})
	}
}

func TestStorageProcessRejectsBadAndStalledHandshakeBeforeApply(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires Python 3")
	}
	for _, source := range []string{
		"import time;time.sleep(10)",
		"print('x'*9000,flush=True)",
		`print('{"version":2,"status":"ok"}',flush=True)`,
		`print('{"version":1,"status":"error","code":"arbitrary sensitive data"}',flush=True)`,
	} {
		p := storageProcess{"unit", []byte(source), 300 * time.Millisecond}
		called := false
		err := p.transact(t.Context(), filepath.Join(t.TempDir(), ".yhc-storage", "unit"), true, func() error { called = true; return nil })
		if called || err == nil || strings.Contains(err.Error(), "arbitrary sensitive") || transcript.IsDurabilityUncertain(err) {
			t.Fatalf("apply=%v err=%v", called, err)
		}
	}
}

func TestStorageEntryBoundToProfileSnapshot(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires Python 3")
	}
	dir := t.TempDir()
	const manifest = `{"name":"sample","coreProviders":{"sessionStorage":{"protocolVersion":1,"runtime":"python3","entry":"store.py"}}}`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(dir, "store.py")
	if err := os.WriteFile(entry, []byte(`print('{"status":"ok","version":1}',flush=True)`), 0o600); err != nil {
		t.Fatal(err)
	}
	selection := Selection{Packages: map[string]SelectedPackage{"sample": {Path: dir, Enabled: true}}, Core: CoreSelection{Persistence: "package.sample.persistence"}}
	var base *RuntimeProfile
	active, err := base.ConfigureInstalled("", selection)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(entry, []byte("raise SystemExit(1)"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := base.ConfigureInstalled("", selection)
	if err != nil {
		t.Fatal(err)
	}
	if err = changed.ProbePersistence(context.Background()); err == nil {
		t.Fatal("broken handshake accepted")
	}
	if err = os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	if _, err = base.ConfigureInstalled("", selection); err == nil {
		t.Fatal("missing active entry accepted")
	}
	selection.Core.Persistence = "yhc.jsonl"
	if _, err = base.ConfigureInstalled("", selection); err != nil {
		t.Fatalf("inactive provider blocked JSONL: %v", err)
	}
	if err = active.ProbePersistence(context.Background()); err != nil {
		t.Fatalf("old scope lost its program: %v", err)
	}
}

func TestSQLiteStorageReplaysAndInspectsAfterProjectionLoss(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires Python 3")
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", "examples", "plugins", "sqlite-session"))
	if err != nil {
		t.Fatal(err)
	}
	selection := Selection{Packages: map[string]SelectedPackage{"sqlite-session": {Path: dir, Enabled: true}}, Core: CoreSelection{Persistence: "package.sqlite-session.persistence"}}
	var base *RuntimeProfile
	profile, err := base.ConfigureInstalled("", selection)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store := profile.StorageProvider()
	rec, err := store.OpenRecorder("example", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.RecordMessages([]*schema.Message{schema.UserMessage("persistent")}); err != nil {
		t.Fatal(err)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(rec.Path()); err != nil {
		t.Fatal(err)
	}
	info := session.SessionInfo{SessionID: "example", TranscriptPath: rec.Path(), TranscriptDir: filepath.Dir(rec.Path())}
	full, err := store.InspectFull(info)
	if err != nil || len(full.Messages) != 1 || full.Messages[0].Content != "persistent" {
		t.Fatalf("inspect: %v", err)
	}
	snapshot, err := store.Replay(t.Context(), session.ResumeOptions{SessionID: "example", SessionDir: root})
	if err != nil || len(snapshot.Items()) == 0 {
		t.Fatalf("replay: %v", err)
	}
}
