package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// QueryGraphConfig holds configuration for the query graph.
type QueryGraphConfig struct {
	MaxTurns int
}

// BuildQueryGraph constructs the eino compose.Graph for the query loop.
// Each iteration through the graph is one turn of the agent loop.
func BuildQueryGraph(
	ctx context.Context,
	chatModel model.BaseChatModel,
	toolsNode *compose.ToolsNode,
	config *QueryGraphConfig,
) (*compose.Graph[[]*schema.Message, *schema.Message], error) {
	g := compose.NewGraph[[]*schema.Message, *schema.Message](
		compose.WithGenLocalState(func(ctx context.Context) *QueryState {
			return &QueryState{
				Messages:  make([]*schema.Message, 0),
				TurnCount: 1,
			}
		}),
	)

	// Node 1: Pre-model — pass-through (compaction will be added later)
	_ = g.AddLambdaNode("pre_model",
		compose.InvokableLambda(func(ctx context.Context, input []*schema.Message) ([]*schema.Message, error) {
			return input, nil
		}),
		compose.WithNodeName("PreModel"),
	)

	// Node 2: ChatModel — streaming LLM call
	_ = g.AddChatModelNode("chat_model", chatModel,
		compose.WithNodeName("ChatModel"),
	)

	// Node 3: Tools — tool execution
	_ = g.AddToolsNode("tools", toolsNode,
		compose.WithNodeName("Tools"),
	)

	// Branch from chat_model: tool_use → tools, otherwise → END
	_ = g.AddBranch("chat_model", compose.NewStreamGraphBranch(
		func(ctx context.Context, sr *schema.StreamReader[*schema.Message]) (string, error) {
			msg, err := sr.Recv()
			if err != nil && !errors.Is(err, io.EOF) {
				return "", err
			}
			sr.Close()
			if msg != nil && len(msg.ToolCalls) > 0 {
				return "tools", nil
			}
			return compose.END, nil
		},
		map[string]bool{
			"tools":     true,
			compose.END: true,
		},
	))

	// Graph topology
	_ = g.AddEdge(compose.START, "pre_model")
	_ = g.AddEdge("pre_model", "chat_model")
	_ = g.AddEdge("tools", "pre_model") // loop back

	maxSteps := math.MaxInt
	if config != nil && config.MaxTurns < 0 {
		return nil, fmt.Errorf("max turns must be zero (unlimited) or positive")
	}
	if config != nil && config.MaxTurns > 0 {
		if config.MaxTurns <= math.MaxInt-10 {
			maxSteps = config.MaxTurns + 10
		}
	}

	_, err := g.Compile(ctx,
		compose.WithMaxRunSteps(maxSteps),
		compose.WithNodeTriggerMode(compose.AnyPredecessor),
		compose.WithGraphName("QueryLoop"),
	)
	if err != nil {
		return nil, err
	}

	return g, nil
}
