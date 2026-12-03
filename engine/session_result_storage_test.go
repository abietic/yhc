package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestSessionResultStorageBindingCrossProjectAndStagedRestore(t *testing.T) {
	transcripts := t.TempDir()
	hostDir := filepath.Join(transcripts, "host-store")
	targetDir := filepath.Join(transcripts, "target-store")
	targetCWD := t.TempDir()
	writeP234aRestoreSource(t, targetDir, "target", targetCWD)
	target := session.SessionInfo{
		SessionID:      "target",
		CWD:            targetCWD,
		TranscriptDir:  targetDir,
		TranscriptPath: filepath.Join(targetDir, "target.jsonl"),
	}

	ordinary := newP234aOrdinaryEngine(t, hostDir, "host", nil)
	t.Cleanup(ordinary.Close)
	prior := ordinary.resultStorageBinding.storage
	priorStored, err := prior.StoreComplete("Bash", "old session output")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ordinary.ResumeSessionInfo(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	if ordinary.resultStorageBinding.storage == prior {
		t.Fatal("cross-project restore retained the old result storage")
	}
	currentStored, err := ordinary.resultStorageBinding.storage.StoreComplete("Bash", "target session output")
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		name string
		path string
		want string
	}{
		{"prior", priorStored.FilePath, filepath.Join(hostDir, "host", "tool_results")},
		{"current", currentStored.FilePath, filepath.Join(targetDir, "target", "tool_results")},
	} {
		if filepath.Dir(check.path) != check.want {
			t.Errorf("%s path = %q, want parent %q", check.name, check.path, check.want)
		}
	}
	if got, err := prior.Retrieve(priorStored.ID); err != nil || got != "old session output" {
		t.Fatalf("prior storage after resume = %q, %v", got, err)
	}

	stagedDir := filepath.Join(transcripts, "staged-target-store")
	stagedCWD := t.TempDir()
	writeP234aRestoreSource(t, stagedDir, "staged-target", stagedCWD)
	stagedTarget := session.SessionInfo{
		SessionID:      "staged-target",
		CWD:            stagedCWD,
		TranscriptDir:  stagedDir,
		TranscriptPath: filepath.Join(stagedDir, "staged-target.jsonl"),
	}
	staged := newP234aRestoreStagingEngine(t, stagedDir, "staged-host")
	if _, err := staged.ResumeSessionInfo(t.Context(), stagedTarget); err != nil {
		t.Fatal(err)
	}
	stagedToolDir := filepath.Join(stagedDir, "staged-target", "tool_results")
	if _, err := os.Stat(stagedToolDir); !os.IsNotExist(err) {
		t.Fatalf("passive restore created result directory: %v", err)
	}
	if err := staged.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stagedToolDir); !os.IsNotExist(err) {
		t.Fatalf("aborted restore created result directory: %v", err)
	}

	body := strings.Repeat("staged-result", 6000)
	cfg := p234aEngineConfig(t, hostDir, "commit-host")
	cfg.ToolRegistry = largeFixtureRegistry(body)
	cfg.ChatModel = &canonicalScriptModel{responses: []canonicalModelResponse{
		{chunks: []*schema.Message{schema.AssistantMessage("", []schema.ToolCall{canonicalNamedToolCall("staged-tool", "LargeFixture", `{}`)})}},
		{chunks: []*schema.Message{schema.AssistantMessage("done", nil)}},
	}}
	committed := NewRestoreStagingQueryEngine(cfg)
	t.Cleanup(committed.Close)
	if _, err := committed.ResumeSessionInfo(t.Context(), stagedTarget); err != nil {
		t.Fatal(err)
	}
	if _, admission := committed.SubmitMessage(t.Context(), "run fixture"); !errors.Is(admission.Err, ErrRestoreStagingTransition) {
		t.Fatalf("pre-commit turn admission = %v", admission.Err)
	}
	if err := committed.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stagedToolDir); !os.IsNotExist(err) {
		t.Fatalf("commit created an unused result directory: %v", err)
	}
	events, admission := committed.SubmitMessage(t.Context(), "run fixture")
	if admission.Err != nil {
		t.Fatal(admission.Err)
	}
	assertAutoCompactRestartTerminal(t, events)
	entries, err := os.ReadDir(stagedToolDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("staged tool outputs = %v, %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(stagedToolDir, entries[0].Name()))
	if err != nil || string(data) != body {
		t.Fatalf("retained %d bytes after commit, want %d: %v", len(data), len(body), err)
	}
}

func TestSessionResultStorageBindingChildToolResultsUseChildSession(t *testing.T) {
	childDir, childCWD := t.TempDir(), t.TempDir()
	large := strings.Repeat("large-result", 6000)
	bashOutput := strings.Repeat("x", 12000) + "\n"
	registry := largeFixtureRegistry(large)
	want := map[string]string{"large": large}
	calls := []schema.ToolCall{canonicalNamedToolCall("large", "LargeFixture", `{}`)}
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(childCWD, "output.txt"), []byte(bashOutput), 0o600); err != nil {
			t.Fatal(err)
		}
		want["bash"] = bashOutput
		calls = append(calls, canonicalNamedToolCall("bash", "Bash", `{"command":"cat output.txt"}`))
	}
	receipts := make(map[string]string)
	cfg := p234aEngineConfig(t, t.TempDir(), "parent")
	cfg.ToolRegistry = registry
	cfg.ChatModel = &funcModel{fn: func(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
		for _, msg := range messages {
			if msg.Role == schema.Tool {
				receipts[msg.ToolCallID] = msg.Content
			}
		}
		if len(receipts) > 0 {
			return schema.AssistantMessage("done", nil), nil
		}
		return schema.AssistantMessage("", calls), nil
	}}
	parent := NewQueryEngine(cfg)
	t.Cleanup(parent.Close)
	_, err := parent.currentSubagentExecutor().ExecuteAgent(t.Context(), tools.AgentExecOptions{
		SessionID: "child-store", ThreadID: "child-store", AgentID: "child-store",
		Task: "store tool output", SubagentType: "general-purpose", TranscriptDir: childDir, CWD: childCWD,
		Mode: string(permission.ModeBypassPermissions),
	})
	if err != nil {
		t.Fatal(err)
	}
	for id, body := range want {
		_, pathAndPreview, ok := strings.Cut(receipts[id], "Full output saved to: ")
		path, _, _ := strings.Cut(pathAndPreview, "\n")
		if !ok || filepath.Dir(path) != filepath.Join(childDir, "child-store", "tool_results") {
			t.Fatalf("tool %s did not return a receipt in the child directory: %q", id, path)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != body {
			t.Fatalf("tool %s retained %d bytes, want %d, error %v", id, len(data), len(body), err)
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.TranscriptDir, "parent", "tool_results")); !os.IsNotExist(err) {
		t.Fatalf("child touched parent's output directory: %v", err)
	}
}

func largeFixtureRegistry(body string) *tools.Registry {
	registry := tools.NewBuiltinRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "LargeFixture"}, IsReadOnly: true,
		ExecuteCtx: func(context.Context, string) (string, error) { return body, nil },
	})
	return registry
}
