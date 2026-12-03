package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const mcpImageResultHelperEnv = "YHC_MCP_IMAGE_RESULT_HELPER"

func writeFixtureMCPConfig(t *testing.T, root string) {
	t.Helper()
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"fixture": map[string]any{
		"command": os.Args[0], "args": []string{"-test.run=^TestMCPImageResultHelperProcess$", "--"},
		"cwd": root, "env": map[string]string{mcpImageResultHelperEnv: "1"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mcp.json"), config, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreReconnectsSameToolNameWithNewOwner(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeFixtureMCPConfig(t, root)
	registry := tools.NewBuiltinRegistry()
	model := &mcpImageResultScriptModel{tool: "capture", wantToolText: "[MCP image at result block 1]\nfixture-text"}
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: root, TranscriptDir: t.TempDir(), ToolRegistry: registry,
		ChatModel: model, Model: "gpt-4o", PermissionMode: permission.ModeBypassPermissions,
	})
	defer eng.Close()
	const name = "mcp__fixture__capture"
	old, previous := eng.GetMCPManager(), registry.Resolve(name)
	if !previous.Enabled || previous.Implementation.RegistrationOwner == "" {
		t.Fatal("first connection did not publish its tool")
	}
	reloadedConfig, err := eng.config.RuntimeProfile.LoadMCPConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	eng.reloadResumedExecutionContext(t.Context(), root, nil, &restoredSessionMCP{config: reloadedConfig})
	current := registry.Resolve(name)
	if eng.GetMCPManager() == old || !current.Enabled || current.Implementation.RegistrationOwner == previous.Implementation.RegistrationOwner {
		t.Fatal("restore failed to publish a new generation")
	}
	if err := old.DisconnectAll(); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.subagentExecutor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
		Task: "inspect the restored tool", SubagentType: "general-purpose", AllowedTools: []string{name},
	}); err != nil {
		t.Fatal(err)
	}
	model.assertSecondRound(t)
	if after := registry.Resolve(name); !after.Enabled || after.Implementation.RegistrationOwner != current.Implementation.RegistrationOwner ||
		!registry.Resolve("Read").Enabled {
		t.Fatal("retiring the old connection removed another owner's tools")
	}
}

func TestResumeRejectsInvalidMCPConfigBeforeRetiringCurrentGeneration(t *testing.T) {
	home, root, target := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(target, ".mcp.json"), []byte("{invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFixtureMCPConfig(t, root)
	registry := tools.NewBuiltinRegistry()
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: root, TranscriptDir: t.TempDir(), ToolRegistry: registry,
		ChatModel: &fixedResponseModel{response: "done"},
	})
	t.Cleanup(eng.Close)
	old := eng.GetMCPManager()
	const tool = "mcp__fixture__capture"
	owner := registry.Resolve(tool).Implementation.RegistrationOwner
	transcripts := filepath.Join(target, "transcripts")
	record := writeEngineSelectedSession(t, transcripts, "selected", "stored prompt")
	if _, err := eng.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "selected", CWD: target, TranscriptDir: transcripts, TranscriptPath: record.Path(),
	}); err == nil {
		t.Fatal("resume accepted an invalid target MCP configuration")
	}
	if eng.GetMCPManager() != old || eng.GetCWD() != root {
		t.Fatal("resume changed project identity or retired its MCP generation after preflight failed")
	}
	impl, ok := registry.Get(tool)
	if !ok || owner == "" || impl.RegistrationOwner != owner {
		t.Fatal("restore discarded the active tool")
	}
	if output, err := impl.ExecuteCtx(t.Context(), "{}"); err != nil || !strings.Contains(output, "fixture-text") {
		t.Fatalf("original server no longer callable: %q, %v", output, err)
	}
}

func TestStagedMCPPreparationAndCommitRetryShareOneGeneration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	dir := filepath.Join(root, "transcripts")
	record := writeEngineSelectedSession(t, dir, "selected", "target history")
	reject := errors.New("retry live activation")
	first := true
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "retry-live", Session: func(*plugins.ModuleScope) error {
		if first {
			first = false
			return reject
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewBuiltinRegistry()
	e, err := OpenRestoreStagingQueryEngine(QueryEngineConfig{SessionID: "host", CWD: root, TranscriptDir: dir, ToolRegistry: reg, RuntimeProfile: profile, ChatModel: &fixedResponseModel{response: "done"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	if _, err := e.ResumeSessionInfo(t.Context(), session.SessionInfo{SessionID: "selected", CWD: root, TranscriptDir: dir, TranscriptPath: record.Path()}); err != nil {
		t.Fatal(err)
	}
	servers := []tools.SessionMCPServer{{Name: "fixture", Config: mcp.ServerConfig{Name: "fixture", Command: os.Args[0], Args: []string{"-test.run=^TestMCPImageResultHelperProcess$", "--"}, Env: map[string]string{mcpImageResultHelperEnv: "1"}, CWD: root}}}
	const name = "mcp__fixture__capture"
	publishing, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	reg.OnRegister(func(tool string, _ tools.ToolImpl) {
		if tool == name {
			close(publishing)
			<-release
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- e.PrepareRestoreSessionMCP(ctx, servers) }()
	select {
	case <-publishing:
	case err := <-done:
		t.Fatalf("setup ended before publication: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := e.PrepareRestoreSessionMCP(ctx, servers); !errors.Is(err, ErrRestoreStagingTransition) {
		t.Errorf("concurrent duplicate setup = %v", err)
	}
	unblock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	prepared := e.GetMCPManager()
	owner := reg.Resolve(name).Implementation.RegistrationOwner
	if owner == "" {
		t.Fatal("prepared tool has no owner")
	}
	if err := e.CommitRestoreStaging(); !errors.Is(err, reject) {
		t.Fatalf("first commit = %v", err)
	}
	if err := e.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if e.GetMCPManager() != prepared || e.subagentExecutor.MCPManager != prepared || reg.Resolve(name).Implementation.RegistrationOwner != owner {
		t.Fatal("commit reconnected or failed to share the prepared generation")
	}
	e.Close()
	if reg.Resolve(name).Enabled || !reg.Resolve("Read").Enabled {
		t.Fatal("close did not remove exactly the prepared tools")
	}
}

func TestQueryEngineDeliversMCPToolImagesToNextModelRound(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, tc := range []struct {
		name          string
		tool          string
		wantToolText  string
		wantPersisted string
	}{
		{name: "mixed_image_and_text", tool: "capture", wantToolText: "[MCP image at result block 1]\nfixture-text", wantPersisted: "fixture-text"},
		{name: "image_only", tool: "image_only", wantToolText: "[MCP image at result block 1]", wantPersisted: "Pixels omitted from saved history"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"fixture": map[string]any{
				"command": os.Args[0], "args": []string{"-test.run=^TestMCPImageResultHelperProcess$", "--"},
				"cwd": root, "env": map[string]string{mcpImageResultHelperEnv: "1"},
			}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, ".mcp.json"), config, 0o600); err != nil {
				t.Fatal(err)
			}
			model := &mcpImageResultScriptModel{tool: tc.tool, wantToolText: tc.wantToolText}
			registry := tools.NewRegistry()
			engine := NewQueryEngine(QueryEngineConfig{
				SessionID:      "mcp-image-" + tc.tool,
				ThreadID:       "mcp-image-" + tc.tool,
				CWD:            root,
				TranscriptDir:  filepath.Join(root, "transcripts"),
				ChatModel:      model,
				Model:          "gpt-4o",
				ToolRegistry:   registry,
				PermissionMode: permission.ModeBypassPermissions,
				MaxTurns:       3,
			})
			defer engine.Close()

			events, admission := engine.SubmitMessage(context.Background(), "call the fixture")
			if admission.Err != nil {
				t.Fatalf("submit message: %v", admission.Err)
			}
			for range events {
			}

			model.assertSecondRound(t)
			assertMCPImageResultTranscript(t, engine.GetTranscriptDir(), tc.wantPersisted)
		})
	}
}

// TestMCPImageResultHelperProcess is a short-lived stdio MCP fixture.  It is
// deliberately a test-binary child, so this regression test has no provider,
// browser, user-profile, or persistent-service dependency.
func TestMCPImageResultHelperProcess(*testing.T) {
	if os.Getenv(mcpImageResultHelperEnv) != "1" {
		return
	}
	imageData := mcpImageResultPNG()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "image-fixture", Version: "1"}, nil)
	for _, name := range []string{"capture", "image_only"} {
		toolName := name
		server.AddTool(&sdkmcp.Tool{
			Name: toolName, Description: "Returns a PNG screenshot fixture.", InputSchema: map[string]any{"type": "object"},
		}, func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			content := []sdkmcp.Content{&sdkmcp.ImageContent{Data: imageData, MIMEType: "image/png"}}
			if toolName == "capture" {
				content = append(content, &sdkmcp.TextContent{Text: "fixture-text"})
			}
			return &sdkmcp.CallToolResult{Content: content}, nil
		})
	}
	if err := server.Run(context.Background(), &sdkmcp.StdioTransport{}); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func mcpImageResultPNG() []byte {
	data := image.NewRGBA(image.Rect(0, 0, 1, 1))
	data.SetRGBA(0, 0, color.RGBA{R: 0x3f, G: 0x7f, B: 0xbf, A: 0xff})
	var output bytes.Buffer
	if err := png.Encode(&output, data); err != nil {
		panic(err)
	}
	return output.Bytes()
}

type mcpImageResultScriptModel struct {
	mu           sync.Mutex
	tool         string
	wantToolText string
	calls        int
	offered      bool
	second       []*schema.Message
}

func (m *mcpImageResultScriptModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, tool := range tools {
		if tool.Name == "mcp__fixture__"+m.tool {
			m.offered = true
		}
	}
	return m, nil
}

func (*mcpImageResultScriptModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return nil, fmt.Errorf("MCP image regression requires streaming")
}

func (m *mcpImageResultScriptModel) Stream(_ context.Context, input []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	switch m.calls {
	case 1:
		return schema.StreamReaderFromArray([]*schema.Message{{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID: "fixture-call", Type: "function",
				Function: schema.FunctionCall{Name: "mcp__fixture__" + m.tool, Arguments: `{}`},
			}},
		}}), nil
	case 2:
		m.second = append([]*schema.Message(nil), input...)
		return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "finished"}}), nil
	default:
		return nil, fmt.Errorf("unexpected provider call %d", m.calls)
	}
}

func (m *mcpImageResultScriptModel) assertSecondRound(t *testing.T) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.offered || m.calls != 2 {
		t.Fatalf("model calls=%d MCP tool offered=%t", m.calls, m.offered)
	}
	var toolResult *schema.Message
	var imageAttachment *schema.Message
	for _, message := range m.second {
		if message.Role == schema.Tool && message.ToolCallID == "fixture-call" {
			toolResult = message
		}
		if message.Role == schema.User && len(message.UserInputMultiContent) > 0 {
			imageAttachment = message
		}
	}
	if toolResult == nil || toolResult.Content != m.wantToolText {
		t.Fatalf("MCP text must remain only in its tool result, got %#v", toolResult)
	}
	if imageAttachment == nil {
		t.Fatal("second model round did not receive MCP image as a supplemental user message")
	}
	if imageAttachment.Extra["is_meta"] != true || imageAttachment.Extra["attachment_kind"] != "mcp_tool_image" {
		t.Fatalf("MCP image supplemental metadata = %#v", imageAttachment.Extra)
	}
	if !strings.Contains(imageAttachment.Content, "mcp__fixture__"+m.tool) || !strings.Contains(imageAttachment.Content, "fixture-call") {
		t.Fatalf("MCP image source is not perceptible to the model: %q", imageAttachment.Content)
	}
	parts := imageAttachment.UserInputMultiContent
	if len(parts) != 3 || parts[0].Text != imageAttachment.Content ||
		parts[1].Text != "MCP image at result block 1" || parts[2].Type != schema.ChatMessagePartTypeImageURL ||
		strings.Contains(parts[0].Text, "fixture-text") {
		t.Fatal("MCP image requires local source and position labels followed by its image")
	}
	imagePart := parts[2].Image
	if imagePart == nil || imagePart.Base64Data == nil || imagePart.MIMEType != "image/png" {
		t.Fatal("missing PNG payload")
	}
	decoded, err := base64.StdEncoding.DecodeString(*imagePart.Base64Data)
	if err != nil || !bytes.Equal(decoded, mcpImageResultPNG()) {
		t.Fatalf("MCP image bytes were not preserved: decode=%v bytes=%d", err, len(decoded))
	}
}

func assertMCPImageResultTranscript(t *testing.T, transcriptDir, wantText string) {
	t.Helper()
	var persisted strings.Builder
	err := filepath.Walk(transcriptDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		persisted.Write(data)
		return nil
	})
	if err != nil {
		t.Fatalf("read transcript: %v", err)
	}
	encodedImage := base64.StdEncoding.EncodeToString(mcpImageResultPNG())
	if strings.Contains(persisted.String(), encodedImage) {
		t.Fatal("MCP image bytes must stay in the current model context, not the transcript")
	}
	if wantText != "" && !strings.Contains(persisted.String(), wantText) {
		t.Fatalf("tool text %q was not persisted", wantText)
	}
}
