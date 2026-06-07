package permission

import "context"

// DenialLimits defines thresholds for falling back to prompting.
// Mirrors src/utils/permissions/denialTracking.ts.
var DenialLimits = struct {
	MaxConsecutive int
	MaxTotal       int
}{
	MaxConsecutive: 3,
	MaxTotal:       20,
}

// DenialTrackingState tracks consecutive and total permission denials.
type DenialTrackingState struct {
	ConsecutiveDenials int
	TotalDenials       int
}

// NewDenialTrackingState creates a fresh denial tracking state.
func NewDenialTrackingState() *DenialTrackingState {
	return &DenialTrackingState{}
}

// RecordDenial increments both consecutive and total denial counters.
func (s *DenialTrackingState) RecordDenial() {
	s.ConsecutiveDenials++
	s.TotalDenials++
}

// RecordSuccess resets the consecutive denial counter (total remains).
func (s *DenialTrackingState) RecordSuccess() {
	s.ConsecutiveDenials = 0
}

// ShouldFallbackToPrompting returns true when denial counts exceed thresholds.
func (s *DenialTrackingState) ShouldFallbackToPrompting() bool {
	return s.ConsecutiveDenials >= DenialLimits.MaxConsecutive ||
		s.TotalDenials >= DenialLimits.MaxTotal
}

// fallbackPromptKey is the context key signaling fallback-to-prompting.
type fallbackPromptKey struct{}

// WithFallbackPrompting annotates a context to signal that the permission check
// should prompt the user interactively instead of auto-classifying.
// The SDK consumer's CanUseTool callback should check IsFallbackPrompting(ctx)
// and present an interactive prompt when true.
// Mirrors permissions.ts:879-901 (auto mode → default mode degradation).
func WithFallbackPrompting(ctx context.Context) context.Context {
	return context.WithValue(ctx, fallbackPromptKey{}, true)
}

// IsFallbackPrompting returns true if the context has been annotated with the
// fallback-to-prompting signal. SDK consumers should check this in their
// CanUseTool callback to decide whether to auto-classify or prompt the user.
func IsFallbackPrompting(ctx context.Context) bool {
	v, _ := ctx.Value(fallbackPromptKey{}).(bool)
	return v
}

// hookAllowedKey is the context key signaling that a pre-tool hook approved
// this tool call. The permission checker should still evaluate deny rules
// but may skip the interactive prompt (inc-4788 invariant).
type hookAllowedKey struct{}

// WithHookAllowed annotates a context to signal that a pre-tool hook has
// approved this tool call. Rule-based deny decisions still take precedence,
// but interactive prompting may be skipped.
// Mirrors TS resolveHookPermissionDecision: hook allow ≠ bypass deny rules.
func WithHookAllowed(ctx context.Context) context.Context {
	return context.WithValue(ctx, hookAllowedKey{}, true)
}

// IsHookAllowed returns true if a pre-tool hook has approved this tool call.
// Permission checkers should still evaluate deny rules when this is true,
// but may skip interactive prompting for "ask" decisions.
func IsHookAllowed(ctx context.Context) bool {
	v, _ := ctx.Value(hookAllowedKey{}).(bool)
	return v
}
