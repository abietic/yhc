package tools

import (
	"context"
	"strings"
	"testing"
)

func TestAdapterFreeDurableLogicalWorkScopeFailsClosed(t *testing.T) {
	ctx := WithSessionID(context.Background(), "durable-session")
	taskTool := TaskListTool()
	if _, err := taskTool.ExecuteCtx(ctx, "{}"); err == nil ||
		!strings.Contains(err.Error(), "has no LogicalWorkAdapter") {
		t.Fatalf("Task durable-scope error = %v", err)
	}

	SetTodoListForAgent("durable-session", "", nil)
	t.Cleanup(func() {
		SetTodoListForAgent("durable-session", "", nil)
	})
	todoTool := TodoWriteTool()
	if _, err := todoTool.ExecuteCtx(
		ctx,
		`{"todos":[{"content":"unsafe","status":"pending","activeForm":"writing unsafe"}]}`,
	); err == nil || !strings.Contains(
		err.Error(),
		"has no LogicalWorkAdapter",
	) {
		t.Fatalf("Todo durable-scope error = %v", err)
	}
	if got := GetTodoList("durable-session"); got != nil {
		t.Fatalf("rejected durable Todo mutated global state: %+v", got)
	}
}

func TestExplicitNonSessionLogicalWorkScopeRetainsCompatibility(t *testing.T) {
	const scope = "opaque-process-scope"
	SetTodoListForAgent(scope, "", nil)
	t.Cleanup(func() {
		SetTodoListForAgent(scope, "", nil)
	})
	ctx := WithNonSessionLogicalWorkScope(context.Background(), scope)
	if _, err := TodoWriteTool().ExecuteCtx(
		ctx,
		`{"todos":[{"content":"local","status":"pending","activeForm":"writing local"}]}`,
	); err != nil {
		t.Fatalf("write process-local Todo: %v", err)
	}
	items := GetTodoList(scope)
	if len(items) != 1 || items[0].Content != "local" {
		t.Fatalf("process-local Todo state = %+v", items)
	}
}
