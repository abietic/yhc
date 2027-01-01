package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/abietic/yhc/engine/hooks"
)

// A literal prompt is rechecked after the hook. A plain prompt checks
// cancellation before running the hook. Neither may reach the model.
func TestTurnAdmissionCancellationBoundary(t *testing.T) {
	for _, mode := range []string{"plain", "queued", "literal"} {
		t.Run(mode, func(t *testing.T) {
			model := &captureInputModel{}
			eng := newP302bTestEngine(t, "cancel-"+mode, t.TempDir(), t.TempDir(), model, DefaultPromptCapabilityResolver())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			hookCalls := 0
			eng.config.HookExecutor.RegisterUserPromptSubmit(func(context.Context, string) *hooks.UserPromptSubmitHookResult {
				hookCalls++
				cancel()
				return nil
			})
			var stream <-chan QueryEvent
			var immediate Terminal
			var claimedID string
			switch mode {
			case "plain":
				cancel()
				stream, immediate = eng.SubmitMessage(ctx, "hello")
			case "queued":
				if _, err := eng.EnqueueUserInput(UserTurnInput{Prompt: "hello"}); err != nil {
					t.Fatal(err)
				}
				item, ok, err := eng.ClaimNextRuntimeItem()
				if err != nil || !ok {
					t.Fatalf("claim: ok=%v err=%v", ok, err)
				}
				claimedID = item.ID
				cancel()
				stream, immediate = eng.SubmitRuntimeItem(ctx, item)
			case "literal":
				stream, immediate = eng.SubmitPromptInput(ctx, NewUntrustedPromptInput(NewPromptTextPart("/clear")))
			}
			final, events := collectPromptInputEvents(t, stream)
			if mode == "literal" {
				if immediate != (Terminal{}) || hookCalls != 1 {
					t.Fatalf("async admission: %+v hooks=%d", immediate, hookCalls)
				}
			} else if immediate.Reason != TerminalAbortedStreaming || !errors.Is(immediate.Err, context.Canceled) || hookCalls != 0 {
				t.Fatalf("sync admission: %+v hooks=%d", immediate, hookCalls)
			}
			if final.Reason != TerminalAbortedStreaming || !errors.Is(final.Err, context.Canceled) ||
				len(events) != 1 || events[0].Sequence == 0 || events[0].TurnID == "" {
				t.Fatalf("terminal=%+v events=%+v", final, events)
			}
			if len(model.inputs) != 0 || len(eng.GetMessages()) != 0 || eng.RuntimeStateError() != nil {
				t.Fatal("canceled prompt entered the model or history, or failed reduction")
			}
			if mode == "queued" {
				if retried, ok, err := eng.ClaimNextRuntimeItem(); err != nil || !ok || retried.ID != claimedID {
					t.Fatalf("claim was not released: ok=%v err=%v", ok, err)
				}
				eng.releaseRuntimeItem(claimedID)
			}
			assertNoActivePromptMedia(t, eng)
			if _, err := eng.beginPlanTurn("next"); err != nil {
				t.Fatal(err)
			}
			eng.endPlanTurn("next")
		})
	}
}

// A workspace restore can reject a prompt after writer acquisition. It
// releases the writer and the slot without publishing a runtime event.
func TestTurnAdmissionWorkspaceRestore(t *testing.T) {
	model := &captureInputModel{}
	eng := newP302bTestEngine(t, "restoring", t.TempDir(), t.TempDir(), model, DefaultPromptCapabilityResolver())
	_, controller := eng.lockWorkspaceRevisions()
	controller.restoreCancel = func() {}
	controller.mu.Unlock()
	stream, immediate := eng.SubmitMessage(t.Context(), "blocked")
	final, events := collectPromptInputEvents(t, stream)
	if immediate.Reason != TerminalPersistenceError || final.Reason != TerminalPersistenceError ||
		len(events) != 1 || events[0].Sequence != 0 || events[0].TurnID != "" || model.calls != 0 {
		t.Fatalf("immediate=%+v events=%+v calls=%d", immediate, events, model.calls)
	}
	eng.planMu.Lock()
	released := eng.planActiveTurnID == "" && eng.releaseSessionTurnLease == nil
	eng.planMu.Unlock()
	if !released {
		t.Fatal("restore rejection kept the turn or writer")
	}
	controller.mu.Lock()
	controller.restoreCancel = nil
	controller.mu.Unlock()
	stream, immediate = eng.SubmitMessage(t.Context(), "next")
	final, _ = collectPromptInputEvents(t, stream)
	if immediate != (Terminal{}) || final.Reason != TerminalCompleted || model.calls != 1 {
		t.Fatalf("next admission=%+v terminal=%+v calls=%d", immediate, final, model.calls)
	}
}

func TestTurnAdmissionGoalHookOrder(t *testing.T) {
	for _, mode := range []string{"plain", "literal", "cancel-literal"} {
		t.Run(mode, func(t *testing.T) {
			model := &captureInputModel{}
			eng := newP241GoalEngine(t, QueryEngineConfig{ChatModel: model, HookExecutor: hooks.NewExecutor()})
			if _, err := eng.goalService.create(goalCreateRequest{Objective: "test ordering", TokenBudget: p241Uint64(10000)}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var duringHook *goalExecutionIdentity
			calls := 0
			eng.config.HookExecutor.RegisterUserPromptSubmit(func(context.Context, string) *hooks.UserPromptSubmitHookResult {
				calls++
				duringHook = eng.currentGoalExecutionIdentity()
				if mode == "cancel-literal" {
					cancel()
				}
				return &hooks.UserPromptSubmitHookResult{Reject: true, RejectReason: "blocked"}
			})
			var stream <-chan QueryEvent
			var immediate Terminal
			if mode == "plain" {
				stream, immediate = eng.SubmitMessage(ctx, "hello")
			} else {
				stream, immediate = eng.SubmitPromptInput(ctx, NewUntrustedPromptInput(NewPromptTextPart("hello")))
			}
			final, events := collectPromptInputEvents(t, stream)
			if immediate != (Terminal{}) || calls != 1 || model.calls != 0 || (duringHook != nil) != (mode == "plain") {
				t.Fatalf("immediate=%+v hooks=%d model=%d identity=%+v", immediate, calls, model.calls, duringHook)
			}
			if mode == "cancel-literal" {
				if final.Reason != TerminalAbortedStreaming || len(events) != 1 || events[0].GoalTurnID != "" ||
					eng.goalService.snapshot().LastGoalTurnID != "" {
					t.Fatalf("canceled prompt started a Goal turn: %+v", events)
				}
				return
			}
			if final.Reason != TerminalHookStopped || events[0].Type != EventGoalLifecycle ||
				events[0].GoalTurnID == "" || events[len(events)-1].GoalTurnID != events[0].GoalTurnID {
				t.Fatalf("terminal=%+v events=%+v", final, events)
			}
			if duringHook != nil && duringHook.GoalTurnID != events[0].GoalTurnID {
				t.Fatal("hook saw a different Goal turn")
			}
		})
	}
}
