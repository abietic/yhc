package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
)

func TestSubAgentModuleRejectsMissingFactory(t *testing.T) {
	if _, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule("test.invalid-agent", nil)); err == nil {
		t.Fatal("configured an executor module without a constructor")
	}
}

func TestSubAgentModuleRejectsReusedExecutorBeforePublication(t *testing.T) {
	var shared *SubAgentExecutor
	factory := func(m model.BaseChatModel, r *tools.Registry, cwd string) (*SubAgentExecutor, error) {
		if shared == nil {
			shared = NewSubAgentExecutor(m, r, cwd)
		}
		return shared, nil
	}
	profile, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule("test.once", factory))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule("test.a", factory), NewSubAgentExecutorModule("test.b", factory)); err == nil {
		t.Fatal("two enabled constructors claimed the same service")
	}
	config := QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir(), ChatModel: &fixedResponseModel{response: "done"}, ToolRegistry: tools.NewRegistry(), RuntimeProfile: profile}
	first := NewQueryEngine(config)
	t.Cleanup(first.Close)
	config.TaskManager = tools.NewTaskManager()
	second, err := OpenQueryEngine(config)
	if second != nil || err == nil || !strings.Contains(err.Error(), "fresh executor") || config.TaskManager.AuthorityBound() {
		t.Fatalf("reused executor admitted or task authority published: %p, %v", second, err)
	}
	if shared.TaskManager != first.taskManager {
		t.Fatal("the rejected session rebound the first executor")
	}
}

func TestSubAgentConstructorUsesAdmittedRestoreProject(t *testing.T) {
	for _, tc := range []struct {
		name   string
		staged bool
	}{{"live", false}, {"staged", true}} {
		t.Run(tc.name, func(t *testing.T) {
			host, target := t.TempDir(), t.TempDir()
			dir := filepath.Join(target, "transcripts")
			r := writeEngineSelectedSession(t, dir, "target", "saved")
			var calls []string
			reject := errors.New("reject target")
			fail := true
			type sourceDirKey struct{}
			module := NewSubAgentExecutorModule("test.project", func(m model.BaseChatModel, r *tools.Registry, cwd string) (*SubAgentExecutor, error) {
				calls = append(calls, cwd)
				if cwd == target && fail {
					return nil, reject
				}
				child := NewSubAgentExecutor(m, r, cwd)
				child.ParentAbort = context.WithValue(t.Context(), sourceDirKey{}, cwd)
				return child, nil
			})
			profile, err := plugins.NewRuntimeProfile(module)
			if err != nil {
				t.Fatal(err)
			}
			cfg := QueryEngineConfig{SessionID: "host", CWD: host, TranscriptDir: t.TempDir(), RuntimeProfile: profile, ChatModel: &fixedResponseModel{response: "ok"}, ToolRegistry: tools.NewBuiltinRegistry()}
			e, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{restoreStaging: tc.staged})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(e.Close)
			info := session.SessionInfo{SessionID: "target", CWD: target, TranscriptDir: dir, TranscriptPath: r.Path()}
			original := e.currentSubagentExecutor()
			activate := func() error { _, err := e.ResumeSessionInfo(t.Context(), info); return err }
			wantCalls := []string{host, target, target}
			if tc.staged {
				if err := activate(); err != nil {
					t.Fatal(err)
				}
				if len(calls) != 0 || original != nil || e.agentRunner.HasExecutor() || e.taskManager.AuthorityBound() {
					t.Fatal("passive restore published resources")
				}
				activate = e.CommitRestoreStaging
				wantCalls = []string{target, target}
			}
			if err := activate(); !errors.Is(err, reject) {
				t.Fatalf("constructor rejection = %v", err)
			}
			if e.currentSubagentExecutor() != original || (!tc.staged && e.config.SessionID != "host") {
				t.Fatal("failed construction changed the active owner")
			}
			fail = false
			if err := activate(); err != nil {
				t.Fatal(err)
			}
			if tc.staged {
				if err := activate(); err != nil {
					t.Fatal(err)
				}
			}
			child := e.currentSubagentExecutor()
			if child == nil || child == original || child.ParentAbort.Value(sourceDirKey{}) != target || !slices.Equal(calls, wantCalls) {
				t.Fatalf("restored executor did not capture target: %p calls %v", child, calls)
			}
		})
	}
}

func TestSharedAgentRunnerElectsOneExecutor(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	start := make(chan struct{})
	done := make(chan struct{}, 2)
	var installs atomic.Int32
	for range 2 {
		go func() {
			<-start
			if runner.InstallExecutorIfAbsent(new(SubAgentExecutor)) {
				installs.Add(1)
			}
			done <- struct{}{}
		}()
	}
	close(start)
	<-done
	<-done
	if installs.Load() != 1 {
		t.Fatalf("installed %d executors", installs.Load())
	}
}
