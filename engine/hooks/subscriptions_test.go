package hooks

import (
	"context"
	"slices"
	"sync"
	"testing"
)

func TestNativeSubscriptionPreservesInFlightDenial(t *testing.T) {
	e := NewExecutor()
	entered, proceed := make(chan struct{}), make(chan struct{})
	var once sync.Once
	e.RegisterPreTool(func(context.Context, string, string, map[string]any) *PreToolHookResult {
		once.Do(func() { close(entered); <-proceed })
		return &PreToolHookResult{PermissionBehavior: HookPermissionAllow}
	})
	revoke := e.SubscribePreTool(func(context.Context, string, string, map[string]any) *PreToolHookResult {
		return &PreToolHookResult{PermissionBehavior: HookPermissionDeny}
	})
	decide := func() HookPermissionBehavior {
		return e.ExecutePreTool(t.Context(), "Read", "id", nil).PermissionBehavior
	}
	done := make(chan HookPermissionBehavior, 1)
	go func() { done <- decide() }()
	<-entered
	revoke()
	revoke()
	close(proceed)
	if got := <-done; got != HookPermissionDeny {
		t.Fatalf("revocation changed active decision: %q", got)
	}
	if got := decide(); got != HookPermissionAllow {
		t.Fatalf("legacy registration lost: %q", got)
	}
}

func TestNativeSubscriptionOwnedByRegistration(t *testing.T) {
	e := NewExecutor()
	var calls []string
	h := func(_ context.Context, prompt string) *UserPromptSubmitHookResult {
		calls = append(calls, prompt)
		return &UserPromptSubmitHookResult{UpdatedPrompt: prompt + "!"}
	}
	first := e.SubscribeUserPromptSubmit(h)
	second := e.SubscribeUserPromptSubmit(h)
	reject := e.SubscribeUserPromptSubmit(func(context.Context, string) *UserPromptSubmitHookResult {
		return &UserPromptSubmitHookResult{Reject: true}
	})
	if !e.ExecuteUserPromptSubmit(t.Context(), "A").Reject || !slices.Equal(calls, []string{"A", "A!"}) {
		t.Fatalf("unexpected prompt chain: %v", calls)
	}
	first()
	reject()
	if got := e.ExecuteUserPromptSubmit(t.Context(), "B"); got.Reject || got.UpdatedPrompt != "B!" {
		t.Fatalf("remaining registration: %+v", got)
	}
	second()
	if e.HasWorkspaceMutationHooks() {
		t.Fatal("released subscriptions retained by workspace capture")
	}
}

func TestNativeSubscriptionsCoverLifecycleAndAgents(t *testing.T) {
	e := NewExecutor()
	var calls []string
	var stopCompact func()
	stopCompact = e.SubscribePreCompact(func(context.Context, int, int) *PreCompactHookResult {
		stopCompact()
		calls = append(calls, "compact")
		return nil
	})
	stopAgent := e.SubscribeAgentStart(func(context.Context, *AgentHookContext) *AgentStartHookResult {
		calls = append(calls, "agent")
		return &AgentStartHookResult{Block: true}
	})
	e.ExecutePreCompact(t.Context(), 1, 2)
	e.ExecutePreCompact(t.Context(), 1, 2)
	if !e.HasAgentHooks() || !e.ExecuteAgentStart(t.Context(), &AgentHookContext{}).Blocked {
		t.Fatal("agent hook did not block")
	}
	stopAgent()
	if e.HasAgentHooks() || e.HasWorkspaceMutationHooks() || !slices.Equal(calls, []string{"compact", "agent"}) {
		t.Fatalf("unexpected final hooks: %v", calls)
	}
}
