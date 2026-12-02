package recovery

// Action identifies one bounded recovery transition chosen by the engine.
type Action string

const (
	RetrySameRoute Action = "retry_same_route"
	SwitchRoute    Action = "switch_route"
	RecoverPrompt  Action = "recover_prompt"
	RecoverMedia   Action = "recover_media"
	RecoverOutput  Action = "recover_output"
)

// Policy only admits or denies engine-owned recovery transitions.
type Policy func(Action) bool

func (p Policy) Allows(action Action) bool { return p == nil || p(action) }
