package budget

// USDBudget tracks API costs and signals when the budget is exceeded.
type USDBudget struct {
	MaxBudgetUSD       float64
	TotalCostUSD       float64
	CostPerInputToken  float64
	CostPerOutputToken float64
}

// NewUSDBudget creates a new USD budget tracker.
func NewUSDBudget(maxBudgetUSD, costPerInput, costPerOutput float64) *USDBudget {
	return &USDBudget{
		MaxBudgetUSD:       maxBudgetUSD,
		CostPerInputToken:  costPerInput,
		CostPerOutputToken: costPerOutput,
	}
}

// RecordUsage records token usage and updates cost.
func (b *USDBudget) RecordUsage(inputTokens, outputTokens int) {
	cost := float64(inputTokens)*b.CostPerInputToken + float64(outputTokens)*b.CostPerOutputToken
	b.TotalCostUSD += cost
}

// Exceeded returns true if the budget has been exceeded.
func (b *USDBudget) Exceeded() bool {
	return b.MaxBudgetUSD > 0 && b.TotalCostUSD >= b.MaxBudgetUSD
}
