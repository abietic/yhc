package acp

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cloudwego/eino/schema"
	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/skills"
)

func TestRuntimeProfileACPNewAndResumedHosts(t *testing.T) {
	cwd := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	var skillsLoaded, hooksLoaded int
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "example", Configure: func(f *plugins.RuntimeFactories) error {
		f.LoadSkills = func(dir string) (*skills.SkillRegistry, error) {
			skillsLoaded++
			r := skills.NewSkillRegistry()
			r.Register(&skills.Skill{Name: "example", Content: dir})
			return r, nil
		}
		f.LoadShellHooks = func(string) (*hooks.ShellHookConfig, error) { hooksLoaded++; return nil, nil }
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewAgent(Config{CWD: cwd, RuntimeProfile: profile})
	if err != nil {
		t.Fatal(err)
	}
	a.mockModel = &mockChatModel{}
	for _, construct := range []func() (*engine.QueryEngine, error){
		func() (*engine.QueryEngine, error) { return a.createEngine("new", cwd) },
		func() (*engine.QueryEngine, error) { return a.createEngineForSession("resumed", cwd) },
	} {
		eng, err := construct()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(eng.Close)
		example, ok := eng.GetSkillRegistry().Get("example")
		if !ok || example.Content != cwd {
			t.Fatal("missing profile skill")
		}
	}
	if skillsLoaded != 2 || hooksLoaded != 2 {
		t.Fatalf("skill and hook loads = %d and %d", skillsLoaded, hooksLoaded)
	}
}

func TestACPInstalledStorageSurvivesProjectionLoss(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("SQLite example requires Python 3")
	}
	t.Setenv("HOME", t.TempDir())
	cwd := t.TempDir()
	pkg, err := filepath.Abs(filepath.Join("..", "..", "examples", "plugins", "sqlite-session"))
	if err != nil {
		t.Fatal(err)
	}
	selection := plugins.Selection{Packages: map[string]plugins.SelectedPackage{"sqlite-session": {Path: pkg, Enabled: true}}, Core: plugins.CoreSelection{Persistence: "package.sqlite-session.persistence"}}
	var base *plugins.RuntimeProfile
	profile, err := base.ConfigureInstalled("", selection)
	if err != nil {
		t.Fatal(err)
	}
	model := &mockChatModel{responses: []*schema.Message{schema.AssistantMessage("durable ACP reply", nil)}}
	conn, _, agent := setupTestACPWithAgent(t, model)
	agent.config.RuntimeProfile = profile
	ctx := t.Context()
	if _, err := conn.Initialize(ctx, acpsdk.InitializeRequest{ProtocolVersion: acpsdk.ProtocolVersionNumber}); err != nil {
		t.Fatal(err)
	}
	first, err := conn.NewSession(ctx, acpsdk.NewSessionRequest{Cwd: cwd, McpServers: []acpsdk.McpServer{}})
	if err != nil {
		t.Fatal(err)
	}
	id := first.SessionId
	if _, err := conn.Prompt(ctx, acpsdk.PromptRequest{SessionId: id, Prompt: []acpsdk.ContentBlock{acpsdk.TextBlock("save")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.CloseSession(ctx, acpsdk.CloseSessionRequest{SessionId: id}); err != nil {
		t.Fatal(err)
	}
	dataDir, err := profile.SessionDataDirectory(acpSessionTranscriptDir(cwd))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dataDir, string(id)+".jsonl")); err != nil {
		t.Fatal(err)
	}
	list, err := conn.ListSessions(ctx, acpsdk.ListSessionsRequest{Cwd: &cwd})
	if err != nil || len(list.Sessions) != 1 || list.Sessions[0].SessionId != id {
		t.Fatalf("list after restart: %v", err)
	}
	if _, err := conn.LoadSession(ctx, acpsdk.LoadSessionRequest{Cwd: cwd, SessionId: id, McpServers: []acpsdk.McpServer{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.CloseSession(ctx, acpsdk.CloseSessionRequest{SessionId: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.DeleteSession(ctx, acpsdk.DeleteSessionRequest{SessionId: id}); err != nil {
		t.Fatal(err)
	}
	list, err = conn.ListSessions(ctx, acpsdk.ListSessionsRequest{Cwd: &cwd})
	if err != nil || len(list.Sessions) != 0 {
		t.Fatalf("list after deletion: %v", err)
	}
}
