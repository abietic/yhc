// Package projectturns demonstrates a linked module with a project-owned subscription.
package projectturns

import (
	"context"

	"github.com/abietic/yhc/engine/plugins"
)

// Module reports the last assistant text of each new prompt submission.
func Module(name string, report func(plugins.SessionIdentity, int, string)) plugins.RuntimeModule {
	return plugins.RuntimeModule{
		Name: name, SessionRequires: []string{"engine.session", "engine.hooks"},
		Session: func(scope *plugins.ModuleScope) error {
			executor, err := plugins.SessionHooksService.Get(scope)
			if err != nil {
				return err
			}
			return plugins.OnSessionProject(scope, func(id plugins.SessionIdentity) (func(), error) {
				return executor.SubscribeTurnEnd(func(_ context.Context, turn int, reply string) {
					report(id, turn, reply)
				}), nil
			})
		},
	}
}
