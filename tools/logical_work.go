package tools

import (
	"context"
	"errors"
	"strings"
)

// TodoScope identifies one exact legacy Todo projection within a root Session.
type TodoScope struct {
	SessionID string
	AgentID   string
}

// TodoAuthority is the QueryEngine-bound Todo compatibility surface. Its
// implementation owns persistence and returns only the current legacy view.
type TodoAuthority interface {
	Todos(TodoScope) ([]TodoItem, error)
	ReplaceTodos(TodoScope, []TodoItem) error
}

type (
	logicalWorkAuthorityCtxKey       struct{}
	nonSessionLogicalWorkScopeCtxKey struct{}
)

// WithLogicalWorkAuthority binds the root-lineage logical-work owner to tool
// execution. A durable Session context without this binding fails closed.
func WithLogicalWorkAuthority(
	ctx context.Context,
	authority TodoAuthority,
) context.Context {
	if authority == nil {
		return ctx
	}
	return context.WithValue(ctx, logicalWorkAuthorityCtxKey{}, authority)
}

// WithNonSessionLogicalWorkScope marks a direct embedding as an opaque
// process-local compatibility scope. It never names or persists a Session.
func WithNonSessionLogicalWorkScope(
	ctx context.Context,
	scope string,
) context.Context {
	return context.WithValue(
		ctx,
		nonSessionLogicalWorkScopeCtxKey{},
		strings.TrimSpace(scope),
	)
}

func logicalWorkAuthorityFromCtx(ctx context.Context) TodoAuthority {
	if ctx == nil {
		return nil
	}
	authority, _ := ctx.Value(logicalWorkAuthorityCtxKey{}).(TodoAuthority)
	return authority
}

func nonSessionLogicalWorkScopeFromCtx(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	scope, _ := ctx.Value(nonSessionLogicalWorkScopeCtxKey{}).(string)
	return strings.TrimSpace(scope)
}

func durableLogicalWorkScopeError(ctx context.Context) error {
	if strings.TrimSpace(SessionIDFromCtx(ctx)) == "" {
		return nil
	}
	return errors.New(
		"workboard authority: durable Session scope has no LogicalWorkAdapter",
	)
}

func todoScopeFromCtx(ctx context.Context) TodoScope {
	return TodoScope{
		SessionID: strings.TrimSpace(SessionIDFromCtx(ctx)),
		AgentID:   strings.TrimSpace(AgentIDFromCtx(ctx)),
	}
}
