package permission

import "context"

// Checker wraps CanUseTool to track permission denials.
// Mirrors QueryEngine.ts:244-271.
type Checker struct {
	Denials []Denial
	inner   CanUseTool
}

// Denial records a single permission denial.
type Denial struct {
	ToolName  string
	ToolUseID string
	Input     map[string]any
}

// CanUseTool is the permission check function signature.
type CanUseTool func(ctx context.Context, toolName string, input map[string]any) (allowed bool, reason string)

// NewChecker creates a permission checker.
func NewChecker(inner CanUseTool) *Checker {
	return &Checker{inner: inner}
}

// Check runs the permission check and tracks denials.
func (c *Checker) Check(ctx context.Context, toolName, toolUseID string, input map[string]any) (bool, string) {
	allowed, reason := c.inner(ctx, toolName, input)
	if !allowed {
		c.Denials = append(c.Denials, Denial{
			ToolName:  toolName,
			ToolUseID: toolUseID,
			Input:     input,
		})
	}
	return allowed, reason
}

// Reset clears denial tracking for a new turn.
func (c *Checker) Reset() { c.Denials = nil }

// GetDenials returns permission denials for the current turn.
func (c *Checker) GetDenials() []Denial { return c.Denials }
