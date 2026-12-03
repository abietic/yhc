package cmd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/plugins"
)

func bindPluginProfile(cmd *cobra.Command, _ []string) error {
	top := cmd
	for top.HasParent() && top.Parent().HasParent() {
		top = top.Parent()
	}
	switch top.Name() {
	case "exec", "serve", "resume", "sessions", "goal":
	default:
		if top != cmd.Root() {
			return nil
		}
	}
	path := config.UserPluginProfilePath()
	selection, err := plugins.ReadSelection(path)
	if err != nil {
		return fmt.Errorf("load plugin settings: %w", err)
	}
	profile, err := commandRuntimeProfile(cmd).ConfigureInstalled(path, selection)
	if err != nil {
		return fmt.Errorf("assemble plugins: %w", err)
	}
	cmd.SetContext(context.WithValue(cmd.Context(), runtimeProfileKey{}, profile))
	return nil
}

func newPluginSelectionCommand(verb, argument, description string, options *inspectionCommandOptions) *cobra.Command {
	operation := "plugins." + verb
	use := verb + " <" + argument + ">"
	count := 1
	if verb == "select" {
		use += " <module>"
		count = 2
	}
	return &cobra.Command{
		Use: use, Short: description,
		Args: inspectionAdministrationArgs(operation, exactArgs(count)),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(options.outputFormat)
			if err != nil {
				return renderInspectionUsage(cmd, operation, err)
			}
			result, err := changePluginSelection(cmd.Context(), commandRuntimeProfile(cmd), verb, args[0], args[1:]...)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return renderInspectionFailure(format, cmd, operation, err, "cancelled", ExitCancelled, nil)
				}
				if ExitCode(err) == ExitUsage {
					return renderInspectionUsage(cmd, operation, err)
				}
				return renderInspectionFailure(format, cmd, operation, err, "plugin_configuration_error", ExitFailure, nil)
			}
			return renderAdministrationSuccess(format, cmd.OutOrStdout(), cmd.ErrOrStderr(), operation, administrationOutput{
				text: fmt.Sprintf("%s: %s", result.Name, result.State), result: result,
			}, "plugins")
		},
	}
}

type pluginChange struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

func changePluginSelection(ctx context.Context, profile *plugins.RuntimeProfile, verb, argument string, module ...string) (pluginChange, error) {
	if err := ctx.Err(); err != nil {
		return pluginChange{}, err
	}
	path := config.UserPluginProfilePath()
	current, err := plugins.ReadSelection(path)
	if err != nil {
		return pluginChange{}, err
	}
	next := current.Clone()
	name := strings.TrimSpace(argument)
	modules := append(profile.ModuleNames(), "yhc.workflows")
	state := "enabled"
	switch verb {
	case "select":
		if len(module) != 1 {
			return pluginChange{}, usageErrorf("select requires a role and a module")
		}
		if err := next.Core.Set(name, module[0]); err != nil {
			return pluginChange{}, usageErrorf("%v", err)
		}
		state = module[0]
	case "install":
		dir, err := filepath.Abs(argument)
		if err != nil {
			return pluginChange{}, usageErrorf("resolve plugin directory: %v", err)
		}
		name, err = plugins.InspectLocalPackage(dir)
		if err != nil {
			return pluginChange{}, usageErrorf("inspect local plugin: %v", err)
		}
		if slices.Contains(modules, name) {
			return pluginChange{}, usageErrorf("%q is a host module", name)
		}
		if existing, found := next.Packages[name]; found && existing.Path != dir {
			return pluginChange{}, usageErrorf("plugin %q is already installed from another directory", name)
		}
		next.Packages[name] = plugins.SelectedPackage{Path: dir, Enabled: true}
	case "uninstall":
		if _, found := next.Packages[name]; !found {
			return pluginChange{}, usageErrorf("plugin %q is not installed", name)
		}
		delete(next.Packages, name)
		state = "uninstalled"
	case "enable", "disable":
		enabled := verb == "enable"
		if !enabled {
			state = "disabled"
		}
		// Existing profiles may contain a package whose name was later adopted
		// by a compiled module. Keep its established enable/disable target.
		if pkg, found := next.Packages[name]; found {
			pkg.Enabled = enabled
			next.Packages[name] = pkg
		} else if slices.Contains(modules, name) {
			next.Modules[name] = enabled
		} else {
			return pluginChange{}, usageErrorf("unknown module or installed plugin %q", name)
		}
	default:
		return pluginChange{}, usageErrorf("unknown plugin operation %q", verb)
	}

	// Read and validate package files outside the settings lock. Reject a stale
	// proposal if another writer changed this profile before it could commit.
	if verb == "enable" || verb == "install" {
		if err := validatePluginSelection(profile, next); err != nil {
			return pluginChange{}, err
		}
	} else {
		candidate, err := profile.CommandProfile("", next)
		if err != nil {
			return pluginChange{}, err
		}
		if verb == "select" && name == "persistence" {
			if err := candidate.ProbePersistence(ctx); err != nil {
				return pluginChange{}, err
			}
		}
		if verb == "select" && candidate.HasToolContributions() {
			if _, err := candidate.NewToolRegistry(); err != nil {
				return pluginChange{}, err
			}
		}
		if verb != "select" && current.Packages[name].Enabled {
			if err := plugins.CheckPackageRemoval(current, next); err != nil {
				return pluginChange{}, err
			}
		}
	}
	err = plugins.UpdateSelection(path, func(previous *plugins.Selection) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if previous.Core != current.Core || !maps.Equal(previous.Modules, current.Modules) || !maps.Equal(previous.Packages, current.Packages) || !reflect.DeepEqual(previous.NativePanels, current.NativePanels) {
			return fmt.Errorf("plugin settings changed during validation; retry the command")
		}
		*previous = next
		return nil
	})
	return pluginChange{Name: name, State: state}, err
}

func validatePluginSelection(base *plugins.RuntimeProfile, selection plugins.Selection) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	profile, err := base.ConfigureInstalled("", selection)
	if err != nil {
		return err
	}
	if profile.HasToolContributions() {
		if _, err := profile.NewToolRegistry(); err != nil {
			return err
		}
	}
	if err := profile.ValidateInstalledMCP(cwd); err != nil {
		return err
	}
	loader := plugins.NewLoaderWithOptions(plugins.LoaderOptions{
		Dirs: profile.PromptCommandDirs(config.UserConfigDir(), cwd, nil), Selection: selection,
	})
	candidate, err := loader.BuildCommandGeneration()
	if err != nil {
		return err
	}
	_, err = profile.Factories().NewCommands().ValidatePromptCommandGeneration(candidate)
	return err
}
