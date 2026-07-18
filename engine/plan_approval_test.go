package engine

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/tools"
)

func TestP171PlanApprovalTargetCommitsOnlyAfterToolResult(t *testing.T) {
	var executions atomic.Int32
	registry := p170PlanRegistry(&executions)
	registry.Register(planExitTestTool(&executions))
	model := &p170ToolSequenceModel{first: []schema.ToolCall{
		p135c2ToolCall("exit-target", "ExitPlanMode", `{}`),
	}}
	var received *PlanApprovalRequest
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "plan-target-session",
		ThreadID:       "plan-target-thread",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
		ChatModel:      model,
		ToolRegistry:   registry,
		MaxTurns:       2,
		PermissionPrompt: func(
			_ context.Context,
			request PermissionPromptRequest,
		) PermissionInteractionResult {
			received = clonePlanApprovalRequest(request.PlanApproval)
			return approvedPlanInteraction(
				request.PlanApproval,
				permission.ModeBypassPermissions,
			)
		},
	})
	defer eng.Close()

	events, _ := eng.SubmitMessage(context.Background(), "approve Plan")
	collected := drainEngineEvents(t, events)
	if received == nil ||
		received.RequestID != "exit-target" ||
		received.PlanRevision != 2 ||
		received.PlanFileIdentity == "" ||
		received.ReturnMode != permission.ModeDefault {
		t.Fatalf("Plan approval request = %#v", received)
	}

	awaitingIndex := -1
	activeIndex := -1
	resolvedIndex := -1
	toolIndex := -1
	inactiveIndex := -1
	for index, event := range collected {
		switch event.Type {
		case EventPlanStateTransition:
			if event.PlanStateTransition == nil {
				continue
			}
			switch event.PlanStateTransition.Phase {
			case PlanPhaseAwaitingApproval:
				awaitingIndex = index
			case PlanPhaseActive:
				activeIndex = index
			case PlanPhaseInactive:
				inactiveIndex = index
			}
		case EventPermissionResolved:
			if event.PermissionResolved != nil &&
				event.PermissionResolved.ToolUseID == "exit-target" {
				resolvedIndex = index
				decision := event.PermissionResolved.PlanApproval
				if event.PermissionResolved.Kind != "plan_approval" ||
					decision == nil ||
					!decision.Approved ||
					decision.TargetMode != permission.ModeBypassPermissions {
					t.Fatalf(
						"Plan approval resolution = %#v",
						event.PermissionResolved,
					)
				}
			}
		case EventToolResult:
			if event.ToolResultMessage != nil &&
				event.ToolResultMessage.ToolCallID == "exit-target" {
				toolIndex = index
			}
		}
	}
	if awaitingIndex < 0 ||
		activeIndex <= awaitingIndex ||
		resolvedIndex <= activeIndex ||
		toolIndex <= resolvedIndex ||
		inactiveIndex <= toolIndex {
		t.Fatalf(
			"Plan approval ordering awaiting=%d active=%d resolved=%d tool=%d inactive=%d events=%#v",
			awaitingIndex,
			activeIndex,
			resolvedIndex,
			toolIndex,
			inactiveIndex,
			collected,
		)
	}
	state := eng.PlanState()
	runtimePlan := eng.RuntimeSnapshot().Threads["plan-target-thread"].Plan
	if executions.Load() != 1 ||
		state.Phase != PlanPhaseInactive ||
		state.Revision != 4 ||
		eng.PermissionMode() != permission.ModeBypassPermissions ||
		runtimePlan == nil ||
		runtimePlan.Phase != PlanPhaseInactive ||
		runtimePlan.PermissionMode != string(permission.ModeBypassPermissions) {
		t.Fatalf(
			"final Plan approval state executions=%d state=%#v runtime=%#v",
			executions.Load(),
			state,
			runtimePlan,
		)
	}
}

func TestP171GenericAllowAndRejectRemainActive(t *testing.T) {
	tests := []struct {
		name   string
		prompt PermissionPromptFn
		want   string
	}{
		{
			name: "generic allow",
			prompt: func(
				context.Context,
				PermissionPromptRequest,
			) PermissionInteractionResult {
				return PermissionInteractionResult{
					Decision: PermissionAllowOnce,
				}
			},
			want: "structured Plan approval decision required",
		},
		{
			name: "reject with feedback",
			prompt: func(
				_ context.Context,
				request PermissionPromptRequest,
			) PermissionInteractionResult {
				return PermissionInteractionResult{
					Decision: PermissionDeny,
					Message:  "User rejected the plan with feedback: add rollback",
					PlanApproval: &PlanApprovalDecision{
						RequestID:    request.PlanApproval.RequestID,
						PlanRevision: request.PlanApproval.PlanRevision,
						Approved:     false,
						TargetMode:   permission.ModePlan,
						Feedback:     "add rollback",
					},
				}
			},
			want: "add rollback",
		},
		{
			name: "unconfirmed permission expansion",
			prompt: func(
				_ context.Context,
				request PermissionPromptRequest,
			) PermissionInteractionResult {
				return PermissionInteractionResult{
					Decision: PermissionAllowOnce,
					PlanApproval: &PlanApprovalDecision{
						RequestID:    request.PlanApproval.RequestID,
						PlanRevision: request.PlanApproval.PlanRevision,
						Approved:     true,
						TargetMode:   permission.ModeBypassPermissions,
					},
				}
			},
			want: "explicit confirmation",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var executions atomic.Int32
			eng := NewQueryEngine(QueryEngineConfig{
				SessionID:      "reject-session",
				ThreadID:       "reject-thread",
				CWD:            t.TempDir(),
				PermissionMode: permission.ModePlan,
				ChatModel: &p170ToolSequenceModel{first: []schema.ToolCall{
					p135c2ToolCall("exit-reject", "ExitPlanMode", `{}`),
				}},
				ToolRegistry:     p170PlanRegistry(&executions),
				MaxTurns:         2,
				PermissionPrompt: test.prompt,
			})
			defer eng.Close()

			events, _ := eng.SubmitMessage(context.Background(), "review Plan")
			collected := drainEngineEvents(t, events)
			var result *schema.Message
			var resolution *PermissionResolvedEvent
			for _, event := range collected {
				if event.Type == EventToolResult &&
					event.ToolResultMessage != nil &&
					event.ToolResultMessage.ToolCallID == "exit-reject" {
					result = event.ToolResultMessage
				}
				if event.Type == EventPermissionResolved &&
					event.PermissionResolved != nil &&
					event.PermissionResolved.ToolUseID == "exit-reject" {
					resolution = event.PermissionResolved
				}
			}
			if result == nil ||
				result.Extra == nil ||
				result.Extra["is_error"] != true ||
				!strings.Contains(result.Content, test.want) {
				t.Fatalf("rejected ExitPlanMode result = %#v", result)
			}
			if resolution == nil ||
				resolution.PlanApproval == nil ||
				resolution.PlanApproval.Approved ||
				resolution.PlanApproval.RequestID != "exit-reject" {
				t.Fatalf("rejected Plan resolution = %#v", resolution)
			}
			state := eng.PlanState()
			if executions.Load() != 0 ||
				state.Phase != PlanPhaseActive ||
				state.ApprovalRequestID != "" ||
				state.Revision != 3 ||
				eng.PermissionMode() != permission.ModePlan {
				t.Fatalf(
					"rejected Plan state executions=%d state=%#v mode=%q",
					executions.Load(),
					state,
					eng.PermissionMode(),
				)
			}
		})
	}
}

func TestP171MissingInteractionProviderFailsClosedAgainstAllowCallback(
	t *testing.T,
) {
	var executions atomic.Int32
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "headless-plan-session",
		ThreadID:       "headless-plan-thread",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
		ChatModel: &p170ToolSequenceModel{first: []schema.ToolCall{
			p135c2ToolCall("exit-headless", "ExitPlanMode", `{}`),
		}},
		ToolRegistry: p170PlanRegistry(&executions),
		MaxTurns:     2,
		CanUseTool: func(
			context.Context,
			string,
			map[string]any,
			*ToolUseContext,
		) (bool, string) {
			return true, "headless bypass callback"
		},
	})
	defer eng.Close()

	events, _ := eng.SubmitMessage(context.Background(), "headless Plan")
	collected := drainEngineEvents(t, events)
	var result *schema.Message
	for _, event := range collected {
		if event.Type == EventToolResult &&
			event.ToolResultMessage != nil &&
			event.ToolResultMessage.ToolCallID == "exit-headless" {
			result = event.ToolResultMessage
		}
		if event.Type == EventPlanStateTransition {
			t.Fatalf(
				"missing Plan interaction provider emitted transition: %#v",
				event,
			)
		}
	}
	if result == nil ||
		result.Extra == nil ||
		result.Extra["is_error"] != true ||
		!strings.Contains(
			result.Content,
			"structured Plan approval prompting not available",
		) {
		t.Fatalf("headless Plan result = %#v", result)
	}
	state := eng.PlanState()
	if executions.Load() != 0 ||
		state.Phase != PlanPhaseActive ||
		state.Revision != 1 ||
		eng.PermissionMode() != permission.ModePlan {
		t.Fatalf(
			"headless Plan state executions=%d state=%#v mode=%q",
			executions.Load(),
			state,
			eng.PermissionMode(),
		)
	}
}

func TestP171WrongOwnerAndDuplicateResponsesAreInert(t *testing.T) {
	entered := make(chan PermissionPromptRequest, 1)
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "stale-session",
		ThreadID:       "stale-thread",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
		ChatModel: &p170ToolSequenceModel{first: []schema.ToolCall{
			p135c2ToolCall("exit-stale", "ExitPlanMode", `{}`),
		}},
		ToolRegistry: p170PlanRegistry(nil),
		MaxTurns:     2,
		PermissionPrompt: func(
			ctx context.Context,
			request PermissionPromptRequest,
		) PermissionInteractionResult {
			entered <- request
			<-ctx.Done()
			return PermissionInteractionResult{
				Decision: PermissionCancelled,
				Message:  "adapter cancelled",
			}
		},
	})
	defer eng.Close()

	events, _ := eng.SubmitMessage(context.Background(), "review Plan")
	var request PermissionPromptRequest
	select {
	case request = <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Plan approval prompt did not start")
	}
	eng.permissionCoordinator.mu.Lock()
	pending := eng.permissionCoordinator.pending[permissionRequestKey{
		engineID: eng.permissionEngineID, toolUseID: "exit-stale",
	}]
	eng.permissionCoordinator.mu.Unlock()
	if pending == nil || pending.grantAllows != nil {
		t.Fatal("Plan approval was admitted as a generic grant coalescing candidate")
	}
	if eng.ResolvePermissionInteraction(
		"wrong-owner",
		approvedPlanInteraction(
			request.PlanApproval,
			permission.ModeDefault,
		),
	) {
		t.Fatal("wrong-owner Plan response resolved a request")
	}
	awaiting := eng.PlanState()
	if awaiting.Phase != PlanPhaseAwaitingApproval ||
		awaiting.ApprovalRequestID != "exit-stale" {
		t.Fatalf("wrong-owner response changed Plan state: %#v", awaiting)
	}
	decision := approvedPlanInteraction(
		request.PlanApproval,
		permission.ModeDefault,
	)
	if !eng.ResolvePermissionInteraction("exit-stale", decision) {
		t.Fatal("matching Plan response did not resolve")
	}
	if eng.ResolvePermissionInteraction("exit-stale", decision) {
		t.Fatal("duplicate Plan response resolved twice")
	}
	_ = drainEngineEvents(t, events)
	if state := eng.PlanState(); state.Phase != PlanPhaseInactive ||
		state.Revision != 4 ||
		eng.PermissionMode() != permission.ModeDefault {
		t.Fatalf("matching Plan response did not commit once: %#v", state)
	}
}

func TestP171CancellationSettlesApprovalBeforeTerminal(t *testing.T) {
	entered := make(chan struct{})
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "cancel-session",
		ThreadID:       "cancel-thread",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
		ChatModel: &p170ToolSequenceModel{first: []schema.ToolCall{
			p135c2ToolCall("exit-cancel", "ExitPlanMode", `{}`),
		}},
		ToolRegistry: p170PlanRegistry(nil),
		MaxTurns:     2,
		PermissionPrompt: func(
			ctx context.Context,
			_ PermissionPromptRequest,
		) PermissionInteractionResult {
			close(entered)
			<-ctx.Done()
			return PermissionInteractionResult{
				Decision: PermissionCancelled,
				Message:  "adapter cancelled",
			}
		},
	})
	defer eng.Close()

	ctx, cancel := context.WithCancel(context.Background())
	events, _ := eng.SubmitMessage(ctx, "cancel Plan approval")
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Plan approval prompt did not start")
	}
	cancel()
	collected := drainEngineEvents(t, events)
	activeIndex := -1
	terminalIndex := -1
	resolutions := 0
	for index, event := range collected {
		if event.Type == EventPlanStateTransition &&
			event.PlanStateTransition != nil &&
			event.PlanStateTransition.Phase == PlanPhaseActive {
			activeIndex = index
		}
		if event.Type == EventPermissionResolved &&
			event.PermissionResolved != nil &&
			event.PermissionResolved.ToolUseID == "exit-cancel" {
			resolutions++
		}
		if event.Type == EventTerminal {
			terminalIndex = index
		}
	}
	if activeIndex < 0 ||
		terminalIndex <= activeIndex ||
		resolutions != 1 {
		t.Fatalf(
			"cancelled approval ordering active=%d terminal=%d resolutions=%d events=%#v",
			activeIndex,
			terminalIndex,
			resolutions,
			collected,
		)
	}
	state := eng.PlanState()
	if state.Phase != PlanPhaseActive ||
		state.ApprovalRequestID != "" ||
		state.Revision != 3 ||
		eng.PermissionMode() != permission.ModePlan {
		t.Fatalf("cancelled approval state = %#v", state)
	}
}

func TestP171ProjectGraphUsesStructuredPlanApproval(t *testing.T) {
	registry := p170PlanRegistry(nil)
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "graph-approval-session",
		ThreadID:       "graph-approval-thread",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
		ToolRegistry:   registry,
		PermissionPrompt: func(
			_ context.Context,
			request PermissionPromptRequest,
		) PermissionInteractionResult {
			return approvedPlanInteraction(
				request.PlanApproval,
				permission.ModeAcceptEdits,
			)
		},
	})
	defer eng.Close()
	turnID := "graph-approval-turn"
	if _, err := eng.beginPlanTurn(turnID); err != nil {
		t.Fatal(err)
	}
	defer eng.endPlanTurn(turnID)

	toolCtx := &ToolUseContext{
		SessionID: "graph-approval-session",
		ThreadID:  "graph-approval-thread",
		PlanMode:  true,
		Options: &ToolUseOptions{
			PermissionMode: permission.ModePlan,
		},
	}
	var eventMu sync.Mutex
	var events []QueryEvent
	record := func(event QueryEvent) {
		event = eng.decorateRuntimeEvent(turnID, event)
		eventMu.Lock()
		events = append(events, event)
		eventMu.Unlock()
	}
	exitCall := p135c2ToolCall(
		"graph-exit-approval",
		"ExitPlanMode",
		`{}`,
	)
	result, err := runCanonicalToolRound(
		context.Background(),
		canonicalToolRoundInput{
			params: QueryParams{
				ToolRegistry:  registry,
				CanUseTool:    eng.wrappedCanUseTool,
				ToolExecutor:  eng.toolExecutor,
				HookExecutor:  eng.config.HookExecutor,
				ResultStorage: eng.resultStorage,
				TransitionPermissionMode: func(
					current *ToolUseContext,
					mode permission.Mode,
					requestID string,
				) (*ToolUseContext, func(), error) {
					return eng.transitionPermissionModeForTurn(
						turnID,
						func(event QueryEvent) bool {
							record(event)
							return true
						},
						current,
						mode,
						requestID,
					)
				},
				CancelToolInteraction: func(toolUseID string) bool {
					return eng.ResolvePermissionInteraction(
						toolUseID,
						PermissionInteractionResult{
							Decision: PermissionCancelled,
							Message:  "permission request cancelled",
						},
					)
				},
				repeatedToolGuard: newRepeatedToolCallGuard(),
			},
			toolCalls: []*schema.ToolCall{
				&exitCall,
			},
			toolUseContext:    toolCtx,
			cancellationChain: NewCancellationChain(context.Background()),
			yield:             record,
		},
	)
	if err != nil {
		t.Fatalf("Graph Plan approval: %v", err)
	}
	if len(result.toolResults) != 1 ||
		result.toolResults[0].Extra["is_error"] == true {
		t.Fatalf("Graph Plan approval result = %#v", result)
	}
	eventMu.Lock()
	collected := append([]QueryEvent(nil), events...)
	eventMu.Unlock()
	toolIndex := -1
	inactiveIndex := -1
	for index, event := range collected {
		if event.Type == EventToolResult &&
			event.ToolResultMessage != nil &&
			event.ToolResultMessage.ToolCallID == "graph-exit-approval" {
			toolIndex = index
		}
		if event.Type == EventPlanStateTransition &&
			event.PlanStateTransition != nil &&
			event.PlanStateTransition.Phase == PlanPhaseInactive {
			inactiveIndex = index
		}
	}
	if toolIndex < 0 ||
		inactiveIndex <= toolIndex ||
		eng.PermissionMode() != permission.ModeAcceptEdits ||
		eng.PlanState().Phase != PlanPhaseInactive ||
		toolCtx.Options.PermissionMode != permission.ModeAcceptEdits ||
		toolCtx.PlanMode {
		t.Fatalf(
			"Graph Plan approval ordering/state tool=%d inactive=%d state=%#v ctx=%#v events=%#v",
			toolIndex,
			inactiveIndex,
			eng.PlanState(),
			toolCtx,
			collected,
		)
	}
}

func approvedPlanInteraction(
	request *PlanApprovalRequest,
	target permission.Mode,
) PermissionInteractionResult {
	if request == nil {
		return PermissionInteractionResult{
			Decision: PermissionDeny,
			Message:  "missing Plan approval request",
		}
	}
	return PermissionInteractionResult{
		Decision: PermissionAllowOnce,
		PlanApproval: &PlanApprovalDecision{
			RequestID:    request.RequestID,
			PlanRevision: request.PlanRevision,
			Approved:     true,
			Confirmed:    true,
			TargetMode:   target,
		},
	}
}

func planExitTestTool(executions *atomic.Int32) tools.ToolImpl {
	return tools.ToolImpl{
		Info:                 &schema.ToolInfo{Name: "ExitPlanMode"},
		NeedsPermissions:     true,
		IsPlanModeTransition: true,
		ExecuteCtx: func(context.Context, string) (string, error) {
			if executions != nil {
				executions.Add(1)
			}
			return "Plan mode exited.", nil
		},
	}
}
