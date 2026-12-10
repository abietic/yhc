package engine

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/execution"
	enginemodel "github.com/abietic/yhc/engine/model"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/tools"
)

func TestModelRoundDesktopScreenshotToolsFollowAttemptImageCapability(t *testing.T) {
	tools := []*schema.ToolInfo{
		{Name: "mcp__yhc-chat-browser__observe"},
		{Name: "mcp__yhc-chat-browser__screenshot"},
		{Name: "mcp__yhc-chat-browser__browser_take_screenshot"},
		{Name: "mcp__yhc-computer-use__screenshot"},
		{Name: "mcp__third-party__screenshot"},
	}
	primary := provider.RoleCallSnapshot{
		Role: "main", Selector: "primary", ProfileID: "primary", Provider: "agenticopenai",
		APIModel: "gpt-4o", RouteIdentityDigest: "primary",
		Metadata: enginemodel.EffectiveModelMetadata{
			Images: enginemodel.MetadataField[bool]{Value: false, Source: "profile-override"},
		},
	}
	fallback := provider.RoleCallSnapshot{
		Role: "main", Selector: "fallback", ProfileID: "fallback", Provider: "agenticopenai",
		APIModel: "deepseek-v4-pro", RouteIdentityDigest: "fallback",
		Metadata: enginemodel.EffectiveModelMetadata{
			Images: enginemodel.MetadataField[bool]{Value: true, Source: "profile-override"},
		},
	}
	resolver := &p294FailoverResolver{chain: provider.FailoverChainSnapshot{
		Role: "main", Primary: primary,
		Alternates: []provider.FailoverCandidateSnapshot{{ProfileID: "fallback", Call: fallback}},
		On:         []string{"overloaded"}, MaxSwitches: 1, MaxProviderCalls: 6, MaxElapsedMS: 10_000,
	}}
	var names [][]string
	calls := 0
	round := runCanonicalModelRound(t.Context(), canonicalModelRoundInput{
		params: QueryParams{
			ChatModel: &canonicalScriptModel{}, QuerySource: QuerySourceSDK,
			modelResolver:  resolver,
			modelCall:      &modelCallIdentity{Role: "main", Selector: "primary", Profile: "primary", APIModel: "gpt-4o"},
			retryBaseDelay: time.Millisecond,
			ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "primary", Tools: tools}},
		},
		deps: &QueryDeps{UUID: func() string { return "desktop-screenshot" }, CallModel: func(
			_ context.Context,
			_ model.BaseChatModel,
			_ []*schema.Message,
			_ *schema.Message,
			received []*schema.ToolInfo,
			_ execution.CallModelOptions,
		) (*execution.CallModelResult, error) {
			calls++
			var namesForCall []string
			for _, tool := range received {
				namesForCall = append(namesForCall, tool.Name)
			}
			names = append(names, namesForCall)
			if calls <= execution.Max529Retries {
				return nil, errors.New("overloaded_error: 529 fixture")
			}
			return &execution.CallModelResult{StreamReader: schema.StreamReaderFromArray([]*schema.Message{{
				Role: schema.Assistant, Content: "done", ResponseMeta: &schema.ResponseMeta{FinishReason: "stop"},
			}})}, nil
		}},
		messagesForQuery: []*schema.Message{schema.UserMessage("fixture")},
		fullSystemPrompt: schema.SystemMessage("fixture"),
		toolUseContext:   &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "primary", Tools: tools}},
		yield:            func(QueryEvent) {},
	})
	if round.terminal != nil {
		t.Fatal(round.terminal)
	}
	if len(names) != execution.Max529Retries+1 {
		t.Fatalf("provider calls = %d, want %d", len(names), execution.Max529Retries+1)
	}
	withoutDesktopScreenshots := []string{"mcp__yhc-chat-browser__observe", "mcp__third-party__screenshot"}
	for index := 0; index < execution.Max529Retries; index++ {
		if !reflect.DeepEqual(names[index], withoutDesktopScreenshots) {
			t.Fatalf("primary attempt %d tools = %v, want %v", index, names[index], withoutDesktopScreenshots)
		}
	}
	if !reflect.DeepEqual(names[len(names)-1], []string{
		"mcp__yhc-chat-browser__observe",
		"mcp__yhc-chat-browser__screenshot",
		"mcp__yhc-chat-browser__browser_take_screenshot",
		"mcp__yhc-computer-use__screenshot",
		"mcp__third-party__screenshot",
	}) {
		t.Fatalf("visual fallback tools = %v", names[len(names)-1])
	}
	if !round.mediaSupported {
		t.Fatal("visual fallback did not retain image delivery for its following tool round")
	}
}

func TestModelRoundBindsEmptyToolsAfterTextRouteRemovesDesktopScreenshots(t *testing.T) {
	var received []*schema.ToolInfo
	var options execution.CallModelOptions
	round := runCanonicalModelRound(t.Context(), canonicalModelRoundInput{
		params: QueryParams{
			ChatModel: &canonicalScriptModel{}, QuerySource: QuerySourceSDK,
			modelCall: &modelCallIdentity{
				Selector: "selected", Profile: "selected", APIModel: "gpt-4o",
				Images: enginemodel.MetadataField[bool]{Value: false, Source: "profile-override"},
			},
			ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{
				MainLoopModel: "selected",
				Tools: []*schema.ToolInfo{{
					Name: "mcp__yhc-chat-browser__browser_take_screenshot",
				}},
			}},
		},
		deps: &QueryDeps{CallModel: func(
			_ context.Context,
			_ model.BaseChatModel,
			_ []*schema.Message,
			_ *schema.Message,
			tools []*schema.ToolInfo,
			opts execution.CallModelOptions,
		) (*execution.CallModelResult, error) {
			received = tools
			options = opts
			return &execution.CallModelResult{StreamReader: schema.StreamReaderFromArray([]*schema.Message{{
				Role: schema.Assistant, Content: "done", ResponseMeta: &schema.ResponseMeta{FinishReason: "stop"},
			}})}, nil
		}},
		messagesForQuery: []*schema.Message{schema.UserMessage("fixture")},
		fullSystemPrompt: schema.SystemMessage("fixture"),
		toolUseContext: &ToolUseContext{Options: &ToolUseOptions{
			MainLoopModel: "selected",
			Tools: []*schema.ToolInfo{{
				Name: "mcp__yhc-chat-browser__browser_take_screenshot",
			}},
		}},
		yield: func(QueryEvent) {},
	})
	if round.terminal != nil {
		t.Fatal(round.terminal)
	}
	if len(received) != 0 {
		t.Fatalf("tools = %#v, want empty after screenshot filtering", received)
	}
	if !options.BindEmptyTools {
		t.Fatal("BindEmptyTools = false after filtering every advertised tool")
	}
}

func TestModelRoundUsesIdentityImageMetadataAndUnknownFallback(t *testing.T) {
	if modelRoundSupportsImages("selected", &modelCallIdentity{
		Selector: "selected", APIModel: "gpt-4o",
		Images: enginemodel.MetadataField[bool]{Value: false, Source: "profile-override"},
	}, nil) {
		t.Fatal("explicit profile image metadata did not override API-model lookup")
	}
	if modelRoundSupportsImages("selected", &modelCallIdentity{
		Selector: "selected", APIModel: "deepseek-v4-pro",
		Images: enginemodel.MetadataField[bool]{Value: true, Source: "unknown"},
	}, nil) {
		t.Fatal("unknown metadata did not fall back to the existing API-model capability lookup")
	}
}

func TestToolExecutorPreservesRoundImageCapability(t *testing.T) {
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "visual-probe"},
		ExecuteCtx: func(ctx context.Context, _ string) (string, error) {
			if !tools.MediaSupported(ctx) {
				return "text", nil
			}
			return "visual", nil
		},
	})
	engine := NewQueryEngine(QueryEngineConfig{
		Model:        "deepseek-v4-pro",
		ToolRegistry: registry,
	})
	result, err := engine.toolExecutor(
		tools.WithMediaSupport(t.Context(), true),
		"visual-probe",
		`{}`,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result != "visual" {
		t.Fatalf("tool executor media support = %q, want visual fallback capability", result)
	}
}

func TestModelRoundRejectsForcedDesktopScreenshotForTextRoute(t *testing.T) {
	called := false
	round := runCanonicalModelRound(t.Context(), canonicalModelRoundInput{
		params: QueryParams{
			ChatModel: &canonicalScriptModel{}, QuerySource: QuerySourceSDK,
			modelCall: &modelCallIdentity{APIModel: "deepseek-v4-pro"},
			ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{
				MainLoopModel:  "deepseek-v4-pro",
				ForcedToolName: "mcp__yhc-computer-use__screenshot",
				Tools:          []*schema.ToolInfo{{Name: "mcp__yhc-computer-use__screenshot"}},
			}},
		},
		deps: &QueryDeps{CallModel: func(
			context.Context, model.BaseChatModel, []*schema.Message, *schema.Message, []*schema.ToolInfo, execution.CallModelOptions,
		) (*execution.CallModelResult, error) {
			called = true
			return nil, nil
		}},
		messagesForQuery: []*schema.Message{schema.UserMessage("fixture")},
		fullSystemPrompt: schema.SystemMessage("fixture"),
		toolUseContext: &ToolUseContext{Options: &ToolUseOptions{
			MainLoopModel:  "deepseek-v4-pro",
			ForcedToolName: "mcp__yhc-computer-use__screenshot",
			Tools:          []*schema.ToolInfo{{Name: "mcp__yhc-computer-use__screenshot"}},
		}},
		yield: func(QueryEvent) {},
	})
	if round.terminal == nil || round.terminal.Reason != TerminalModelError {
		t.Fatalf("terminal = %#v", round.terminal)
	}
	if called {
		t.Fatal("forced screenshot dispatched through text-only route")
	}
}

func TestTextRouteRejectsUnadvertisedDesktopScreenshotBeforePermission(t *testing.T) {
	const name = "mcp__yhc-chat-browser__browser_take_screenshot"
	ctx := tools.WithMediaSupport(t.Context(), false)
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: name}})
	params := QueryParams{ToolRegistry: registry}
	call := &schema.ToolCall{ID: "guessed", Function: schema.FunctionCall{Name: name, Arguments: "{}"}}
	runtime := &canonicalQueryRuntime{params: params}
	if _, err := projectGraphHITLValidatedInput(ctx, runtime, call); err == nil {
		t.Fatal("a hidden screenshot can request permission")
	}
	outcome := executeToolCall(ctx, params, nil, nil, call, nil)
	if outcome.Result == nil || !strings.Contains(outcome.Result.Content, "Use observe") {
		t.Fatalf("hidden tool did not return the available alternative: %#v", outcome.Result)
	}
}
