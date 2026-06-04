package execution

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// SideQueryOptions holds the narrow set of direct-model options needed by
// helper/classifier-style calls outside the main query loop.
type SideQueryOptions struct {
	SystemPrompt    string
	Messages        []*schema.Message
	Tools           []*schema.ToolInfo
	Model           string
	ToolChoice      string
	ForcedToolName  string
	MaxOutputTokens *int
	QuerySource     string
}

// SideQuery performs a lightweight direct model call that still reuses the
// default runtime seam for tool binding, model selection, and tool-choice
// forwarding.
func SideQuery(ctx context.Context, chatModel model.BaseChatModel, opts SideQueryOptions) (*schema.Message, error) {
	if chatModel == nil {
		return nil, fmt.Errorf("side query: chat model is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var systemPrompt *schema.Message
	if text := strings.TrimSpace(opts.SystemPrompt); text != "" {
		systemPrompt = &schema.Message{Role: schema.System, Content: text}
	}

	callResult, err := CallModel(ctx, chatModel, opts.Messages, systemPrompt, opts.Tools, CallModelOptions{
		SystemPrompt:    systemPrompt,
		Signal:          ctx,
		Model:           opts.Model,
		ToolChoice:      opts.ToolChoice,
		ForcedToolName:  opts.ForcedToolName,
		MaxOutputTokens: opts.MaxOutputTokens,
		QuerySource:     opts.QuerySource,
	})
	if err != nil {
		return nil, err
	}

	streamResult, err := ProcessStream(ctx, callResult.StreamReader, nil, func(QueryEvent) {})
	if err != nil {
		return nil, err
	}
	if streamResult.Withheld != nil {
		message := strings.TrimSpace(streamResult.Withheld.Content)
		if message == "" {
			message = "model withheld response"
		}
		if reason := strings.TrimSpace(streamResult.WithheldReason); reason != "" {
			return nil, fmt.Errorf("side query withheld api error (%s): %s", reason, message)
		}
		return nil, fmt.Errorf("side query withheld api error: %s", message)
	}
	if len(streamResult.AssistantMessages) == 0 {
		return nil, fmt.Errorf("side query returned no assistant message")
	}

	return streamResult.AssistantMessages[len(streamResult.AssistantMessages)-1], nil
}
