package engine

import (
	"testing"
	"time"

	"github.com/abietic/yhc/engine/permission"
)

func sessionSettingsSnapshot(e *QueryEngine) (string, uint64, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sessionSettingsBinding.projectDir, e.sessionSettingsBinding.generation, e.sessionSettingsBinding.settingsWatcher != nil
}

func waitForSessionSettings(t *testing.T, e *QueryEngine, root string, active bool) uint64 {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		got, generation, watching := sessionSettingsSnapshot(e)
		if got == root && watching == active {
			return generation
		}
		select {
		case <-deadline:
			t.Fatalf("settings binding = (%q, %d, %t), want root=%q active=%t", got, generation, watching, root, active)
		case <-time.After(time.Millisecond):
		}
	}
}

func TestSessionSettingsBindingRejectsStaleRestoreReload(t *testing.T) {
	first, target := t.TempDir(), t.TempDir()
	e := NewQueryEngine(QueryEngineConfig{CWD: first, PermissionProjectRoot: first, TranscriptDir: t.TempDir()})
	t.Cleanup(e.Close)
	_, oldGeneration, watching := sessionSettingsSnapshot(e)
	if !watching {
		t.Fatal("ordinary session did not start settings binding")
	}

	loaded := make(chan struct{})
	release := make(chan struct{})
	staleDone := make(chan error, 1)
	go func() {
		staleDone <- e.reloadPermissionRulesForSettingsWithLoader(first, oldGeneration, func(string) ([]permission.PermissionRule, error) {
			close(loaded)
			<-release
			return []permission.PermissionRule{{ToolName: "Write", Action: permission.ActionDeny}}, nil
		})
	}()
	<-loaded

	replaced := make(chan struct{})
	go func() {
		e.mu.Lock()
		e.config.PermissionProjectRoot = target
		e.mu.Unlock()
		e.installSessionSettingsWatcher(target)
		close(replaced)
	}()
	targetGeneration := waitForSessionSettings(t, e, target, true)
	close(release)
	<-replaced
	if err := <-staleDone; err != nil {
		t.Fatal(err)
	}
	if e.permissionRulesSnapshot().IsToolBlanketDenied("Write") {
		t.Fatal("old project rules were visible after the identity switch")
	}
	if err := e.reloadPermissionRulesForSettingsWithLoader(target, targetGeneration, func(string) ([]permission.PermissionRule, error) {
		return []permission.PermissionRule{{ToolName: "Edit", Action: permission.ActionDeny}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	rules := e.permissionRulesSnapshot()
	if !rules.IsToolBlanketDenied("Edit") || rules.IsToolBlanketDenied("Write") {
		t.Fatal("late source-project watcher replaced target permission rules")
	}
}

func TestSessionSettingsBindingCloseDrainsLateReload(t *testing.T) {
	root := t.TempDir()
	e := NewQueryEngine(QueryEngineConfig{CWD: root, PermissionProjectRoot: root, TranscriptDir: t.TempDir()})
	t.Cleanup(e.Close)
	_, generation, _ := sessionSettingsSnapshot(e)
	e.permissionRules = permission.NewRulesEngine([]permission.PermissionRule{{ToolName: "Edit", Action: permission.ActionDeny}})

	loaded := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		finished <- e.reloadPermissionRulesForSettingsWithLoader(root, generation, func(string) ([]permission.PermissionRule, error) {
			close(loaded)
			<-release
			return []permission.PermissionRule{{ToolName: "Write", Action: permission.ActionDeny}}, nil
		})
	}()
	<-loaded
	e.stopSessionSettingsWatcher()
	waitForSessionSettings(t, e, "", false)
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	rules := e.permissionRulesSnapshot()
	if !rules.IsToolBlanketDenied("Edit") || rules.IsToolBlanketDenied("Write") {
		t.Fatal("closed settings binding accepted a late reload")
	}
}

func TestSessionSettingsBindingDoesNotInstallAfterClose(t *testing.T) {
	root := t.TempDir()
	e := NewQueryEngine(QueryEngineConfig{CWD: root, PermissionProjectRoot: root, TranscriptDir: t.TempDir()})
	e.Close()
	if generation := e.installSessionSettingsWatcher(root); generation != 0 {
		t.Fatalf("installed settings watcher for closed session at generation %d", generation)
	}
	if _, _, watching := sessionSettingsSnapshot(e); watching {
		t.Fatal("closed session installed a settings watcher")
	}
}

func TestSessionSettingsBindingStagingStartsOnlyAfterCommit(t *testing.T) {
	transcripts, source := t.TempDir(), t.TempDir()
	writeP234aRestoreSource(t, transcripts, "settings-staged", source)
	e := NewRestoreStagingQueryEngine(p234aEngineConfig(t, transcripts, "settings-host"))
	if _, _, watching := sessionSettingsSnapshot(e); watching {
		t.Fatal("staging constructor started settings watcher")
	}
	if _, err := e.ResumeSession(t.Context(), "settings-staged"); err != nil {
		t.Fatal(err)
	}
	if _, _, watching := sessionSettingsSnapshot(e); watching {
		t.Fatal("staging resume started settings watcher")
	}
	if err := e.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if _, _, watching := sessionSettingsSnapshot(e); watching {
		t.Fatal("staging abort retained settings watcher")
	}
}
