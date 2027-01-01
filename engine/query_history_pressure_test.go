package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
)

func TestQuerySnipPreservesHealthyLongHistory(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	reasoning := strings.Repeat("fixture reasoning ", 1000)
	toolResult := strings.Repeat("fixture record\n", 1200)
	history := []*schema.Message{
		{Role: schema.User, Content: "Inspect the fixture."},
		{Role: schema.Assistant, Content: "Inspected.", ReasoningContent: reasoning, ToolCalls: []schema.ToolCall{{ID: "snip-read", Type: "function", Function: schema.FunctionCall{Name: "Read", Arguments: `{}`}}}},
		{Role: schema.Tool, ToolCallID: "snip-read", Content: toolResult},
		{Role: schema.Assistant, Content: "Result consumed."},
	}
	for len(history) < 40 {
		history = append(history, &schema.Message{Role: schema.User, Content: "Keep the fixture contract."})
	}
	model := &captureInputModel{}
	events, terminal := collectEvents(context.Background(), QueryParams{
		Messages: history, QuerySource: QuerySourceSDK, ChatModel: model,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "deepseek-flash"}},
	})
	if terminal.Reason != TerminalCompleted || len(model.inputs) != 1 {
		t.Fatalf("terminal=%s calls=%d", terminal.Reason, len(model.inputs))
	}
	var preserved, toolPreserved bool
	for _, msg := range model.inputs[0] {
		if msg.Role == schema.Tool && msg.ToolCallID == "snip-read" {
			toolPreserved = msg.Content == toolResult
		}
		if msg.Role == schema.Assistant && msg.Content == "Inspected." {
			preserved = msg.ReasoningContent == reasoning
			t.Logf("sent_reasoning_bytes=%d original_bytes=%d", len(msg.ReasoningContent), len(reasoning))
		}
	}
	if !preserved || !toolPreserved {
		t.Error("healthy history reasoning or tool output changed before dispatch")
	}
	for _, evt := range events {
		if evt.CompactBoundaryMessage != nil && evt.CompactBoundaryMessage.Extra["subtype"] == "snip_boundary" {
			t.Error("healthy history emitted a snip boundary")
		}
	}
	if history[1].ReasoningContent != reasoning || history[2].Content != toolResult {
		t.Fatal("caller history mutated")
	}
}

func TestQueryPreservesUnconsumedToolRoundUnderPressure(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "16384")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	for _, tc := range []struct {
		name        string
		size        int
		truncated   bool
		attachments bool
	}{
		{name: "collapse", size: 11000},
		{name: "over-budget", size: 40959, truncated: true},
		{name: "over-budget-with-attachments", size: 40959, truncated: true, attachments: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := "first-record" + strings.Repeat("x", tc.size) + "last-record"
			history := []*schema.Message{
				schema.UserMessage("Compare the two measurements."),
				schema.AssistantMessage(strings.Repeat("previous observations ", 80), nil),
				schema.AssistantMessage("", []schema.ToolCall{
					{ID: "large", Type: "function", Function: schema.FunctionCall{Name: "Read", Arguments: `{}`}},
					{ID: "small", Type: "function", Function: schema.FunctionCall{Name: "Bash", Arguments: `{}`}},
				}),
				schema.ToolMessage(content, "large"),
				schema.ToolMessage("measurement=37", "small"),
			}
			if tc.attachments {
				for _, note := range []string{"first observation", "second observation"} {
					history = append(history, &schema.Message{Role: schema.User, Content: note, Extra: map[string]any{"is_meta": true}})
				}
			}
			model := &captureInputModel{}
			terminal := Query(t.Context(), QueryParams{
				Messages: history, QuerySource: QuerySourceSDK, ChatModel: model,
			}, func(QueryEvent) {})
			if terminal.Reason != TerminalCompleted || len(model.inputs) != 1 {
				t.Fatalf("terminal=%s calls=%d", terminal.Reason, len(model.inputs))
			}
			if hasMessageSubtype(model.inputs[0], "compact_summary") != tc.truncated {
				t.Fatal("expected the larger fixture alone to reach deterministic compaction")
			}
			var results []*schema.Message
			var calls []schema.ToolCall
			for _, msg := range model.inputs[0] {
				calls = append(calls, msg.ToolCalls...)
				if msg.Role == schema.Tool {
					results = append(results, msg)
				}
			}
			if len(calls) != 2 || len(results) != 2 || calls[0].ID != "large" || calls[1].ID != "small" ||
				results[0].ToolCallID != "large" || results[1].ToolCallID != "small" || results[1].Content != "measurement=37" {
				t.Fatalf("fresh tool round missing or mispaired: calls=%d results=%d", len(calls), len(results))
			}
			got := results[0].Content
			if !strings.HasPrefix(got, "first-record") || !strings.HasSuffix(got, "last-record") ||
				tc.truncated != (got != content) || len(got) > 30000 || history[3].Content != content {
				t.Fatal("lost result boundaries, bypassed result budget, or mutated original history")
			}
		})
	}
}

func TestQueryCollapseUsesPreparationModel(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	for _, tc := range []struct {
		name        string
		options     ToolUseOptions
		planModel   string
		bytes       int
		collapsed   bool
		preparation string
	}{
		{name: "flash-healthy-above-default-window", options: ToolUseOptions{MainLoopModel: "deepseek-flash"}, bytes: 640000},
		{name: "small-window-pressure", options: ToolUseOptions{MainLoopModel: "gpt-4o"}, bytes: 400000, collapsed: true},
		{name: "budget-only-retains-tool-under-same-pressure", options: ToolUseOptions{MainLoopModel: "gpt-4o"}, bytes: 400000, preparation: "yhc.budget-only"},
		{name: "larger-plan-window", options: ToolUseOptions{MainLoopModel: "gpt-4o", ModelSetting: "opusplan", PermissionMode: permission.ModePlan}, planModel: "deepseek-flash", bytes: 640000},
		{name: "smaller-plan-window", options: ToolUseOptions{MainLoopModel: "deepseek-flash", ModelSetting: "haiku", PermissionMode: permission.ModePlan}, planModel: "gpt-4o", bytes: 400000, collapsed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANTHROPIC_DEFAULT_OPUS_MODEL", tc.planModel)
			t.Setenv("ANTHROPIC_DEFAULT_SONNET_MODEL", tc.planModel)
			// Ordinary assistant text is not a microcompact target. This
			// isolates collapse below the selected model's auto threshold.
			history := []*schema.Message{
				{Role: schema.User, Content: "Inspect the fixture."},
				{Role: schema.Assistant, Content: strings.Repeat("x", tc.bytes)},
				{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "fixture-read", Type: "function", Function: schema.FunctionCall{Name: "Read", Arguments: `{}`}}}},
				{Role: schema.Tool, ToolCallID: "fixture-read", Content: "fixture result"},
				{Role: schema.Assistant, Content: "Result consumed."},
				{Role: schema.User, Content: "Continue."},
			}
			model := &captureInputModel{}
			var base *plugins.RuntimeProfile
			profile, err := base.WithCore(plugins.CoreSelection{Context: tc.preparation})
			if err != nil {
				t.Fatal(err)
			}
			terminal := Query(context.Background(), QueryParams{
				RuntimeProfile: profile,
				Messages:       history, QuerySource: QuerySourceSDK, ChatModel: model,
				ToolUseContext: &ToolUseContext{Options: &tc.options},
			}, func(QueryEvent) {})
			if terminal.Reason != TerminalCompleted || len(model.inputs) != 1 {
				t.Fatalf("terminal=%s calls=%d", terminal.Reason, len(model.inputs))
			}
			var toolPresent bool
			for _, msg := range model.inputs[0] {
				if msg.Role == schema.Tool && msg.ToolCallID == "fixture-read" {
					toolPresent = true
				}
			}
			if toolPresent == tc.collapsed {
				t.Errorf("tool_present=%t want_collapsed=%t", toolPresent, tc.collapsed)
			}
			if hasMessageSubtype(model.inputs[0], "collapse_committed") != tc.collapsed || hasMessageSubtype(model.inputs[0], "compact_summary") {
				t.Error("expected only the model-aware collapse projection")
			}
			if len(history[2].ToolCalls) != 1 || history[3].Content != "fixture result" {
				t.Fatal("collapse mutated caller history")
			}
		})
	}
}

func TestQueryCollapseUsesBoundProfileCapacity(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	for _, tc := range []struct {
		name        string
		window      int
		planWindow  int
		bytes       int
		longHistory bool
		apiSelector bool
		collapsed   bool
	}{
		{name: "large-profile-preserves-prefix", window: 1048576, bytes: 640000},
		{name: "bound-api-alias-preserves-prefix", window: 1048576, bytes: 640000, apiSelector: true},
		{name: "large-profile-above-unknown-blocking-limit", window: 1048576, bytes: 1200000, longHistory: true},
		{name: "small-profile-preserves-pressure-guard", window: 128000, bytes: 400000, collapsed: true},
		{name: "selected-plan-profile-large", window: 128000, planWindow: 1048576, bytes: 640000},
		{name: "selected-plan-profile-small", window: 1048576, planWindow: 128000, bytes: 400000, collapsed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := newP292InventoryResolver(tc.window)
			resolver.snapshot.Entries[0].APIModel = "deepseek-flash"
			if tc.apiSelector {
				resolver.snapshot.Entries[0].APIModel = "fixture-api-model"
			}
			engine := newP292BindingEngine(t, resolver)
			options := &ToolUseOptions{MainLoopModel: "primary"}
			if tc.apiSelector {
				options.MainLoopModel = resolver.snapshot.Entries[0].APIModel
			}
			if tc.planWindow > 0 {
				resolver.snapshot.Entries[1].Metadata.ContextWindowTokens = p292MetadataField(tc.planWindow)
				t.Setenv("ANTHROPIC_DEFAULT_OPUS_MODEL", "secondary")
				options.ModelSetting = "opusplan"
				options.PermissionMode = permission.ModePlan
			}
			history := []*schema.Message{
				{Role: schema.User, Content: "Inspect the fixture."},
				{Role: schema.Assistant, Content: strings.Repeat("x", tc.bytes)},
				{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "profile-read", Type: "function", Function: schema.FunctionCall{Name: "Read", Arguments: `{}`}}}},
				{Role: schema.Tool, ToolCallID: "profile-read", Content: "fixture result"},
				{Role: schema.Assistant, Content: "Result consumed."},
				{Role: schema.User, Content: "Continue."},
			}
			if tc.longHistory {
				for len(history) < 40 {
					history = append(history, &schema.Message{Role: schema.User, Content: "Keep the fixture contract."})
				}
			}
			model := &captureInputModel{}
			terminal := Query(context.Background(), QueryParams{
				Messages: history, QuerySource: QuerySourceSDK, ChatModel: model,
				modelCall: engine.modelCallIdentitySnapshot(), modelResolver: resolver,
				ToolUseContext: &ToolUseContext{Options: options},
			}, func(QueryEvent) {})
			if terminal.Reason != TerminalCompleted || len(model.inputs) != 1 {
				t.Fatalf("terminal=%s calls=%d", terminal.Reason, len(model.inputs))
			}
			toolPresent := false
			for _, message := range model.inputs[0] {
				if message.Role == schema.Tool && message.ToolCallID == "profile-read" {
					toolPresent = message.Content == "fixture result"
				}
			}
			if toolPresent == tc.collapsed {
				t.Errorf("tool_present=%t want_collapsed=%t for authoritative profile window %d", toolPresent, tc.collapsed, tc.window)
			}
			if hasMessageSubtype(model.inputs[0], "collapse_committed") != tc.collapsed {
				t.Error("collapse projection does not follow the bound profile capacity")
			}
			if len(history[2].ToolCalls) != 1 || history[3].Content != "fixture result" {
				t.Fatal("caller history mutated")
			}
		})
	}
}

func TestQueryProfileCapacityKeepsHardBlockingLimit(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	resolver := newP292InventoryResolver(1048576)
	engine := newP292BindingEngine(t, resolver)
	model := &captureInputModel{}
	terminal := Query(context.Background(), QueryParams{
		Messages:    []*schema.Message{{Role: schema.User, Content: strings.Repeat("x", 4400000)}},
		QuerySource: QuerySourceSDK, ChatModel: model,
		modelCall: engine.modelCallIdentitySnapshot(), modelResolver: resolver,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "primary"}},
	}, func(QueryEvent) {})
	if terminal.Reason != TerminalBlockingLimit || len(model.inputs) != 0 {
		t.Fatalf("terminal=%s calls=%d; oversized user requirements must not dispatch", terminal.Reason, len(model.inputs))
	}
}

func TestQueryEngineSubmitUsesBoundProfileCapacity(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	model := &captureInputModel{}
	engine := newP292BindingEngine(t, newP292InventoryResolver(1048576), model)
	engine.messages = []*schema.Message{
		{Role: schema.User, Content: "Inspect the fixture."},
		{Role: schema.Assistant, Content: strings.Repeat("x", 640000)},
		{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "engine-profile-read", Type: "function", Function: schema.FunctionCall{Name: "Read", Arguments: `{}`}}}},
		{Role: schema.Tool, ToolCallID: "engine-profile-read", Content: "fixture result"},
		{Role: schema.Assistant, Content: "Result consumed."},
	}
	events, admission := engine.SubmitMessage(context.Background(), "Continue.")
	if admission.Err != nil {
		t.Fatal(admission.Err)
	}
	var terminal *Terminal
	for event := range events {
		if event.TerminalInfo != nil {
			terminal = event.TerminalInfo
		}
	}
	if terminal == nil || terminal.Reason != TerminalCompleted || len(model.inputs) != 1 {
		t.Fatalf("terminal=%+v model calls=%d", terminal, len(model.inputs))
	}
	for _, message := range model.inputs[0] {
		if message.Role == schema.Tool && message.ToolCallID == "engine-profile-read" && message.Content == "fixture result" {
			return
		}
	}
	t.Fatal("public SubmitMessage collapsed a healthy profile history")
}

func TestPreparationContextWindowAuthority(t *testing.T) {
	resolver := newP292InventoryResolver(1048576)
	engine := newP292BindingEngine(t, resolver)
	identity := engine.modelCallIdentitySnapshot()
	resolver.snapshot.Entries[0].Metadata.ContextWindowTokens = p292MetadataField(128000)
	resolver.snapshot.Entries[1].Metadata.ContextWindowTokens = p292MetadataField(128000)
	params := QueryParams{modelCall: identity, modelResolver: resolver}
	if got := preparationContextWindow(params, identity.APIModel); got != 1048576 {
		t.Fatalf("unambiguous bound API capacity = %v", got)
	}
	resolver.snapshot.Entries[1].Selector = identity.APIModel // Exact profile IDs precede API-name aliases.
	resolver.snapshot.Entries[1].ProfileID = identity.APIModel
	if got := preparationContextWindow(params, "primary"); got != 1048576 {
		t.Fatalf("committed profile capacity = %v", got)
	}
	if got := preparationContextWindow(params, identity.APIModel); got != 128000 {
		t.Fatalf("selected colliding profile capacity = %v", got)
	}
	if *identity.binding.ContextWindowTokens != 1048576 {
		t.Fatal("capacity resolution mutated the binding")
	}
	resolver.snapshot.Entries[1].Selector = "secondary"
	resolver.snapshot.Entries[1].ProfileID = "secondary"
	resolver.snapshot.Revision = strings.Repeat("b", 64)
	if got := preparationContextWindow(params, identity.APIModel); got != 200000 {
		t.Fatalf("changed namespace capacity=%d want conservative fallback", got)
	}
	identity.binding.Version = 0
	if got := preparationContextWindow(params, "primary"); got != 200000 {
		t.Fatalf("invalid binding capacity=%d want conservative fallback", got)
	}
	resolver.snapshot.Entries[0].APIModel = "fixture-unknown-api"
	resolver.snapshot.Entries[0].Metadata.ContextWindowTokens.Source = "unknown"
	if got := preparationContextWindow(QueryParams{modelResolver: resolver}, "primary"); got != 200000 {
		t.Fatalf("unknown API capacity=%d want conservative fallback", got)
	}
	if got := preparationContextWindow(QueryParams{}, "unregistered-profile"); got != 200000 {
		t.Fatalf("unresolved selector capacity=%d want conservative fallback", got)
	}
	legacy := engine.modelCallIdentitySnapshot().binding.Clone()
	legacy.Kind = session.ModelBindingKindLegacy
	legacy.Value = legacy.APIModel
	legacy.Version = session.PersistedModelBindingVersion
	legacyCall := modelCallIdentityFromBinding("main", legacy)
	if got := preparationContextWindow(QueryParams{modelCall: legacyCall}, legacy.APIModel); got != 1048576 {
		t.Fatalf("bound legacy capacity = %v", got)
	}
}

func TestUnknownProfileCapacityDoesNotUseProfileNameAsAPIModel(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	resolver := newP292InventoryResolver(1048576)
	entry := &resolver.snapshot.Entries[0]
	entry.Selector, entry.ProfileID, entry.APIModel = "deepseek-flash", "deepseek-flash", "fixture-unknown-api"
	entry.Metadata.ContextWindowTokens.Source = "unknown"
	if got := preparationContextWindow(QueryParams{modelResolver: resolver}, entry.Selector); got != 200000 {
		t.Fatalf("unknown API inherited profile-name capacity %d, want conservative 200000", got)
	}
}

func TestQuerySnipUsesPreparationModel(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	for _, tc := range []struct {
		name, main, selected string
		pressured            bool
	}{
		{name: "larger-plan-window", main: "gpt-4o", selected: "deepseek-flash"},
		{name: "smaller-plan-window", main: "deepseek-flash", selected: "gpt-4o", pressured: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANTHROPIC_DEFAULT_OPUS_MODEL", tc.selected)
			reasoning := strings.Repeat("fixture reasoning ", 1000)
			history := []*schema.Message{
				{Role: schema.User, Content: "Inspect the fixture."},
				{Role: schema.Assistant, Content: strings.Repeat("x", 444000), ReasoningContent: reasoning},
				{Role: schema.Assistant, Content: "Result consumed."},
			}
			for len(history) < 40 {
				history = append(history, &schema.Message{Role: schema.User, Content: "Continue."})
			}
			model := &captureInputModel{}
			events, terminal := collectEvents(context.Background(), QueryParams{
				Messages: history, QuerySource: QuerySourceSDK, ChatModel: model,
				ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: tc.main, ModelSetting: "opusplan", PermissionMode: permission.ModePlan}},
			})
			if terminal.Reason != TerminalCompleted || len(model.inputs) != 1 {
				t.Fatalf("terminal=%s calls=%d", terminal.Reason, len(model.inputs))
			}
			var snipped bool
			for _, evt := range events {
				if evt.CompactBoundaryMessage != nil && evt.CompactBoundaryMessage.Extra["subtype"] == "snip_boundary" {
					snipped = true
				}
			}
			if snipped != tc.pressured {
				t.Errorf("snipped=%t want=%t", snipped, tc.pressured)
			}
			if history[1].ReasoningContent != reasoning {
				t.Fatal("caller history mutated")
			}
		})
	}
}

func TestContextCapacityAfterStrictLookupMiss(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	resolver := newP292InventoryResolver(1048576)
	resolver.snapshot.Entries[0].APIModel = "gpt-4o"
	engine := newP292BindingEngine(t, resolver)
	identity := engine.modelCallIdentitySnapshot()
	params := QueryParams{modelCall: identity, modelResolver: resolver}
	// The test resolver matches Selector only. A profile visible in the
	// snapshot must still take precedence over the bound API alias.
	resolver.snapshot.Entries[1].ProfileID = "GPT-4O"
	if got := preparationContextWindow(params, " gpt-4o "); got != 200000 {
		t.Fatalf("ambiguous alias capacity = %d", got)
	}
	resolver.snapshot.Entries[1].ProfileID = "secondary"
	if got := preparationContextWindow(params, " gpt-4o "); got != 1048576 {
		t.Fatalf("unambiguous alias capacity = %d", got)
	}
	resolver.snapshot.Revision = ""
	if got := preparationContextWindow(params, "gpt-4o"); got != 200000 {
		t.Fatalf("unavailable namespace capacity = %d", got)
	}
	identity.binding = nil
	if got := preparationContextWindow(params, "primary"); got != 200000 {
		t.Fatalf("missing committed binding capacity = %d", got)
	}
	params.modelResolver = nil
	if got := preparationContextWindow(params, "gpt-4o"); got != 128000 {
		t.Fatalf("legacy API lookup capacity = %d", got)
	}
}
