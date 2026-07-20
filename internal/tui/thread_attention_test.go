package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/tools"
)

func TestThreadAttentionWaitsForOwnerSwitchAndReplaysOnlyUnresolved(t *testing.T) {
	app, catalog, _ := newThreadNavigationTestApp(t)
	for i := range catalog.Threads {
		if catalog.Threads[i].ThreadID == "child-alpha" {
			catalog.Threads[i].Mode = engine.ThreadModeLiveAttach
			catalog.Threads[i].QuestionCount = 1
		}
	}
	responseCh := make(chan PermissionResponse, 1)
	cmd := app.enqueueThreadAttention(threadAttentionRequest{
		ID: "question-1", ThreadID: "child-alpha", AgentID: "agent-alpha",
		Kind: threadAttentionQuestion, Tool: "AskUserQuestion",
		Input:  `{"questions":[{"question":"Choose","options":[{"label":"A"}]}]}`,
		Source: "callback", responseCh: responseCh,
	})
	if cmd != nil || app.state != StateChat || app.questionDialog.IsVisible() {
		t.Fatalf("inactive question opened globally: state=%v visible=%v", app.state, app.questionDialog.IsVisible())
	}
	if status := app.threadAttentionStatus(); !strings.Contains(status, "attention:1 @alpha scout") {
		t.Fatalf("inactive attention status = %q", status)
	}

	if err := app.activateThreadByID("child-alpha"); err != nil {
		t.Fatal(err)
	}
	if app.state != StateAskUser || !app.questionDialog.IsVisible() || app.activeThreadViewID() != "child-alpha" {
		t.Fatalf("owner switch did not present question: state=%v active=%q", app.state, app.activeThreadViewID())
	}
	app.resolveThreadAttention("question-1", PermissionAllow)
	select {
	case response := <-responseCh:
		if response != PermissionAllow {
			t.Fatalf("question response = %v", response)
		}
	default:
		t.Fatal("question callback was not released")
	}
	if app.threadAttentionStatus() != "" || app.state != StateChat {
		t.Fatalf("resolved question remained visible: status=%q state=%v", app.threadAttentionStatus(), app.state)
	}

	if err := app.activateThreadByID("leader-thread"); err != nil {
		t.Fatal(err)
	}
	if err := app.activateThreadByID("child-alpha"); err != nil {
		t.Fatal(err)
	}
	if app.state == StateAskUser {
		t.Fatal("resolved question replayed after thread switch")
	}
}

func TestThreadAttentionMergesCanonicalCallbackBeforePresentation(t *testing.T) {
	app := New(Config{Resumed: true})
	app.rebindLeaderThreadView("leader-thread")
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "permission-1", ThreadID: "leader-thread", Kind: threadAttentionPermission,
		Tool: "Bash", Input: `{"command":"make test"}`, Source: "callback",
	})
	if app.state == StatePermission {
		t.Fatal("passive callback event presented before its response handle arrived")
	}
	responseCh := make(chan PermissionResponse, 1)
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "permission-1", ThreadID: "leader-thread", Kind: threadAttentionPermission,
		Tool: "Bash", Input: `{"command":"make test"}`, SessionScope: "approve tests",
		Source: "callback", responseCh: responseCh,
	})
	if app.state != StatePermission {
		t.Fatalf("callback handle did not activate canonical request: state=%v", app.state)
	}
	app.resolveThreadAttention("permission-1", PermissionDeny)
	select {
	case response := <-responseCh:
		if response != PermissionDeny {
			t.Fatalf("permission response = %v", response)
		}
	default:
		t.Fatal("permission callback was not released")
	}
}

func TestThreadAttentionPreservesPlanTargetBeforeCallbackRelease(t *testing.T) {
	app := New(Config{Resumed: true})
	responseCh := make(chan PermissionResponse, 1)
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "plan-1", ThreadID: app.activeThreadViewID(),
		Kind: threadAttentionPlan, Tool: "ExitPlanMode", Source: "callback",
		PlanApproval: &engine.PlanApprovalRequest{
			RequestID: "plan-1", PlanRevision: 2,
		},
		responseCh: responseCh,
	})
	app.planDialog.selectedIdx = 2
	app.resolveThreadAttention("plan-1", PermissionAllow)

	responseData := app.takeThreadAttentionResponse("plan-1")
	if responseData.planTarget != permission.ModeBypassPermissions ||
		!responseData.planConfirmed {
		t.Fatalf("plan response data = %#v", responseData)
	}
	if response := <-responseCh; response != PermissionAllow {
		t.Fatalf("callback response = %v", response)
	}
}

func TestP138ColdProjectGraphAttentionEnqueuesTargetedResume(t *testing.T) {
	t.Setenv(
		"EINO_AGENT_INTERNAL_PROJECT_GRAPH_CANARY",
		"local_tools",
	)
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "TUIWrite"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			return "ok", nil
		},
	})
	chatModel := &tuiRecoveryModel{responses: []*schema.Message{{
		Role: schema.Assistant,
		ToolCalls: []schema.ToolCall{{
			ID:   "tui-graph-write",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      "TUIWrite",
				Arguments: `{}`,
			},
		}},
	}}}
	root := t.TempDir()
	query := engine.NewQueryEngine(engine.QueryEngineConfig{
		SessionID:      "tui-graph-session",
		ThreadID:       "tui-graph-thread",
		TranscriptDir:  root,
		CWD:            root,
		ChatModel:      chatModel,
		ToolRegistry:   registry,
		ToolSelection:  &tools.ToolSelection{Names: []string{"TUIWrite"}},
		PermissionMode: permission.ModeDefault,
		MaxTurns:       2,
		PermissionPrompt: func(
			context.Context,
			engine.PermissionPromptRequest,
		) engine.PermissionInteractionResult {
			t.Fatal("ProjectGraph must not call the blocking TUI adapter")
			return engine.PermissionInteractionResult{
				Decision: engine.PermissionDeny,
			}
		},
	})
	t.Cleanup(query.Close)
	events, _ := query.SubmitMessage(
		context.Background(),
		"request graph permission",
	)
	var request *engine.PermissionRequestEvent
	for event := range events {
		if event.Type == engine.EventPermissionRequest {
			request = event.PermissionRequest
		}
	}
	if request == nil || request.Source != "project_graph" {
		t.Fatalf("project graph request = %#v", request)
	}

	app := New(Config{Resumed: true, Engine: query})
	app.rebindLeaderThreadView("tui-graph-thread")
	app.enqueueThreadAttention(threadAttentionRequest{
		ID:           request.ToolUseID,
		ThreadID:     "tui-graph-thread",
		Kind:         threadAttentionPermission,
		Tool:         request.ToolName,
		Input:        `{}`,
		SessionScope: request.Message,
		SessionID:    "tui-graph-session",
		Source:       "project_graph",
	})
	app.resolveThreadAttention(request.ToolUseID, PermissionAllow)

	items := query.RuntimeItems()
	if len(items) != 1 ||
		items[0].Kind != engine.RuntimeItemPermissionDecision ||
		items[0].PermissionDecision == nil ||
		items[0].PermissionDecision.RequestID != request.ToolUseID {
		t.Fatalf("targeted graph resume items = %#v", items)
	}
}

func TestRepeatedToolAttentionMergesCallbackAndEngineEventByID(t *testing.T) {
	app := New(Config{Resumed: true})
	app.rebindLeaderThreadView("leader-thread")
	app.handleEngineEvent(engine.QueryEvent{Type: engine.EventPermissionRequest, PermissionRequest: &engine.PermissionRequestEvent{
		ToolName: "Bash", ToolUseID: "repeat-1", Message: "engine repeated call", Source: "callback", Kind: "repeated_tool", Attempt: 3,
	}})
	if app.state == StatePermission {
		t.Fatal("engine event without callback handle presented a dialog")
	}
	responseCh := make(chan PermissionResponse, 1)
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "repeat-1", ThreadID: "leader-thread", Kind: threadAttentionRepeatedTool, Tool: "Bash",
		SessionScope: "This is the third consecutive identical tool call. Run this call once, or stop and change strategy.", Attempt: 3, Source: "callback", responseCh: responseCh,
	})
	if app.state != StatePermission || !app.dialog.repeatedTool || len(app.threadAttention.requests) != 1 {
		t.Fatalf("repeated callback/event did not merge: state=%v repeated=%v requests=%d", app.state, app.dialog.repeatedTool, len(app.threadAttention.requests))
	}
	app.resolveThreadAttention("repeat-1", PermissionAllow)
	if response := <-responseCh; response != PermissionAllow {
		t.Fatalf("merged repeated-tool response = %v", response)
	}
}

func TestRuntimeRepeatedToolAttentionUsesRepeatedToolDialog(t *testing.T) {
	app := New(Config{Resumed: true})
	app.rebindLeaderThreadView("leader-thread")
	app.threadAttentionProvider = func() []engine.RuntimeThreadAttentionSnapshot {
		return []engine.RuntimeThreadAttentionSnapshot{{ThreadID: "leader-thread", Requests: []engine.RuntimeInteractionSnapshot{{
			ID: "repeat-runtime", Kind: "repeated_tool", ToolName: "Read", Message: "engine repeated call", Attempt: 3, Source: "runtime",
			Input: map[string]any{"file_path": "do-not-render-this-input"},
		}}}}
	}
	app.syncRuntimeThreadAttention()
	if app.state != StatePermission || !app.dialog.repeatedTool || app.dialog.toolInput != "" {
		t.Fatalf("runtime repeated-tool mapping failed: state=%v repeated=%v input=%q", app.state, app.dialog.repeatedTool, app.dialog.toolInput)
	}
	if plain := stripANSIForTest(app.dialog.Overlay("", 100, 30)); strings.Contains(plain, "do-not-render-this-input") {
		t.Fatalf("repeated-tool dialog rendered raw tool input: %q", plain)
	}
}

func TestP172RuntimePlanAttentionReprojectsExactApprovalIdentity(t *testing.T) {
	app := New(Config{Resumed: true})
	app.rebindLeaderThreadView("leader-thread")
	app.threadAttentionProvider = func() []engine.RuntimeThreadAttentionSnapshot {
		return []engine.RuntimeThreadAttentionSnapshot{{
			SessionID: "session-1",
			ThreadID:  "leader-thread",
			Requests: []engine.RuntimeInteractionSnapshot{{
				ID: "exit-1", Kind: "plan_approval",
				ToolName: "ExitPlanMode", Source: "runtime",
				PlanRevision:   5,
				PlanFile:       "/tmp/.claude/plans/session-1.md",
				PlanReturnMode: string(permission.ModeBypassPermissions),
			}},
		}}
	}
	app.syncRuntimeThreadAttention()
	request, ok := app.threadAttention.get("exit-1")
	if !ok || request.PlanApproval == nil ||
		request.PlanApproval.RequestID != "exit-1" ||
		request.PlanApproval.PlanRevision != 5 ||
		request.PlanApproval.PlanFileIdentity !=
			"/tmp/.claude/plans/session-1.md" ||
		request.PlanApproval.ReturnMode != permission.ModeBypassPermissions {
		t.Fatalf("runtime Plan attention = %#v", request)
	}
}

func TestThreadAttentionCancellationAndCanonicalResolutionDoNotReplay(t *testing.T) {
	app, _, _ := newThreadNavigationTestApp(t)
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "cancel-1", ThreadID: "child-alpha", AgentID: "agent-alpha",
		Kind: threadAttentionPermission, Tool: "Write", Source: "callback", responseCh: make(chan PermissionResponse, 1),
	})
	app.cancelThreadAttention("cancel-1")
	if app.threadAttentionStatus() != "" {
		t.Fatalf("canceled attention remained: %q", app.threadAttentionStatus())
	}
	if err := app.activateThreadByID("child-alpha"); err != nil {
		t.Fatal(err)
	}
	if app.state == StatePermission {
		t.Fatal("canceled request replayed on owner switch")
	}

	canonical := []engine.RuntimeThreadAttentionSnapshot{{
		SessionID: "session-1", ThreadID: "child-alpha", AgentID: "agent-alpha", Status: engine.RuntimeThreadCompleted,
		Requests: []engine.RuntimeInteractionSnapshot{{
			ID: "terminal-question", Kind: "question", ToolName: "AskUserQuestion", Source: "prompter",
			Input: map[string]any{"questions": []any{}}, Sequence: 3,
		}},
	}}
	app.threadAttentionProvider = func() []engine.RuntimeThreadAttentionSnapshot { return canonical }
	app.syncRuntimeThreadAttention()
	if app.state != StateAskUser {
		t.Fatalf("terminal unresolved question was not replayed: state=%v", app.state)
	}
	canonical = nil
	app.syncRuntimeThreadAttention()
	if app.state != StateChat {
		t.Fatalf("canonically resolved question remained open: state=%v", app.state)
	}
	if _, exists := app.threadAttention.get("terminal-question"); exists {
		t.Fatal("canonically resolved question remained in TUI store")
	}
}

func TestThreadAttentionStoreRejectsOverflowWithoutDroppingExistingOwner(t *testing.T) {
	store := newThreadAttentionStore(1)
	first := threadAttentionRequest{ID: "first", ThreadID: "thread-1", Kind: threadAttentionPermission}
	if !store.upsert(first) {
		t.Fatal("first attention request rejected")
	}
	overflowResponse := make(chan PermissionResponse, 1)
	if store.upsert(threadAttentionRequest{ID: "second", ThreadID: "thread-2", responseCh: overflowResponse}) {
		t.Fatal("overflow attention request was accepted")
	}
	if _, exists := store.get("first"); !exists {
		t.Fatal("existing attention owner was dropped on overflow")
	}
	select {
	case response := <-overflowResponse:
		if response != PermissionDeny {
			t.Fatalf("overflow response = %v", response)
		}
	default:
		t.Fatal("overflow callback was not denied")
	}
}

func TestThreadAttentionPreservesQuestionAnswerBeforePresentingNextRequest(t *testing.T) {
	app := New(Config{Resumed: true})
	app.rebindLeaderThreadView("leader-thread")
	firstResponse := make(chan PermissionResponse, 1)
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "question-1", ThreadID: "leader-thread", Kind: threadAttentionQuestion,
		Input: `{"questions":[]}`, Source: "callback", responseCh: firstResponse,
	})
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "question-2", ThreadID: "leader-thread", Kind: threadAttentionQuestion,
		Input: `{"questions":[]}`, Source: "callback", responseCh: make(chan PermissionResponse, 1),
	})
	app.questionDialog.answerJSON = `{"answers":{"Choose":"A"}}`
	app.resolveThreadAttention("question-1", PermissionAllow)
	if app.threadAttention.activeID != "question-2" || app.questionDialog.AnswerJSON() != "" {
		t.Fatalf("next question was not presented/reset: active=%q answer=%q", app.threadAttention.activeID, app.questionDialog.AnswerJSON())
	}
	response := app.takeThreadAttentionResponse("question-1")
	if response.answerJSON != `{"answers":{"Choose":"A"}}` {
		t.Fatalf("stashed answer = %q", response.answerJSON)
	}
	select {
	case <-firstResponse:
	default:
		t.Fatal("first callback was not released")
	}
}
