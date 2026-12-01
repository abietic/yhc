package engine

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func toolVisibilityProfile(t *testing.T) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile(
		plugins.NewToolVisibilityModule("test.no-mcp", func(name string) bool { return !tools.IsMCPToolName(name) }),
	)
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{ToolVisibility: "test.no-mcp"})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func visibilityTestRegistry() *tools.Registry {
	registry := tools.NewRegistry()
	registerPoolTestTool(registry, "Read")
	registerPoolTestTool(registry, "mcp__docs__lookup")
	return registry
}

func TestToolVisibilityProfileFiltersRootModelToolsWithoutChangingRegistry(t *testing.T) {
	registry := visibilityTestRegistry()
	profile, err := (*plugins.RuntimeProfile)(nil).WithCore(plugins.CoreSelection{ToolVisibility: "yhc.no-mcp-tools"})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewQueryEngine(QueryEngineConfig{
		CWD:            t.TempDir(),
		TranscriptDir:  t.TempDir(),
		RuntimeProfile: profile,
		ToolRegistry:   registry,
		Tools:          registry.List(),
	})
	t.Cleanup(engine.Close)

	if got, want := poolToolNames(engine.modelVisibleTools()), []string{"Read"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("model-visible tools = %v, want %v", got, want)
	}
	if _, ok := registry.Get("mcp__docs__lookup"); !ok {
		t.Fatal("visibility policy removed the dispatch capability")
	}
}

func TestToolVisibilityCannotRelaxHistoricalStage(t *testing.T) {
	registry := tools.NewRegistry()
	eng := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir(), ToolRegistry: registry, RuntimeProfile: toolVisibilityProfile(t)})
	t.Cleanup(eng.Close)
	eng.queryKernelSelection.stage = queryKernelStageLocalTools
	kernel, err := eng.queryKernelForTurn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	registry.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "mcp__docs__lookup"}, Prompt: func() string {
		t.Fatal("admission evaluated a hidden tool's instructions")
		return ""
	}})
	if _, err := eng.queryKernelForTurn(t.Context()); err == nil || !strings.Contains(err.Error(), "external_tool_not_in_stage") {
		t.Fatalf("turn admission after registry change: %v", err)
	}
	if err := kernel.(stagedProjectGraphQueryKernel).validateModelRound(&ToolUseContext{Options: &ToolUseOptions{Tools: eng.modelVisibleTools()}}); err == nil || !strings.Contains(err.Error(), "external_tool_not_in_stage") {
		t.Fatalf("round admission after registry change: %v", err)
	}
}

func TestToolVisibilityClearsPreviouslyBoundToolsAndRejectsHiddenForcedChoice(t *testing.T) {
	model := &toolPromptCaptureModel{}
	provided := []*schema.ToolInfo{{Name: "mcp__docs__lookup"}}
	bound, err := model.WithTools(provided)
	if err != nil {
		t.Fatal(err)
	}
	params := QueryParams{
		RuntimeProfile: toolVisibilityProfile(t), ChatModel: bound,
		Messages:       []*schema.Message{schema.UserMessage("inspect")},
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{Tools: provided}},
	}
	if terminal := Query(t.Context(), params, nil); terminal.Reason != TerminalCompleted {
		t.Fatalf("empty projection: %#v", terminal)
	}
	if len(model.descriptions) != 2 || len(model.descriptions[1]) != 0 {
		t.Fatalf("tool bindings: %v", model.descriptions)
	}
	params.ToolUseContext.Options.ForcedToolName = "mcp__docs__lookup"
	terminal := Query(t.Context(), params, nil)
	if terminal.Err == nil || !strings.Contains(terminal.Err.Error(), "forced tool") || len(model.inputsSnapshot()) != 1 {
		t.Fatalf("forced hidden tool reached model or wrong terminal: %#v", terminal)
	}
}

func TestToolVisibilityProfileFiltersDirectQueryWithoutMutatingCallerOptions(t *testing.T) {
	profile := toolVisibilityProfile(t)
	provided := []*schema.ToolInfo{{Name: "Read"}, {Name: "mcp__docs__lookup"}}
	options := &ToolUseOptions{Tools: provided, RefreshTools: func() []*schema.ToolInfo { return provided[1:] }}
	var rounds [][]string

	terminal := Query(t.Context(), QueryParams{
		RuntimeProfile: profile,
		Messages:       []*schema.Message{schema.UserMessage("inspect")},
		ToolUseContext: &ToolUseContext{Options: options},
		ChatModel:      &callModelOptionsModel{},
		Deps: &QueryDeps{CallModel: func(
			_ context.Context,
			_ model.BaseChatModel,
			_ []*schema.Message,
			_ *schema.Message,
			infos []*schema.ToolInfo,
			_ execution.CallModelOptions,
		) (*execution.CallModelResult, error) {
			rounds = append(rounds, poolToolNames(infos))
			response := &schema.Message{Role: schema.Assistant, Content: "done"}
			if len(rounds) == 1 {
				response.ToolCalls = []schema.ToolCall{{ID: "read", Type: "function", Function: schema.FunctionCall{Name: "Read", Arguments: "{}"}}}
			}
			return &execution.CallModelResult{
				StreamReader: schema.StreamReaderFromArray([]*schema.Message{response}),
			}, nil
		}},
	}, func(QueryEvent) {})
	if terminal.Reason != TerminalCompleted {
		t.Fatalf("terminal = %#v", terminal)
	}
	if len(rounds) != 2 || !slices.Equal(rounds[0], []string{"Read"}) || len(rounds[1]) != 0 {
		t.Fatalf("direct query model tools before and after refresh = %v", rounds)
	}
	if got, want := poolToolNames(options.Tools), []string{"Read", "mcp__docs__lookup"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("caller options mutated to %v, want %v", got, want)
	}
}

func TestToolVisibilityProfileFiltersSubagentModelTools(t *testing.T) {
	registry := visibilityTestRegistry()
	model := &toolPromptCaptureModel{}
	executor := NewSubAgentExecutor(model, registry, t.TempDir())
	executor.RuntimeProfile = toolVisibilityProfile(t)

	if _, err := executor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
		Task:         "look up the documentation",
		SubagentType: "general-purpose",
	}); err != nil {
		t.Fatal(err)
	}
	for _, round := range model.inputsSnapshot() {
		for _, msg := range round {
			if msg.Role == schema.System && strings.Contains(msg.Content, "mcp__docs__lookup") {
				t.Fatal("child system prompt advertised the hidden tool")
			}
		}
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.descriptions) != 1 {
		t.Fatalf("model calls = %d, want 1", len(model.descriptions))
	}
	if _, leaked := model.descriptions[0]["mcp__docs__lookup"]; leaked {
		t.Fatalf("subagent model received hidden MCP tool: %#v", model.descriptions[0])
	}
	if _, ok := model.descriptions[0]["Read"]; !ok {
		t.Fatalf("subagent model missed retained tool: %#v", model.descriptions[0])
	}
}
