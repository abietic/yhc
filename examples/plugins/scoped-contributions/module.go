// Package scopedcontributions demonstrates reversible session registrations.
package scopedcontributions

import (
	"context"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

// Profile retains the host defaults and applies the user's module selection.
func Profile(selection plugins.Selection, report func(action, name string)) (*plugins.RuntimeProfile, error) {
	modules := append(plugins.BuiltinRuntimeModules(), Module(report))
	return plugins.ComposeConfiguredRuntimeProfile(selection, modules...)
}

// Module adds /catalog-status, a model tool and two registry listeners.
// The host supplies a concurrency-safe report function.
func Module(report func(action, name string)) plugins.RuntimeModule {
	return plugins.RuntimeModule{
		Name: "example.catalog-status", SessionRequires: []string{"engine.commands", "engine.tools"},
		Session: func(s *plugins.ModuleScope) error {
			if err := s.RegisterCommand(&commands.Command{
				Name: "catalog-status", Aliases: []string{"catalog-check"},
				Description: "Show the example catalog status",
				Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
					return &commands.CommandResult{Output: "ready"}, nil
				},
			}); err != nil {
				return err
			}
			if err := s.OnToolRegistered(func(name string, _ tools.ToolImpl) {
				report("added", name)
			}); err != nil {
				return err
			}
			if err := s.OnToolUnregistered(func(name string, _ tools.ToolImpl) {
				report("removed", name)
			}); err != nil {
				return err
			}
			return s.RegisterTools(tools.ToolImpl{
				Info:    &schema.ToolInfo{Name: "CatalogStatus", Desc: "Show the example catalog status"},
				Execute: func(string) (string, error) { return "ready", nil },
			})
		},
	}
}
