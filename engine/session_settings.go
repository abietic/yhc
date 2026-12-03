package engine

import (
	enginecfg "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/permission"
)

// sessionSettingsBinding owns the watcher for the currently active project.
// Its generation is an admission token for an asynchronous settings reload.
type sessionSettingsBinding struct {
	settingsWatcher *enginecfg.SettingsWatcher
	projectDir      string
	generation      uint64
	terminal        bool
}

// installSessionSettingsWatcher publishes the target binding before draining
// the previous watcher. A callback already loading old settings observes its
// stale generation at publication and cannot replace target rules.
func (e *QueryEngine) installSessionSettingsWatcher(projectDir string) uint64 {
	if e == nil || e.administrationOnly {
		return 0
	}
	e.mu.Lock()
	if e.promptRouteClosed || e.sessionSettingsBinding.terminal {
		e.mu.Unlock()
		return 0
	}
	previous := e.sessionSettingsBinding.settingsWatcher
	e.sessionSettingsBinding.generation++
	generation := e.sessionSettingsBinding.generation
	watcher := enginecfg.NewSettingsWatcher(projectDir, 0, func(*enginecfg.Settings) {
		e.reloadPermissionRulesForSettings(projectDir, generation)
	})
	e.sessionSettingsBinding = sessionSettingsBinding{
		settingsWatcher: watcher,
		projectDir:      projectDir,
		generation:      generation,
	}
	watcher.Start()
	e.mu.Unlock()
	if previous != nil {
		previous.StopAndWait()
	}
	return generation
}

func (e *QueryEngine) stopSessionSettingsWatcher() {
	if e == nil {
		return
	}
	e.mu.Lock()
	watcher := e.sessionSettingsBinding.settingsWatcher
	e.sessionSettingsBinding.generation++
	e.sessionSettingsBinding.settingsWatcher = nil
	e.sessionSettingsBinding.projectDir = ""
	e.sessionSettingsBinding.terminal = true
	e.mu.Unlock()
	if watcher != nil {
		watcher.StopAndWait()
	}
}

func (e *QueryEngine) reloadPermissionRulesForSettings(
	projectDir string,
	generation uint64,
) {
	_ = e.reloadPermissionRulesForSettingsWithLoader(
		projectDir,
		generation,
		permission.LoadPermissionRules,
	)
}

func (e *QueryEngine) reloadPermissionRulesForSettingsWithLoader(
	projectDir string,
	generation uint64,
	load func(string) ([]permission.PermissionRule, error),
) error {
	e.permissionRulesReloadMu.Lock()
	defer e.permissionRulesReloadMu.Unlock()
	rules, err := load(projectDir)
	rules = append(rules, toolSelectionDenyRules(e.toolRegistry, e.config.ToolSelection)...)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sessionSettingsBinding.generation != generation ||
		e.sessionSettingsBinding.projectDir != projectDir ||
		e.sessionSettingsBinding.settingsWatcher == nil ||
		e.config.PermissionProjectRoot != projectDir {
		return nil
	}
	e.permissionRules = permission.NewRulesEngine(rules)
	return err
}
