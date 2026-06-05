package permission

// Mode represents the active permission checking mode.
// Mirrors src/types/permissions.ts:16-38.
type Mode string

const (
	// ModeDefault is the normal mode — asks user for permission on tool uses
	// not covered by allow rules.
	ModeDefault Mode = "default"

	// ModePlan is plan-only mode — the model can only think/plan;
	// tool use is denied or prompted.
	ModePlan Mode = "plan"

	// ModeAcceptEdits auto-allows file edit operations (write, edit, mkdir, etc.)
	// but still prompts for other tools.
	ModeAcceptEdits Mode = "acceptEdits"

	// ModeBypassPermissions skips permission checks entirely, except deny rules,
	// ask rules, safety checks, and tools requiring user interaction.
	ModeBypassPermissions Mode = "bypassPermissions"

	// ModeDontAsk converts all "ask" decisions to "deny" — never prompts user,
	// auto-denies anything not covered by allow rules.
	ModeDontAsk Mode = "dontAsk"

	// ModeAuto (internal) uses an AI classifier to decide whether tool use is safe.
	// Falls back to prompting on denial limits.
	ModeAuto Mode = "auto"

	// ModeBubble (internal) surfaces permission prompts to the parent terminal
	// rather than auto-denying. Used for subagents.
	ModeBubble Mode = "bubble"
)

// IsBypassMode returns true if the mode skips permission checks.
func (m Mode) IsBypassMode() bool {
	return m == ModeBypassPermissions
}

// IsDenialTrackingEnabled returns true if denial tracking should record
// denials and successes for this mode. Only the auto mode uses denial
// tracking to implement fallback-to-prompting thresholds.
// Mirrors permissions.ts:879-901.
func (m Mode) IsDenialTrackingEnabled() bool {
	return m == ModeAuto
}

// ShouldAutoAllow returns true if the mode should skip the user-provided
// CanUseTool check and auto-allow the tool use.
func (m Mode) ShouldAutoAllow() bool {
	return m == ModeBypassPermissions
}
