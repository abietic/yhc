package engine

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/tools"
)

func TestColdGoalDecisionRetainsQueuedPrompt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "GraphWrite"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			t.Error("denied tool ran")
			return "", nil
		},
	})
	model := &canonicalScriptModel{}
	cfg := sessionWriterConfig(t, dir, "jsonl", model, registry)
	cfg.GoalCapability = &GoalCapabilityConfig{Enabled: true}
	eng := NewQueryEngine(cfg)
	model.responses = []canonicalModelResponse{
		{chunks: []*schema.Message{{
			Role:         schema.Assistant,
			ToolCalls:    []schema.ToolCall{{ID: "goal-write", Type: "function", Function: schema.FunctionCall{Name: "GraphWrite", Arguments: "{}"}}},
			ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls", Usage: &schema.TokenUsage{PromptTokens: 8, CompletionTokens: 3, TotalTokens: 11}},
		}}},
		{chunks: []*schema.Message{{
			Role: schema.Assistant, Content: "done",
			ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 17, CompletionTokens: 5, TotalTokens: 22}},
		}}},
	}
	budget := uint64(40)
	if _, err := eng.goalService.create(goalCreateRequest{Objective: "one verified write", TokenBudget: &budget}); err != nil {
		t.Fatal(err)
	}
	initial, _ := eng.SubmitMessage(t.Context(), "write after approval")
	var terminal *Terminal
	for event := range initial {
		if event.Type == EventTerminal {
			terminal = event.TerminalInfo
		}
	}
	if terminal == nil || terminal.Reason != TerminalWaitingInput {
		t.Fatalf("expected permission wait: %+v", terminal)
	}
	queued, err := eng.EnqueueUserInput(UserTurnInput{Prompt: "check the write"})
	if err != nil {
		t.Fatal(err)
	}
	eng.Close()
	cfg.SessionID = "cold-reader"
	restored := NewQueryEngine(cfg)
	defer restored.Close()
	if _, err = restored.ResumeSession(t.Context(), goalGraphSession); err != nil {
		t.Fatal(err)
	}
	if !restored.ResolvePermissionInteraction("goal-write", PermissionInteractionResult{Decision: PermissionDeny}) {
		t.Fatal("missing approval")
	}
	events, _ := restored.SubmitRuntimeItem(t.Context(), mustClaimGraphDecision(t, restored))
	terminal = nil
	for event := range events {
		if event.Type == EventTerminal {
			terminal = event.TerminalInfo
		}
	}
	state := restored.goalService.snapshot()
	if terminal == nil || terminal.Reason != TerminalModelError || state.Status != goalStatusPaused || state.TokensUsed != 11 || model.callCount != 1 {
		t.Fatalf("unmetered dispatch: terminal=%+v state=%+v calls=%d", terminal, state, model.callCount)
	}
	if _, pending := restored.PendingProjectGraphPermissionRequest(); pending {
		t.Fatal("decision repeated")
	}
	checkPending := func() {
		t.Helper()
		items := restored.QueuedUserInputs()
		if len(items) != 1 || items[0].ID != queued.ID || items[0].State != RuntimeItemPending {
			t.Fatalf("lost pending input: %+v", items)
		}
	}
	checkPending()
	wake := restored.SubscribeRuntimeItems()
	select {
	case <-wake:
	default:
	}
	before := restored.inputCoordinator.Revision()
	for range 2 {
		if _, ok, err := restored.ClaimNextRuntimeItem(); ok || err == nil {
			t.Fatalf("paused claim: %t %v", ok, err)
		}
	}
	checkPending()
	if after := restored.inputCoordinator.Revision(); after != before {
		t.Fatalf("paused claim rewrote ledger: %d -> %d", before, after)
	}
	select {
	case <-wake:
		t.Fatal("paused claim woke queue again")
	default:
	}
	if _, err := restored.goalService.resume(); err != nil {
		t.Fatal(err)
	}
	item, ok, err := restored.ClaimNextRuntimeItem()
	if err != nil || !ok || item.ID != queued.ID {
		t.Fatalf("claim after resume: %+v, %v", item, err)
	}
	terminal = nil
	events, _ = restored.SubmitRuntimeItem(t.Context(), item)
	for event := range events {
		if event.Type == EventTerminal {
			terminal = event.TerminalInfo
		}
	}
	if terminal == nil || terminal.Reason != TerminalCompleted || model.callCount != 2 || len(restored.QueuedUserInputs()) != 0 || restored.goalService.snapshot().TokensUsed != 33 {
		t.Fatalf("resume: %+v calls=%d", terminal, model.callCount)
	}
}
