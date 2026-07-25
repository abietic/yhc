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
		outcome   engine.PlanApprovalOutcome
		feedback  string
	}{
		{input: "m\n", approved: true, target: permission.ModeDontAsk, outcome: engine.PlanApprovalApprove},
		{input: "e\n", approved: true, confirmed: true, target: permission.ModeAcceptEdits, outcome: engine.PlanApprovalApprove},
		{input: "b\n", approved: true, confirmed: true, target: permission.ModeBypassPermissions, outcome: engine.PlanApprovalApprove},
		{input: "r add rollback\n", target: permission.ModePlan, outcome: engine.PlanApprovalRevise, feedback: "add rollback"},
		{input: "n\n", target: permission.ModePlan, outcome: engine.PlanApprovalCancel},
	}
	for _, test := range tests {
		t.Run(strings.TrimSpace(test.input), func(t *testing.T) {
			planPath := filepath.Join(t.TempDir(), "plan.md")
			if err := os.WriteFile(
				planPath,
				[]byte("# Reviewed Plan"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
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
					PlanFileIdentity: planPath,
					ReturnMode:       permission.ModeDontAsk,
				},
			})
			if result.PlanApproval == nil ||
				result.PlanApproval.RequestID != "plan-1" ||
				result.PlanApproval.PlanRevision != 7 ||
				result.PlanApproval.Approved != test.approved ||
				result.PlanApproval.Confirmed != test.confirmed ||
				result.PlanApproval.TargetMode != test.target ||
				result.PlanApproval.Outcome != test.outcome ||
				result.PlanApproval.Feedback != test.feedback {
				t.Fatalf("input %q result = %#v", test.input, result)
			}
			wantDigest := ""
			if test.approved {
				wantDigest = engine.PlanBytesDigest([]byte("# Reviewed Plan"))
			}
			if result.PlanApproval.ReviewedPlanDigest != wantDigest {
				t.Fatalf(
					"input %q reviewed digest = %q, want %q",
					test.input,
					result.PlanApproval.ReviewedPlanDigest,
					wantDigest,
				)
			}
			if test.approved && result.Decision != engine.PermissionAllowOnce {
				t.Fatalf("input %q decision = %q", test.input, result.Decision)
			}
			if !test.approved && result.Decision != engine.PermissionDeny {
				t.Fatalf("input %q decision = %q", test.input, result.Decision)
			}
			for _, label := range []string{"previous permissions", "auto-accept edits", "bypass permissions", "revise", "cancel"} {
				if !strings.Contains(output.String(), label) {
					t.Fatalf("prompt %q missing %q", output.String(), label)
				}
			}
			if !strings.Contains(output.String(), "# Reviewed Plan") {
				t.Fatalf("prompt did not render Plan bytes: %q", output.String())
			}
			if !strings.Contains(output.String(), "previous permissions (dontAsk)") {
				t.Fatalf("prompt did not expose exact return mode: %q", output.String())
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
	tests := []struct {
		name       string
		action     commands.CommandAction
		data       map[string]any
		wantReturn string
	}{
		{"quit returns quit", commands.ActionQuit, nil, "quit"},
		{"prompt returns prompt", commands.ActionPrompt, nil, "prompt"},
		{"export returns empty", commands.ActionExport, nil, ""},
		{"toggle_vim returns empty", commands.ActionToggleVim, nil, ""},
		{"branch returns empty", commands.ActionBranch, nil, ""},
		{"logout returns empty", commands.ActionLogout, nil, ""},
		{"set_fast_mode returns empty", commands.ActionSetFastMode, map[string]any{"enabled": true}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := &commands.CommandResult{
				Action: tt.action,
				Output: "test output",
				Data:   tt.data,
			}
			got := plainREPLHandleAction(result)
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
		{input: "/new", want: true},
		{input: "/compact preserve decisions", want: true},
		{input: "/model test-model", want: true},
		{input: "/plan", want: true},
		{input: "/effort high", want: true},
		{input: "/add-dir /tmp", want: true},
		{input: "/fork branch-name", want: true},
		{input: "/sessions rename current session-name", want: true},
		{input: "/sessions list", want: true},
		{input: "/help", want: false},
		{input: "/history", want: false},
		{input: "/rename session-name", want: false},
		{input: "/export", want: false},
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

	outcome, err := runPlainEngineCommand(context.Background(), eng, "/clear")
	if err != nil {
		t.Fatalf("run clear: %v", err)
	}
	if outcome.Output != "Cleared 2 message(s) (~19 tokens)." {
		t.Fatalf("clear output = %q", outcome.Output)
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

	outcome, err := runPlainEngineCommand(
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
	if !strings.Contains(outcome.Output, "Conversation compacted") ||
		!strings.Contains(outcome.Output, summary) {
		t.Fatalf("compact output = %q", outcome.Output)
	}
	messages := eng.GetMessages()
	if len(messages) < 2 ||
		messages[0].Extra["subtype"] != "compact_boundary" ||
		messages[1].Extra["subtype"] != "compact_summary" {
		t.Fatalf("canonical compacted messages = %#v", messages)
	}
}
