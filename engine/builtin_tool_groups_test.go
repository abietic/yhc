package engine

import (
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
)

func TestBuiltinToolGroupsReachSessionRestoreSubagentAndToolSearch(t *testing.T) {
	profile, err := plugins.NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithModules(map[string]bool{
		"yhc.tools.workspace": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	transcripts := t.TempDir()
	eng, err := OpenQueryEngine(QueryEngineConfig{
		SessionID: "current", CWD: root, TranscriptDir: transcripts,
		RuntimeProfile: profile, CommandEntrypoint: commands.EntrypointPlain, PermissionMode: permission.ModeAuto,
		ChatModel: &fixedResponseModel{response: "done"}, Model: "test-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	assertBuiltinGroupSessionTools(t, eng, "initial")

	record := writeEngineSelectedSession(t, transcripts, "restored", "restore the selected session")
	if _, err := eng.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "restored", CWD: root, TranscriptDir: transcripts, TranscriptPath: record.Path(),
	}); err != nil {
		t.Fatal(err)
	}
	assertBuiltinGroupSessionTools(t, eng, "restored")
}

func assertBuiltinGroupSessionTools(t *testing.T, eng *QueryEngine, stage string) {
	t.Helper()
	if eng.toolRegistry == nil {
		t.Fatalf("%s engine did not create a tool registry", stage)
	}
	for _, name := range []string{"Read", "Skill", "Grep", "ToolSearch"} {
		registered := eng.toolRegistry.Resolve(name).Registered
		if want := name == "ToolSearch"; registered != want {
			t.Fatalf("%s registry %s registered=%t, want %t", stage, name, registered, want)
		}
	}
	if eng.subagentExecutor == nil {
		t.Fatalf("%s session has no subagent executor", stage)
	}
	child := eng.subagentExecutor.buildScopedTools([]string{"Read", "Bash", "ToolSearch"}, "general-purpose")
	for _, info := range child {
		if info.Name == "Read" {
			t.Fatalf("%s child reintroduced disabled Read", stage)
		}
	}
	if len(child) != 2 || child[0].Name != "Bash" || child[1].Name != "ToolSearch" {
		t.Fatalf("%s child tools = %#v", stage, child)
	}
	search, ok := eng.toolRegistry.Get("ToolSearch")
	if !ok || search.Execute == nil {
		t.Fatalf("%s ToolSearch missing executable implementation", stage)
	}
	result, err := search.Execute(`{"query":"read"}`)
	if err != nil || strings.Contains(result, "Name: Read\n") {
		t.Fatalf("%s ToolSearch result = %q, err=%v", stage, result, err)
	}
}
