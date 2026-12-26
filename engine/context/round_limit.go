package promptctx

import (
	"context"

	"github.com/cloudwego/eino/schema"
)

// RoundLimit records only the system text composed for this model round.
// A transport must never infer a trusted reminder from transcript text.
type RoundLimit struct {
	base, full, notice string
}

type roundLimitKey struct{}

// AppendRoundLimit keeps the ordinary prompt intact for token accounting and
// for transports that only support an initial system message.
func AppendRoundLimit(prompt *schema.Message) (*schema.Message, RoundLimit) {
	fields := map[string]string{
		"Round limit": "This is the final model round for this request. A tool call can still run, but there will be no subsequent round to read its result or reply. If the existing observations satisfy the request, report them now. Identify any outcome that remains unverified.",
	}
	full := AppendSystemContext(prompt, fields)
	if prompt == nil || prompt.Content == "" {
		return full, RoundLimit{}
	}
	return full, RoundLimit{base: prompt.Content, full: full.Content, notice: renderInlineContext(fields)}
}

// Bind carries the projection through retries without editing session history.
func (l RoundLimit) Bind(ctx context.Context) context.Context {
	if l.base == "" {
		return ctx
	}
	return context.WithValue(ctx, roundLimitKey{}, l)
}

// WithTrailingRoundLimit returns a wire-only copy after an intact tool batch.
func WithTrailingRoundLimit(ctx context.Context, input []*schema.Message) []*schema.Message {
	l, ok := ctx.Value(roundLimitKey{}).(RoundLimit)
	if !ok || len(input) < 3 || input[0] == nil || input[0].Role != schema.System || input[0].Content != l.full || !endsInToolBatch(input) {
		return input
	}
	first := *input[0]
	first.Content = l.base
	out := make([]*schema.Message, len(input)+1)
	out[0] = &first
	copy(out[1:], input[1:])
	out[len(input)] = schema.SystemMessage(l.notice)
	return out
}

func endsInToolBatch(input []*schema.Message) bool {
	i := len(input) - 1
	for i > 0 && input[i] != nil && input[i].Role == schema.Tool {
		i--
	}
	assistant := input[i]
	results := input[i+1:]
	if assistant == nil || assistant.Role != schema.Assistant || len(results) == 0 || len(assistant.ToolCalls) != len(results) {
		return false
	}
	seen := make(map[string]bool, len(results))
	for j, result := range results {
		id := assistant.ToolCalls[j].ID
		if id == "" || seen[id] || id != result.ToolCallID {
			return false
		}
		seen[id] = true
	}
	return true
}
