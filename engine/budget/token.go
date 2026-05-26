package budget

// TokenBudget tracks token consumption per turn.
// Mirrors query.ts:1308-1355.
type TokenBudget struct {
	CurrentInputTokens  int
	CurrentOutputTokens int
	TurnTokens          int
	TurnBudget          int
	ContinuationCount   int
}

// BudgetDecision is the result of checking the token budget.
type BudgetDecision struct {
	Action             string // "continue" or "complete"
	ContinuationCount  int
	Pct                float64
	TurnTokens         int
	Budget             int
	NudgeMessage       string
	DiminishingReturns bool
}

// NewTokenBudget creates a new budget tracker.
func NewTokenBudget(turnBudget int) *TokenBudget {
	return &TokenBudget{TurnBudget: turnBudget}
}

// RecordInput records input tokens spent.
func (tb *TokenBudget) RecordInput(tokens int) {
	tb.CurrentInputTokens += tokens
	tb.TurnTokens += tokens
}

// RecordOutput records output tokens spent.
func (tb *TokenBudget) RecordOutput(tokens int) {
	tb.CurrentOutputTokens += tokens
	tb.TurnTokens += tokens
}

// Check evaluates whether the turn should continue or stop.
func (tb *TokenBudget) Check() *BudgetDecision {
	pct := float64(tb.TurnTokens) / float64(tb.TurnBudget) * 100
	if pct < 80 {
		return &BudgetDecision{Action: "continue", Pct: pct}
	}
	if tb.ContinuationCount < 3 && pct < 150 {
		tb.ContinuationCount++
		tb.TurnTokens = 0
		return &BudgetDecision{
			Action:            "continue",
			ContinuationCount: tb.ContinuationCount,
			Pct:               pct,
			NudgeMessage:      "Output token budget consumed. Break remaining work into smaller pieces.",
		}
	}
	return &BudgetDecision{
		Action:             "complete",
		Pct:                pct,
		DiminishingReturns: tb.ContinuationCount > 0,
	}
}
