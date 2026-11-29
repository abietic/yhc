package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestAgentToolKeepsTextFromSeparateChildRoundsDistinct(t *testing.T) {
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info:       &schema.ToolInfo{Name: "Read"},
		IsReadOnly: true,
		ExecuteCtx: func(context.Context, string) (string, error) {
			return "fixture evidence", nil
		},
	})
	mdl := &canonicalScriptModel{responses: []canonicalModelResponse{
		{chunks: []*schema.Message{{
			Role:      schema.Assistant,
			Content:   "Checking inputs.",
			ToolCalls: []schema.ToolCall{canonicalNamedToolCall("read-first", "Read", `{"path":"first"}`)},
		}}},
		{chunks: []*schema.Message{{
			Role:      schema.Assistant,
			ToolCalls: []schema.ToolCall{canonicalNamedToolCall("read-second", "Read", `{"path":"second"}`)},
		}}},
		{chunks: []*schema.Message{
			{Role: schema.Assistant, Content: "Final "},
			{Role: schema.Assistant, Content: "result."},
		}},
	}}
	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	runner.SetExecutor(NewSubAgentExecutor(mdl, registry, t.TempDir()))
	ctx, cancel := context.WithTimeout(tools.WithAgentRunner(t.Context(), runner), 5*time.Second)
	defer cancel()

	reply, err := tools.AgentTool().ExecuteCtx(ctx, `{"description":"Check input files","prompt":"Verify the inputs","subagent_type":"verification"}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Result:\nChecking inputs.\n\nFinal result.\n\nTurns used: 3"
	if !strings.Contains(reply, want) {
		t.Fatalf("Agent tool result = %q, want it to contain %q", reply, want)
	}
}
