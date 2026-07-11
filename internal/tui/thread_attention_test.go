package tui

import (
	"strings"
	"testing"

	"github.com/abietic/yhc/engine"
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
