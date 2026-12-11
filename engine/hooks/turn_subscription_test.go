package hooks

import (
	"context"
	"slices"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestTurnSubscriptionsRetainOrderAndIndependentOwnership(t *testing.T) {
	e := NewExecutor()
	hook := func(context.Context, int, string) *TurnStartHookResult {
		return &TurnStartHookResult{Attachments: []*schema.Message{{Content: "subscribed"}}}
	}
	first := e.SubscribeTurnStart(hook)
	e.RegisterTurnStart(func(context.Context, int, string) *TurnStartHookResult {
		return &TurnStartHookResult{Attachments: []*schema.Message{{Content: "permanent"}}}
	})
	second := e.SubscribeTurnStart(hook)
	check := func(want ...string) {
		t.Helper()
		var got []string
		for _, m := range e.ExecuteTurnStart(t.Context(), 1, "a").Attachments {
			got = append(got, m.Content)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("attachments = %v, want %v", got, want)
		}
	}
	check("subscribed", "permanent", "subscribed")
	first()
	first()
	check("permanent", "subscribed")
	second()
	check("permanent")
}

func TestTurnEndCanUnsubscribeDuringDispatch(t *testing.T) {
	e := NewExecutor()
	entered, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var remove func()
	remove = e.SubscribeTurnEnd(func(context.Context, int, string) {
		remove()
		close(entered)
		<-resume
	})
	go func() { defer close(done); e.ExecuteTurnEnd(t.Context(), 1, "") }()
	<-entered
	if e.HasWorkspaceMutationHooks() {
		t.Error("revoked callback still marks workspace mutable")
	}
	e.ExecuteTurnEnd(t.Context(), 2, "")
	close(resume)
	<-done
}
