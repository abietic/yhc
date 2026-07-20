package commands

import (
	"context"
	"strings"
	"testing"
)

func TestSessionsCommandProducesTypedServiceIntents(t *testing.T) {
	registry := NewRegistry()
	RegisterDefaults(registry)
	ctx := &CommandContext{SessionID: "current-id"}
	tests := []struct {
		input     string
		action    CommandAction
		operation string
		sessionID string
		name      string
		filename  string
		search    string
		limit     string
	}{
		{input: "/sessions", action: ActionSessions, operation: "list", limit: "10"},
		{input: "/sessions list 25", action: ActionSessions, operation: "list", limit: "25"},
		{input: `/sessions search "plan mode" 5`, action: ActionSessions, operation: "list", search: "plan mode", limit: "5"},
		{input: "/sessions resume saved", action: ActionResume, sessionID: "saved"},
		{input: `/sessions rename saved "release plan"`, action: ActionRename, sessionID: "saved", name: "release plan"},
		{input: `/sessions export current "report final.md"`, action: ActionExport, filename: "report final.md"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			result, err := registry.Dispatch(context.Background(), EntrypointPlain, ctx, test.input)
			if err != nil {
				t.Fatal(err)
			}
			if result.Action != test.action {
				t.Fatalf("action = %q, want %q", result.Action, test.action)
			}
			assertOptionalResultString(t, result, "operation", test.operation)
			assertOptionalResultString(t, result, "session_id", test.sessionID)
			assertOptionalResultString(t, result, "name", test.name)
			assertOptionalResultString(t, result, "filename", test.filename)
			assertOptionalResultString(t, result, "search", test.search)
			assertOptionalResultString(t, result, "limit", test.limit)
		})
	}
}

func TestSessionsCompatibilityShortcutsAreHiddenAndEquivalent(t *testing.T) {
	registry := NewRegistry()
	RegisterDefaults(registry)
	for _, name := range []string{"history", "rename", "export"} {
		cmd := registry.Get(name)
		if cmd == nil || cmd.Availability != AvailabilityHidden ||
			cmd.ExecutionOwner != ExecutionOwnerEngine {
			t.Fatalf("/%s contract = %#v", name, cmd)
		}
		if registry.GetFor(EntrypointPlain, name) != nil {
			t.Fatalf("/%s remained discoverable", name)
		}
		if cmd.Compatibility.RemovalBoundary != "P16.7b sessions CLI projection" {
			t.Fatalf("/%s removal boundary = %q", name, cmd.Compatibility.RemovalBoundary)
		}
	}

	history, err := registry.Dispatch(context.Background(), EntrypointPlain, &CommandContext{}, "/history 7")
	if err != nil || history.Action != ActionSessions {
		t.Fatalf("history result = %#v, err=%v", history, err)
	}
	if limit, _ := history.OptionalString("limit"); limit != "7" {
		t.Fatalf("history limit = %q", limit)
	}
	rename, err := registry.Dispatch(context.Background(), EntrypointPlain, &CommandContext{}, `/rename "release plan"`)
	if err != nil || rename.Action != ActionRename {
		t.Fatalf("rename result = %#v, err=%v", rename, err)
	}
	exported, err := registry.Dispatch(context.Background(), EntrypointPlain, &CommandContext{}, `/export "report final.md"`)
	if err != nil || exported.Action != ActionExport {
		t.Fatalf("export result = %#v, err=%v", exported, err)
	}
}

func TestSessionsRejectsMalformedAndACPSlashOperationsBeforeAction(t *testing.T) {
	registry := NewRegistry()
	RegisterDefaults(registry)
	for _, input := range []string{
		"/sessions list nope",
		"/sessions search",
		"/sessions resume",
		"/sessions rename saved",
		"/sessions export",
		"/sessions delete saved",
	} {
		result, err := registry.Dispatch(context.Background(), EntrypointPlain, &CommandContext{}, input)
		if err == nil || result != nil {
			t.Fatalf("%q result = %#v, err=%v", input, result, err)
		}
	}
	result, err := registry.Dispatch(
		context.Background(),
		EntrypointACP,
		&CommandContext{},
		"/sessions resume saved",
	)
	if err == nil || result != nil || !strings.Contains(err.Error(), "unavailable on acp") {
		t.Fatalf("ACP sessions result = %#v, err=%v", result, err)
	}
}

func assertOptionalResultString(
	t *testing.T,
	result *CommandResult,
	key string,
	want string,
) {
	t.Helper()
	got, err := result.OptionalString(key)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("%s = %q, want %q", key, got, want)
	}
}
