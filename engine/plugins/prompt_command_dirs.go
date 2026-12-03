package plugins

import (
	"fmt"
	"path/filepath"
	"slices"
)

// PromptCommandDirs resolves automatic discovery roots for one project.
// Installed package selection and manifest validation remain host-owned.
type PromptCommandDirs func(userConfigDir, cwd string) []string

var commandRoots = NewRuntimeService[PromptCommandDirs]("prompt command directories")

func NewPromptCommandDirsModule(name string, resolve PromptCommandDirs) RuntimeModule {
	return RuntimeModule{Name: name, Configure: func(f *RuntimeFactories) error {
		if resolve == nil {
			return fmt.Errorf("command source module %q requires a directory resolver", name)
		}
		return commandRoots.Provide(f, resolve)
	}}
}

// PromptCommandDirs retains missing roots so a manual reload can discover
// a package installed after session startup.
func (p *RuntimeProfile) PromptCommandDirs(userConfigDir, cwd string, explicit []string) []string {
	if len(explicit) > 0 {
		return slices.Clone(explicit)
	}
	if resolve, ok := commandRoots.Lookup(p.Factories()); ok {
		return slices.Clone(resolve(userConfigDir, cwd))
	}
	dirs := DefaultPluginDirs(userConfigDir, cwd)
	project := filepath.Join(cwd, ".claude", "plugins")
	if !slices.Contains(dirs, project) {
		dirs = append(dirs, project)
	}
	return dirs
}
