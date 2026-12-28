package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

// A different process can replace the admitted generation before engine
// construction or between engine completion and the runner's final write.
type replacedChildAdmission struct {
	*SubAgentExecutor
	after   bool
	replace func() error
}

func (e *replacedChildAdmission) ExecuteAgent(ctx context.Context, opts tools.AgentExecOptions) (*tools.AgentExecResult, error) {
	if !e.after {
		if err := e.replace(); err != nil {
			return nil, err
		}
	}
	result, err := e.SubAgentExecutor.ExecuteAgent(ctx, opts)
	if err == nil && e.after {
		err = e.replace()
	}
	return result, err
}

func TestSessionWriterRejectsReplacedChildPlan(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		config := sessionWriterConfig(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), &canonicalScriptModel{}, tools.NewRegistry())
		rec, err := config.RuntimeProfile.StorageProvider().OpenRecorder("plan-child", filepath.Join(dir, "transcripts"))
		if err != nil {
			t.Fatal(err)
		}
		defer rec.Close()
		meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, rec))
		if meta == nil || meta.PermissionMode != string(permission.ModePlan) {
			t.Fatal("missing child Plan admission")
		}
		switch os.Getenv("YHC_TEST_GOAL_GRAPH_CUT") {
		case "binding", "unchanged":
			if meta.GoalBinding == nil || meta.GoalBinding.ObjectiveRevision == 0 {
				t.Fatal("goal identity was not persisted with the admitted child")
			}
			if os.Getenv("YHC_TEST_GOAL_GRAPH_CUT") == "unchanged" {
				return
			}
			meta.GoalBinding.ObjectiveRevision++
		case "parent":
			meta.ParentAgentID = "another-parent"
		default:
			meta.AgentGeneration++
		}
		if err := session.WriteSessionMetadata(rec, meta); err != nil {
			t.Fatal(err)
		}
		if err := rec.RecordMessages([]*schema.Message{schema.UserMessage("new task")}); err != nil {
			t.Fatal(err)
		}
		if err := rec.Flush(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "child.out"), []byte("new output"), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{"generation", "parent", "after", "binding", "unchanged"} {
				t.Run(cut, func(t *testing.T) { testReplacedChildPlan(t, backend, cut) })
			}
		})
	}
}

func testReplacedChildPlan(t *testing.T, backend, cut string) {
	t.Helper()
	dir := t.TempDir()
	model := &canonicalScriptModel{}
	config := sessionWriterConfig(t, dir, backend, model, tools.NewRegistry())
	executor := &replacedChildAdmission{SubAgentExecutor: NewSubAgentExecutor(model, tools.NewRegistry(), dir), after: cut == "after"}
	executor.RuntimeProfile = config.RuntimeProfile
	if cut == "binding" || cut == "unchanged" {
		executor.after = true
		executor.RuntimeState = NewRuntimeStateStore()
		root, _, finish := newP242bGoalRuntime(t, 100)
		defer finish()
		executor.goalBindingSnapshot = root.currentGoalExecutionIdentity
		executor.goalUsageReporterFactory = root.bindGoalUsageReporterForChild
		model.responses = []canonicalModelResponse{{chunks: []*schema.Message{{
			Role: schema.Assistant, Content: "done", ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{TotalTokens: 7}},
		}}}}
		defer func() {
			state := root.goalService.snapshot()
			if state == nil || state.TokensUsed != 7 || state.UsageLedgerRevision != 1 || state.PendingUsageAdmission != nil {
				t.Errorf("child usage was not settled exactly once: %+v", state)
			}
		}()
	}
	metadata := filepath.Join(dir, "agents", "child.json")
	var before []byte
	executor.replace = func() error {
		raw, err := os.ReadFile(metadata)
		if err != nil {
			return err
		}
		before = raw
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		out, err := sessionWriterChild(ctx, "TestSessionWriterRejectsReplacedChildPlan", dir, backend, cut, "replace").CombinedOutput()
		if err != nil {
			return errors.Join(err, errors.New(string(out)))
		}
		return nil
	}
	store := config.RuntimeProfile.StorageProvider()
	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(dir)
	runner.SetExecutor(executor)
	runner.SetTranscriptOpener(store.OpenRecorder)
	_, err := tools.RunAgent(t.Context(), runner, tools.AgentExecOptions{
		SessionID: "plan-child", ThreadID: "plan-thread", AgentID: "child", ParentAgentID: "parent", Mode: "plan", Task: "review",
	})
	if cut == "unchanged" {
		if err != nil || model.callCount != 1 || executor.frozenGoalBinding("child", 1) != nil {
			t.Fatalf("valid child did not finish after releasing its live binding: calls=%d err=%v", model.callCount, err)
		}
		return
	}
	wantCalls := 0
	if executor.after {
		wantCalls = 1
	}
	if err == nil || !strings.Contains(err.Error(), transcript.ErrTranscriptRevisionChanged.Error()) || model.callCount != wantCalls {
		t.Errorf("replaced child admission: err=%v calls=%d want=%d", err, model.callCount, wantCalls)
	}
	if len(runner.PollAgentNotifications()) != 0 {
		t.Error("replaced child published a completion notification")
	}
	rec, err := store.OpenRecorder("plan-child", filepath.Join(dir, "transcripts"))
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	if backend == "sqlite" {
		if err := os.Remove(rec.Path()); err != nil {
			t.Fatal(err)
		}
	}
	messages := sessionWriterProjection(t, rec).Messages
	if len(messages) == 0 || messages[len(messages)-1].Content != "new task" {
		t.Error("stale child replaced the new task")
	}
	if output, err := os.ReadFile(filepath.Join(dir, "child.out")); err != nil || string(output) != "new output" {
		t.Errorf("stale output: %q err=%v", output, err)
	}
	if raw, err := os.ReadFile(metadata); err != nil || len(before) == 0 || !bytes.Equal(raw, before) {
		t.Errorf("old runner published terminal metadata: %v", err)
	}
}
