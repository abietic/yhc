package budget

import "testing"

func TestTokenBudgetContinue(t *testing.T) {
	tb := NewTokenBudget(100000)
	tb.RecordInput(10000)
	tb.RecordOutput(5000)
	d := tb.Check()
	if d.Action != "continue" {
		t.Errorf("expected 'continue', got %q", d.Action)
	}
}

func TestTokenBudgetNudge(t *testing.T) {
	tb := NewTokenBudget(100000)
	tb.RecordInput(60000)
	tb.RecordOutput(40000)
	d := tb.Check()
	if d.Action != "continue" {
		t.Errorf("expected 'continue', got %q", d.Action)
	}
	if d.NudgeMessage == "" {
		t.Error("expected nudge message")
	}
}

func TestTokenBudgetDiminishingReturns(t *testing.T) {
	tb := NewTokenBudget(100000)
	for i := 0; i < 4; i++ {
		tb.RecordInput(50000)
		tb.RecordOutput(50000)
		tb.Check()
	}
	tb.RecordInput(50000)
	tb.RecordOutput(50000)
	d := tb.Check()
	if d.Action != "complete" {
		t.Errorf("expected 'complete', got %q", d.Action)
	}
	if !d.DiminishingReturns {
		t.Error("expected diminishing returns")
	}
}
