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

// SessionAgentDefinitionsSnapshot is the current, read-only view of the
// Agent definitions that the owning session has admitted. Definitions are
// copied for each snapshot, so an extension cannot mutate the catalog used by
// commands, model projection, or child execution.
type SessionAgentDefinitionsSnapshot struct {
	Definitions map[string]commands.AgentInfo
	Diagnostic  string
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
	// SessionAgentDefinitionsService is a live accessor because restore and
	// reload can replace the session catalog. It intentionally exposes only the
	// immutable inspection projection, never registration or executor state.
	SessionAgentDefinitionsService = NewScopeService[func() SessionAgentDefinitionsSnapshot]("engine.agent-definitions")
)
