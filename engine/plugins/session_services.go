package plugins

import (
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/tools"
)

// SessionIdentity describes the current identity visible to a session module.
// It is provided by the engine.session owner.
type SessionIdentity struct {
	SessionID string
	ThreadID  string
	AgentID   string
	CWD       string
}

// Session service keys have named engine owners. Session modules declare the
// corresponding owner through SessionRequires before retrieving a key.
//
// The identity key is a live accessor because restore and fork can replace the
// identity fields in place. Registry pointers remain stable for the scope
// lifetime and are therefore supplied directly.
var (
	SessionIdentityService = NewScopeService[func() SessionIdentity]("engine.session")
	SessionToolsService    = NewScopeService[*tools.Registry]("engine.tools")
	SessionCommandsService = NewScopeService[*commands.Registry]("engine.commands")
	SessionHooksService    = NewScopeService[*hooks.Executor]("engine.hooks")
)

type sessionActivities struct {
	StartBackground        func()
	StartPromptSuggestions func()
}

var sessionActivitiesService = NewScopeService[sessionActivities]("session activities")

// BindSessionActivities gives the built-in activity modules their per-host implementations.
func BindSessionActivities(scope *ModuleScope, startBackground, startSuggestions func()) error {
	return sessionActivitiesService.Provide(scope, sessionActivities{startBackground, startSuggestions})
}

const (
	BackgroundModule        = "yhc.background"
	PromptSuggestionsModule = "yhc.prompt-suggestions"
)

func builtinSessionActivities() []RuntimeModule {
	activity := func(name string, start func(sessionActivities)) RuntimeModule {
		return RuntimeModule{Name: name, SessionRequires: []string{"engine.activities"}, Session: func(scope *ModuleScope) error {
			host, err := sessionActivitiesService.Get(scope)
			if err != nil {
				return err
			}
			start(host)
			return nil
		}}
	}
	return []RuntimeModule{
		activity(PromptSuggestionsModule, func(host sessionActivities) { host.StartPromptSuggestions() }),
		activity(BackgroundModule, func(host sessionActivities) { host.StartBackground() }),
	}
}
