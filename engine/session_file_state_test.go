package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestSessionFileStateRestoreReplacesInjectedProjectCache(t *testing.T) {
	transcriptDir := t.TempDir()
	hostRoot := t.TempDir()
	targetRoot := t.TempDir()
	const targetID = "file-state-target"
	targetPath := filepath.Join(targetRoot, "same.go")
	hostPath := filepath.Join(hostRoot, "same.go")
	writeP234aRestoreSource(t, transcriptDir, targetID, targetRoot)

	targetRecorder := transcript.NewRecorder(targetID, transcriptDir)
	if err := targetRecorder.RecordLifecycleBoundary(
		transcript.LifecycleCheckpoint,
		nil,
		nil,
		map[string]transcript.FileState{
			targetPath: {Path: targetPath, WasRead: true},
		},
	); err != nil {
		t.Fatal(err)
	}
	if err := targetRecorder.Close(); err != nil {
		t.Fatal(err)
	}

	injected := NewFileStateCache()
	injected.ReadFiles[hostPath] = true
	config := p234aEngineConfig(t, transcriptDir, "host")
	config.CWD = hostRoot
	config.FileStateCache = injected
	config.ChatModel = &fixedResponseModel{response: "ok"}
	config.ToolRegistry = tools.NewBuiltinRegistry()
	engine := NewQueryEngine(config)
	t.Cleanup(engine.Close)
	if engine.fileStateCache != injected || engine.currentSubagentExecutor().ParentFileState != injected {
		t.Fatal("startup did not share the injected file cache with new subagents")
	}

	if _, err := engine.ResumeSession(t.Context(), targetID); err != nil {
		t.Fatal(err)
	}
	if engine.fileStateCache == injected {
		t.Fatal("resume retained the previous project's injected cache")
	}
	if read, _, _ := p341FileState(engine.fileStateCache, targetPath); !read {
		t.Fatalf("resumed cache did not restore %q", targetPath)
	}
	if read, _, _ := p341FileState(engine.fileStateCache, hostPath); read {
		t.Fatalf("resumed cache retained host project path %q", hostPath)
	}
	if engine.currentSubagentExecutor().ParentFileState != engine.fileStateCache {
		t.Fatal("new subagent executions do not inherit the resumed cache")
	}
	if read, _, _ := p341FileState(injected, hostPath); !read {
		t.Fatal("resume mutated the externally injected startup cache")
	}

	stageCfg := p234aEngineConfig(t, transcriptDir, "stage")
	stageCfg.FileStateCache = injected
	staged := NewRestoreStagingQueryEngine(stageCfg)
	t.Cleanup(staged.Close)
	if _, err := staged.ResumeSession(t.Context(), targetID); err != nil {
		t.Fatal(err)
	}
	if !staged.fileStateCache.ReadFiles[targetPath] || staged.fileStateCache.ReadFiles[hostPath] {
		t.Fatal("passive replay did not reconstruct the target history")
	}
	if err := staged.AbortRestoreStaging(); err != nil || !injected.ReadFiles[hostPath] || injected.ReadFiles[targetPath] {
		t.Fatalf("discarding the staged cache changed the injected history: %v", err)
	}
}

func TestSessionFileStateClearRebindsFutureSubagentsOnly(t *testing.T) {
	cfg := p234aEngineConfig(t, t.TempDir(), "clear-file-state")
	cfg.CommandEntrypoint = commands.EntrypointPlain
	cfg.ToolRegistry = tools.NewBuiltinRegistry()
	childFile := filepath.Join(cfg.CWD, "read.txt")
	if err := os.WriteFile(childFile, []byte("child file"), 0o600); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"file_path": childFile})
	if err != nil {
		t.Fatal(err)
	}
	cfg.ChatModel = &funcModel{fn: func(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
		for _, msg := range messages {
			if msg.Role == schema.Tool {
				return schema.AssistantMessage("done", nil), nil
			}
		}
		return schema.AssistantMessage("", []schema.ToolCall{canonicalNamedToolCall("read-child", "Read", string(args))}), nil
	}}
	e := NewQueryEngine(cfg)
	t.Cleanup(e.Close)
	oldPath := filepath.Join(cfg.CWD, "parent.go")
	e.fileStateCache.ReadFiles[oldPath] = true
	childDir := t.TempDir()
	runChild := func(id string) map[string]transcript.FileState {
		t.Helper()
		scope := RuntimeInputScope{SessionID: id, ThreadID: id + "-thread", AgentID: id + "-agent"}
		path := RuntimeInputPersistencePath(filepath.Join(childDir, id+".jsonl"))
		c, err := NewRuntimeInputCoordinator(RuntimeInputCoordinatorConfig{
			SessionID: scope.SessionID, ThreadID: scope.ThreadID, AgentID: scope.AgentID, Path: path,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Enqueue(RuntimeItem{
			ID: "previous-stop", Kind: RuntimeItemStop, Priority: RuntimePriorityNow,
			Scope: scope, Stop: &RuntimeStop{Mode: RuntimeStopImmediate, Reason: "previous run"},
		}); err != nil {
			t.Fatal(err)
		}
		_, err = e.currentSubagentExecutor().ExecuteAgent(t.Context(), tools.AgentExecOptions{
			SubagentType: "general-purpose", Task: "read the child file", CWD: cfg.CWD, TranscriptDir: childDir,
			SessionID: scope.SessionID, ThreadID: scope.ThreadID, AgentID: scope.AgentID, Mode: "bypassPermissions",
		})
		if err != nil {
			t.Fatal(err)
		}
		ledger, err := loadRuntimeInputEnvelope(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range ledger.Items {
			if item.ID == "previous-stop" {
				t.Fatal("child did not recover its own input ledger")
			}
		}
		r := transcript.NewRecorder(id, childDir)
		defer r.Close()
		loaded, err := r.LoadFull()
		if err != nil || len(loaded.FileSnapshots) == 0 {
			t.Fatalf("child %s missing read snapshot: %v", id, err)
		}
		return loaded.FileSnapshots[len(loaded.FileSnapshots)-1]
	}
	before := runChild("before")
	if !before[oldPath].WasRead || !before[childFile].WasRead || e.fileStateCache.ReadFiles[childFile] {
		t.Fatal("first child did not privately extend its inherited file history")
	}
	assertSingleCommandResultThenTerminal(t, drainRuntimeEvents(t, e, "/clear"), CommandResultSucceeded)
	after := runChild("after")
	if after[oldPath].WasRead || !after[childFile].WasRead || e.fileStateCache.ReadFiles[oldPath] {
		t.Fatal("child launched after /clear did not start with the cleared parent history")
	}
}
