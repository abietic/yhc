package tools

import (
	"context"
	"reflect"
	"testing"
)

func TestTodoWriteUsesTrustedSessionAndAgentScope(t *testing.T) {
	tool := TodoWriteTool()
	if tool.ExecuteCtx == nil || tool.Execute != nil {
		t.Fatal("TodoWrite must use context-aware execution only")
	}

	rootSession := "todo-root-session"
	otherSession := "todo-other-session"
	agentID := "todo-child-agent"
	for _, scope := range []struct {
		sessionID string
		agentID   string
	}{
		{sessionID: rootSession},
		{sessionID: rootSession, agentID: agentID},
		{sessionID: otherSession, agentID: agentID},
		{sessionID: "forged-session"},
	} {
		SetTodoListForAgent(scope.sessionID, scope.agentID, nil)
		t.Cleanup(func() {
			SetTodoListForAgent(scope.sessionID, scope.agentID, nil)
		})
	}

	rootItems := []TodoItem{{
		Content:    "Verify root scope",
		Status:     "in_progress",
		ActiveForm: "Verifying root scope",
	}}
	rootCtx := WithNonSessionLogicalWorkScope(
		context.Background(),
		rootSession,
	)
	if _, err := tool.ExecuteCtx(
		rootCtx,
		`{"session_id":"forged-session","todos":[{"content":"Verify root scope","status":"in_progress","activeForm":"Verifying root scope"}]}`,
	); err != nil {
		t.Fatal(err)
	}
	if got := GetTodoList(rootSession); !reflect.DeepEqual(got, rootItems) {
		t.Fatalf("root todos = %#v, want %#v", got, rootItems)
	}
	if got := GetTodoList("forged-session"); got != nil {
		t.Fatalf("model-supplied session_id selected state: %#v", got)
	}

	childItems := []TodoItem{{
		Content:    "Verify child scope",
		Status:     "pending",
		ActiveForm: "Verifying child scope",
	}}
	childCtx := WithAgentID(
		WithNonSessionLogicalWorkScope(context.Background(), rootSession),
		agentID,
	)
	if _, err := tool.ExecuteCtx(
		childCtx,
		`{"todos":[{"content":"Verify child scope","status":"pending","activeForm":"Verifying child scope"}]}`,
	); err != nil {
		t.Fatal(err)
	}
	if got := GetTodoListForAgent(rootSession, agentID); !reflect.DeepEqual(got, childItems) {
		t.Fatalf("child todos = %#v, want %#v", got, childItems)
	}
	if got := GetTodoList(rootSession); !reflect.DeepEqual(got, rootItems) {
		t.Fatalf("child write changed root todos: %#v", got)
	}
	if got := GetTodoListForAgent(otherSession, agentID); got != nil {
		t.Fatalf("child todos crossed Session boundary: %#v", got)
	}

	if _, err := tool.ExecuteCtx(
		childCtx,
		`{"todos":[{"content":"Verify child scope","status":"completed","activeForm":"Verifying child scope"}]}`,
	); err != nil {
		t.Fatal(err)
	}
	if got := GetTodoListForAgent(rootSession, agentID); got != nil {
		t.Fatalf("completed child list was not cleared: %#v", got)
	}
}
