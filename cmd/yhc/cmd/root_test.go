package cmd

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/spf13/pflag"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

func TestPlainPermissionPromptUsesTruthfulGrantScopes(t *testing.T) {
	tests := []struct {
		input string
		want  engine.PermissionInteractionDecision
	}{
		{input: "y\n", want: engine.PermissionAllowOnce},
		{input: "s\n", want: engine.PermissionAllowSession},
		{input: "a\n", want: engine.PermissionAllowAlways},
		{input: "n\n", want: engine.PermissionDeny},
	}
	for _, test := range tests {
		var output bytes.Buffer
		prompt := makePlainPermissionPrompt(bufio.NewReader(strings.NewReader(test.input)), &output)
		result := prompt(context.Background(), engine.PermissionPromptRequest{
			ToolName: "Bash",
			Input:    map[string]any{"command": "make test"},
		})
		if result.Decision != test.want {
			t.Fatalf("input %q decision = %q, want %q", test.input, result.Decision, test.want)
		}
		for _, label := range []string{"once", "session", "always", "deny"} {
			if !strings.Contains(output.String(), label) {
				t.Fatalf("prompt %q missing scope label %q", output.String(), label)
			}
		}
	}
}

func TestPlainPlanApprovalReturnsExactStructuredTarget(t *testing.T) {
	tests := []struct {
		input     string
		approved  bool
		confirmed bool
		target    permission.Mode
	}{
		{input: "m\n", approved: true, confirmed: true, target: permission.ModeDefault},
		{input: "e\n", approved: true, confirmed: true, target: permission.ModeAcceptEdits},
		{input: "b\n", approved: true, confirmed: true, target: permission.ModeBypassPermissions},
		{input: "n\n", target: permission.ModePlan},
		{input: "a\n", target: permission.ModePlan},
	}
	for _, test := range tests {
		t.Run(strings.TrimSpace(test.input), func(t *testing.T) {
			var output bytes.Buffer
			prompt := makePlainPermissionPrompt(
				bufio.NewReader(strings.NewReader(test.input)),
				&output,
			)
			result := prompt(context.Background(), engine.PermissionPromptRequest{
				ToolName: "ExitPlanMode",
				PlanApproval: &engine.PlanApprovalRequest{
					RequestID:        "plan-1",
					PlanRevision:     7,
					PlanFileIdentity: "/tmp/plan.md",
				},
			})
			if result.PlanApproval == nil ||
				result.PlanApproval.RequestID != "plan-1" ||
				result.PlanApproval.PlanRevision != 7 ||
				result.PlanApproval.Approved != test.approved ||
				result.PlanApproval.Confirmed != test.confirmed ||
				result.PlanApproval.TargetMode != test.target {
				t.Fatalf("input %q result = %#v", test.input, result)
			}
			if test.approved && result.Decision != engine.PermissionAllowOnce {
				t.Fatalf("input %q decision = %q", test.input, result.Decision)
			}
			if !test.approved && result.Decision != engine.PermissionDeny {
				t.Fatalf("input %q decision = %q", test.input, result.Decision)
			}
			for _, label := range []string{"manual edits", "auto-accept edits", "bypass permissions", "keep planning"} {
				if !strings.Contains(output.String(), label) {
					t.Fatalf("prompt %q missing %q", output.String(), label)
				}
			}
			if strings.Contains(output.String(), "always") || strings.Contains(output.String(), "session") {
				t.Fatalf("plan prompt exposed generic grant scopes: %q", output.String())
			}
		})
	}
}

func TestPlainPermissionPromptCancelsQueuedFollowerWithoutSecondPrompt(t *testing.T) {
	reader, input := io.Pipe()
	t.Cleanup(func() {
		_ = reader.Close()
		_ = input.Close()
	})
	writer := newSignalingWriter()
	prompt := makePlainPermissionPrompt(bufio.NewReader(reader), writer)
	sourceResult := make(chan engine.PermissionInteractionResult, 1)
	go func() {
		sourceResult <- prompt(context.Background(), engine.PermissionPromptRequest{
			ToolName: "Bash", Input: map[string]any{"command": "npm test"},
		})
	}()
	<-writer.firstWrite

	followerCtx, cancelFollower := context.WithCancel(context.Background())
	followerResult := make(chan engine.PermissionInteractionResult, 1)
	go func() {
		followerResult <- prompt(followerCtx, engine.PermissionPromptRequest{
			ToolName: "Bash", Input: map[string]any{"command": "npm run lint"},
		})
	}()
	cancelFollower()
	select {
	case result := <-followerResult:
		if result.Decision != engine.PermissionCancelled {
			t.Fatalf("follower result = %#v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued follower did not observe cancellation")
	}

	if _, err := io.WriteString(input, "a\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-sourceResult:
		if result.Decision != engine.PermissionAllowAlways {
			t.Fatalf("source result = %#v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("source prompt did not resolve")
	}
	if got := strings.Count(writer.String(), "Allow Bash"); got != 1 {
		t.Fatalf("prompt count = %d, output %q", got, writer.String())
	}
}

type signalingWriter struct {
	mu         sync.Mutex
	buffer     bytes.Buffer
	firstWrite chan struct{}
	once       sync.Once
}

func newSignalingWriter() *signalingWriter {
	return &signalingWriter{firstWrite: make(chan struct{})}
}

func (w *signalingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	written, err := w.buffer.Write(p)
	w.mu.Unlock()
	w.once.Do(func() { close(w.firstWrite) })
	return written, err
}

func (w *signalingWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buffer.String()
}

func TestEnvFlagEnabled(t *testing.T) {
	const name = "EINO_AGENT_TEST_BOOLEAN"
	t.Cleanup(func() { _ = os.Unsetenv(name) })
	for _, value := range []string{"1", "true", "YES", "on"} {
		if err := os.Setenv(name, value); err != nil {
			t.Fatal(err)
		}
		if !envFlagEnabled(name) {
			t.Fatalf("envFlagEnabled(%q) = false", value)
		}
	}
	if err := os.Setenv(name, "false"); err != nil {
		t.Fatal(err)
	}
	if envFlagEnabled(name) {
		t.Fatal("envFlagEnabled(false) = true")
	}
}

func TestToolsFlagPreservesExplicitEmptySelection(t *testing.T) {
	flags := pflag.NewFlagSet("tools", pflag.ContinueOnError)
	var values []string
	flags.StringSliceVar(&values, "tools", nil, "")
	if err := flags.Parse([]string{"--tools="}); err != nil {
		t.Fatal(err)
	}
	if !flags.Changed("tools") {
		t.Fatal("expected explicit empty --tools flag to be marked changed")
	}
	selection := tools.ParseToolSelection(values)
	if selection.Preset != "" || len(selection.Names) != 0 {
		t.Fatalf("explicit empty --tools parsed as %#v", selection)
	}
}

func TestPlainREPLHandleAction(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name       string
		action     commands.CommandAction
		data       map[string]any
		wantReturn string
	}{
		{"quit returns quit", commands.ActionQuit, nil, "quit"},
		{"prompt returns prompt", commands.ActionPrompt, nil, "prompt"},
		{"change_model returns empty", commands.ActionChangeModel, map[string]any{"model": "test"}, ""},
		{"change_mode returns empty", commands.ActionChangeMode, map[string]any{"mode": "plan"}, ""},
		{"set_effort returns empty", commands.ActionSetEffort, map[string]any{"level": "high"}, ""},
		{"export returns empty", commands.ActionExport, nil, ""},
		{"toggle_vim returns empty", commands.ActionToggleVim, nil, ""},
		{"branch returns empty", commands.ActionBranch, nil, ""},
		{"logout returns empty", commands.ActionLogout, nil, ""},
		{"add_dir returns empty", commands.ActionAddDir, map[string]any{"path": "/tmp"}, ""},
		{"set_fast_mode returns empty", commands.ActionSetFastMode, map[string]any{"enabled": true}, ""},
	}

	cfg := engine.QueryEngineConfig{
		PermissionMode: permission.ModeDefault,
	}
	eng := engine.NewQueryEngine(cfg)
	defer eng.Close()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := &commands.CommandResult{
				Action: tt.action,
				Output: "test output",
				Data:   tt.data,
			}
			got := plainREPLHandleAction(ctx, eng, result)
			if got != tt.wantReturn {
				t.Errorf("plainREPLHandleAction(%s) = %q, want %q", tt.action, got, tt.wantReturn)
			}
		})
	}
}

func TestPlainCommandRunsThroughEngine(t *testing.T) {
	registry := commands.NewRegistry()
	commands.RegisterDefaults(registry)

	tests := []struct {
		input string
		want  bool
	}{
		{input: "/clear", want: true},
		{input: "/reset", want: true},
		{input: "/new", want: false},
		{input: "/compact preserve decisions", want: true},
		{input: "/help", want: false},
		{input: "/unknown", want: false},
	}
	for _, test := range tests {
		if got := plainCommandRunsThroughEngine(registry, test.input); got != test.want {
			t.Fatalf("plainCommandRunsThroughEngine(%q) = %v, want %v", test.input, got, test.want)
		}
	}
}

func TestRunPlainEngineCommandClearsCanonicalState(t *testing.T) {
	dir := t.TempDir()
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		SessionID:     "plain-clear",
		CWD:           dir,
		TranscriptDir: filepath.Join(dir, "transcripts"),
	})
	t.Cleanup(eng.Close)
	eng.SetResumedMessages([]*schema.Message{
		{Role: schema.User, Content: "hello"},
		{Role: schema.Assistant, Content: "hi"},
	})

	output, err := runPlainEngineCommand(context.Background(), eng, "/clear")
	if err != nil {
		t.Fatalf("run clear: %v", err)
	}
	if output != "Cleared 2 message(s) (~19 tokens)." {
		t.Fatalf("clear output = %q", output)
	}
	if got := len(eng.GetMessages()); got != 0 {
		t.Fatalf("message count after clear = %d", got)
	}
}

func TestRunPlainEngineCommandCompactsCanonicalState(t *testing.T) {
	const summary = "keep the accepted architecture decisions"
	chatModel := &headlessRecoveryModel{responses: []*schema.Message{
		{Role: schema.Assistant, Content: summary},
	}}
	dir := t.TempDir()
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		SessionID:     "plain-compact",
		CWD:           dir,
		TranscriptDir: filepath.Join(dir, "transcripts"),
		ChatModel:     chatModel,
		Model:         "test-model",
	})
	t.Cleanup(eng.Close)
	eng.SetResumedMessages([]*schema.Message{
		{Role: schema.User, Content: "choose a graph design"},
		{Role: schema.Assistant, Content: "use the project-owned graph"},
		{Role: schema.User, Content: "preserve the decision"},
		{Role: schema.Assistant, Content: "accepted"},
	})

	output, err := runPlainEngineCommand(
		context.Background(),
		eng,
		"/compact preserve architecture decisions",
	)
	if err != nil {
		t.Fatalf("run compact: %v", err)
	}
	if chatModel.calls() != 1 {
		t.Fatalf("compact model calls = %d, want 1", chatModel.calls())
	}
	if !strings.Contains(output, "Conversation compacted") ||
		!strings.Contains(output, summary) {
		t.Fatalf("compact output = %q", output)
	}
	messages := eng.GetMessages()
	if len(messages) < 2 ||
		messages[0].Extra["subtype"] != "compact_boundary" ||
		messages[1].Extra["subtype"] != "compact_summary" {
		t.Fatalf("canonical compacted messages = %#v", messages)
	}
}

func TestPlainForkSessionIDUsesCanonicalResultKey(t *testing.T) {
	const forkSessionID = "22222222-2222-4222-8222-222222222222"
	dir := t.TempDir()
	transcriptDir := filepath.Join(dir, "transcripts")
	recorder := transcript.NewRecorder(forkSessionID, transcriptDir)
	if err := recorder.ReplaceWithReplacements([]*schema.Message{
		{Role: schema.User, Content: "forked question"},
		{Role: schema.Assistant, Content: "forked answer"},
	}, nil); err != nil {
		t.Fatalf("write fork transcript: %v", err)
	}
	if err := recorder.Flush(); err != nil {
		t.Fatalf("flush fork transcript: %v", err)
	}

	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		SessionID:     "11111111-1111-4111-8111-111111111111",
		CWD:           dir,
		TranscriptDir: transcriptDir,
	})
	t.Cleanup(eng.Close)
	result := &commands.CommandResult{
		Action: commands.ActionFork,
		Data: map[string]any{
			"new_session_id": forkSessionID,
			"session_id":     "legacy-wrong-key",
		},
	}
	plainREPLHandleAction(context.Background(), eng, result)
	if got := eng.SessionID(); got != forkSessionID {
		t.Fatalf("active fork session ID = %q, want %q", got, forkSessionID)
	}
	if got := len(eng.GetMessages()); got != 2 {
		t.Fatalf("forked message count = %d, want 2", got)
	}
}

func TestPlainREPLHandleAction_PlanModeWithDescription(t *testing.T) {
	ctx := context.Background()
	cfg := engine.QueryEngineConfig{
		PermissionMode: permission.ModeDefault,
	}
	eng := engine.NewQueryEngine(cfg)
	defer eng.Close()

	result := &commands.CommandResult{
		Action: commands.ActionPlanMode,
		Data:   map[string]any{"enable": true, "description": "build a plan"},
	}
	got := plainREPLHandleAction(ctx, eng, result)
	if got != "prompt" {
		t.Errorf("plan mode with description should return prompt, got %q", got)
	}
	if result.Output != "build a plan" {
		t.Errorf("plan mode should set output to description, got %q", result.Output)
	}
}
