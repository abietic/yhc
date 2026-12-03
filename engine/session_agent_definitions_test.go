package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"

	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func writeReviewerDefinition(t *testing.T, dir, marker string) {
	t.Helper()
	mustWriteRuntimePluginFile(t, filepath.Join(dir, "reviewer.md"), "---\nname: reviewer\ndescription: show-"+marker+"\ntools: Read\nomitClaudeMd: true\n---\nexecute-"+marker+"\n")
}

func TestAgentCatalogFollowsRestoredProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	for root, marker := range map[string]string{a: "A", b: "B"} {
		writeReviewerDefinition(t, filepath.Join(root, ".claude", "agents"), marker)
	}
	writeP234aRestoreSource(t, transcripts, "target", b)
	for _, mode := range []string{"ordinary", "staged"} {
		t.Run(mode, func(t *testing.T) {
			cfg := p234aEngineConfig(t, transcripts, "host")
			cfg.CWD, cfg.ToolRegistry = a, tools.NewBuiltinRegistry()
			var observed string
			cfg.ChatModel = &funcModel{fn: func(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
				for _, m := range messages {
					if m.Role == schema.System {
						observed = m.Content
						break
					}
				}
				return schema.AssistantMessage("ok", nil), nil
			}}
			eng, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{restoreStaging: mode == "staged"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(eng.Close)
			if mode == "ordinary" {
				assertReviewerView(t, eng, "A")
			}
			if _, err := eng.ResumeSession(t.Context(), "target"); err != nil {
				t.Fatal(err)
			}
			if mode == "staged" {
				if def, ok := eng.AgentDefinition("reviewer"); !ok || def.WhenToUse != "show-B" || eng.currentSubagentExecutor() != nil {
					t.Fatal("passive target should be inspectable before executor publication")
				}
				if err := eng.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
			}
			assertReviewerView(t, eng, "B")
			_, err = eng.currentSubagentExecutor().ExecuteAgent(t.Context(), tools.AgentExecOptions{SubagentType: "reviewer", Task: "review", TranscriptDir: t.TempDir()})
			if err != nil || !strings.Contains(observed, "execute-B") || strings.Contains(observed, "execute-A") {
				t.Fatalf("child system prompt has target=%v, err=%v", strings.Contains(observed, "execute-B"), err)
			}
		})
	}
}

func assertReviewerView(t *testing.T, e *QueryEngine, marker string) {
	t.Helper()
	snapshot := e.RuntimeInspectionSnapshot()
	if got := snapshot.AgentDefinitions["reviewer"].WhenToUse; got != "show-"+marker {
		t.Fatalf("inspection reviewer = %q, want %q", got, marker)
	}
	for _, info := range e.modelVisibleTools() {
		if info.Name == "Agent" {
			if !strings.Contains(info.Desc, "reviewer: show-"+marker+"\n") {
				t.Fatalf("model-visible Agent description missing reviewer %s", marker)
			}
			return
		}
	}
	t.Fatal("Agent missing from model-visible tools")
}

type agentDefinitionServiceObserver struct {
	mu        sync.Mutex
	accessors []func() plugins.SessionAgentDefinitionsSnapshot
	atStart   []plugins.SessionAgentDefinitionsSnapshot
}

func (o *agentDefinitionServiceObserver) session(scope *plugins.ModuleScope) error {
	accessor, err := plugins.SessionAgentDefinitionsService.Get(scope)
	if err != nil {
		return err
	}
	o.mu.Lock()
	o.accessors = append(o.accessors, accessor)
	o.atStart = append(o.atStart, accessor())
	o.mu.Unlock()
	return nil
}

func (o *agentDefinitionServiceObserver) snapshot(index int) plugins.SessionAgentDefinitionsSnapshot {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.accessors[index]()
}

func (o *agentDefinitionServiceObserver) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.accessors)
}

func TestSessionAgentDefinitionsServiceUsesLiveSessionCatalog(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, child := t.TempDir(), t.TempDir(), t.TempDir()
	for root, marker := range map[string]string{a: "A", b: "B", child: "child"} {
		writeReviewerDefinition(t, filepath.Join(root, ".claude", "agents"), marker)
	}
	observer := &agentDefinitionServiceObserver{}
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name:            "test.agent-definition-view",
		SessionRequires: []string{"engine.agent-definitions"},
		Session:         observer.session,
	}, NewSubAgentExecutorModule("test.contributed-role", func(m model.BaseChatModel, r *tools.Registry, cwd string) (*SubAgentExecutor, error) {
		child := NewSubAgentExecutor(m, r, cwd)
		child.AgentDefinitions["embedded"] = BuiltInAgentDef{Name: "embedded", WhenToUse: "from constructor"}
		return child, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	registry := tools.NewBuiltinRegistry()
	open := func(id, cwd string) *QueryEngine {
		t.Helper()
		cfg := p234aEngineConfig(t, t.TempDir(), id)
		cfg.CWD, cfg.RuntimeProfile, cfg.ToolRegistry = cwd, profile, registry
		cfg.ChatModel = &fixedResponseModel{response: "done"}
		eng := NewQueryEngine(cfg)
		t.Cleanup(eng.Close)
		return eng
	}
	first := open("first", a)
	open("second", b)
	if observer.count() != 2 {
		t.Fatalf("session observers = %d, want two roots", observer.count())
	}
	for index, marker := range []string{"A", "B"} {
		view := observer.snapshot(index)
		if got := view.Definitions["reviewer"].WhenToUse; got != "show-"+marker || view.Diagnostic != "" {
			t.Fatalf("root %d view = %#v", index, view)
		}
	}

	if got := observer.snapshot(0).Definitions["embedded"].WhenToUse; got != "from constructor" {
		t.Fatalf("published constructor contribution = %q", got)
	}

	copy := observer.snapshot(0)
	info := copy.Definitions["reviewer"]
	info.Tools[0] = "mutated"
	copy.Definitions["reviewer"] = info
	delete(copy.Definitions, "Explore")
	if got := observer.snapshot(0).Definitions["reviewer"].Tools[0]; got != "Read" {
		t.Fatalf("extension changed live tools to %q", got)
	}
	if _, ok := observer.snapshot(0).Definitions["Explore"]; !ok {
		t.Fatal("extension removed a live definition")
	}

	writeReviewerDefinition(t, filepath.Join(a, ".claude", "agents"), "updated")
	if err := first.ReloadAgentDefinitions(); err != nil {
		t.Fatal(err)
	}
	if got := observer.snapshot(0).Definitions["reviewer"].WhenToUse; got != "show-updated" {
		t.Fatalf("reload view = %q", got)
	}
	mustWriteRuntimePluginFile(t, filepath.Join(a, ".claude", "agents", "broken.md"), "---\nname: broken\n---\nbroken")
	if err := first.ReloadAgentDefinitions(); err == nil {
		t.Fatal("broken reload succeeded")
	}
	if got := observer.snapshot(0).Definitions["reviewer"].WhenToUse; got != "show-updated" {
		t.Fatalf("failed reload changed view to %q", got)
	}
	if _, err := first.currentSubagentExecutor().ExecuteAgent(t.Context(), tools.AgentExecOptions{
		CWD: child, Task: "inspect", SubagentType: "reviewer", TranscriptDir: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	if observer.count() != 3 {
		t.Fatalf("session observers after child = %d", observer.count())
	}
	if got := observer.atStart[2].Definitions["reviewer"].WhenToUse; got != "show-child" {
		t.Fatalf("child view = %q", got)
	}
	if got := observer.snapshot(1).Definitions["reviewer"].WhenToUse; got != "show-B" {
		t.Fatalf("shared registry leaked first root into second: %q", got)
	}
	writeP234aRestoreSource(t, first.config.TranscriptDir, "target", b)
	if _, err := first.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	if got := observer.snapshot(0).Definitions["reviewer"].WhenToUse; got != "show-B" || observer.count() != 3 {
		t.Fatalf("original accessor after resume = %q, observers = %d", got, observer.count())
	}
	if got := observer.atStart[0].Definitions["reviewer"].WhenToUse; got != "show-A" {
		t.Fatalf("retained startup snapshot changed: %q", got)
	}
}

func TestSessionAgentDefinitionsServicePublishesStagedTargetOnlyAfterCommit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	writeReviewerDefinition(t, filepath.Join(a, ".claude", "agents"), "A")
	writeReviewerDefinition(t, filepath.Join(b, ".claude", "agents"), "B")
	writeP234aRestoreSource(t, transcripts, "target", b)
	observer := &agentDefinitionServiceObserver{}
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name:            "test.staged-agent-definition-view",
		SessionRequires: []string{"engine.agent-definitions"},
		Session:         observer.session,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := p234aEngineConfig(t, transcripts, "host")
	cfg.CWD, cfg.RuntimeProfile, cfg.ToolRegistry, cfg.ChatModel = a, profile, tools.NewBuiltinRegistry(), &fixedResponseModel{response: "done"}
	eng, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{restoreStaging: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	if observer.count() != 0 {
		t.Fatal("staging published a session module before selection")
	}
	if _, err := eng.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	if observer.count() != 0 {
		t.Fatal("staging published the target before commit")
	}
	if err := eng.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if observer.count() != 1 {
		t.Fatalf("committed staging views = %d", observer.count())
	}
	if got := observer.atStart[0].Definitions["reviewer"].WhenToUse; got != "show-B" {
		t.Fatalf("committed target view = %q", got)
	}
}

func TestSessionAgentDefinitionsServiceDoesNotPublishAbortedStagedTarget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	writeReviewerDefinition(t, filepath.Join(a, ".claude", "agents"), "A")
	writeReviewerDefinition(t, filepath.Join(b, ".claude", "agents"), "B")
	writeP234aRestoreSource(t, transcripts, "target", b)
	observer := &agentDefinitionServiceObserver{}
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name:            "test.aborted-agent-definition-view",
		SessionRequires: []string{"engine.agent-definitions"},
		Session:         observer.session,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := p234aEngineConfig(t, transcripts, "host")
	cfg.CWD, cfg.RuntimeProfile, cfg.ToolRegistry, cfg.ChatModel = a, profile, tools.NewBuiltinRegistry(), &fixedResponseModel{response: "done"}
	eng, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{restoreStaging: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	if _, err := eng.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	if err := eng.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if observer.count() != 0 {
		t.Fatal("aborted target published an extension scope")
	}
}

func TestAgentCatalogSelectedDirectoriesAndManualReload(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root, other := t.TempDir(), t.TempDir()
	for _, r := range []string{root, other} {
		writeReviewerDefinition(t, filepath.Join(r, ".claude", "agents"), "native")
	}
	dir := filepath.Join(root, "team-agents")
	writeReviewerDefinition(t, dir, "team")
	module := NewAgentDefinitionDirsModule("team.agents", func(cwd string) []string { return []string{filepath.Join(cwd, "team-agents")} })
	if _, err := plugins.NewRuntimeProfile(module, NewAgentDefinitionDirsModule("other.agents", projectAgentDirs)); err == nil {
		t.Fatal("admitted conflicting directories")
	}
	if _, err := plugins.NewRuntimeProfile(NewAgentDefinitionDirsModule("nil.agents", nil)); err == nil {
		t.Fatal("admitted nil selector")
	}
	registry := tools.NewBuiltinRegistry()
	open := func(name, root string, enabled bool) *QueryEngine {
		t.Helper()
		profile, err := plugins.ComposeSelectedRuntimeProfile(map[string]bool{"team.agents": enabled}, append(plugins.BuiltinRuntimeModules(), module)...)
		if err != nil {
			t.Fatal(err)
		}
		cfg := p234aEngineConfig(t, t.TempDir(), name)
		cfg.CommandEntrypoint = commands.EntrypointPlain
		cfg.CWD, cfg.RuntimeProfile, cfg.ToolRegistry, cfg.ChatModel = root, profile, registry, &toolPromptCaptureModel{}
		eng := NewQueryEngine(cfg)
		t.Cleanup(eng.Close)
		return eng
	}
	selected := open("selected", root, true)
	native := open("native", other, false)
	assertReviewerView(t, selected, "team")
	assertReviewerView(t, native, "native")
	for eng, want := range map[*QueryEngine]string{selected: "team", native: "native"} {
		events, admission := eng.SubmitMessage(t.Context(), "Review the example.")
		if admission.Err != nil {
			t.Fatal(admission.Err)
		}
		assertAutoCompactRestartTerminal(t, events)
		seen := eng.config.ChatModel.(*toolPromptCaptureModel)
		seen.mu.Lock()
		matched := false
		for _, round := range seen.descriptions {
			if strings.Contains(round["Agent"], "reviewer: show-"+want+"\n") {
				matched = true
			}
		}
		seen.mu.Unlock()
		if !matched {
			t.Fatalf("provider received no matching Agent schema for %s", want)
		}
	}

	writeReviewerDefinition(t, dir, "edited")
	result := selected.executeCommand(t.Context(), "/reload-plugins agents", "", nil).result
	if result.Status != CommandResultSucceeded {
		t.Fatalf("reload command = %+v", result)
	}
	assertReviewerView(t, selected, "edited")
	if got := selected.currentSubagentExecutor().roleDefinition("reviewer").SystemPrompt; got != "execute-edited" {
		t.Fatalf("executor sees %q", got)
	}
	bad := filepath.Join(dir, "broken.md")
	mustWriteRuntimePluginFile(t, bad, "---\nname: broken\n---\nbroken")
	writeReviewerDefinition(t, dir, "pending")
	if err := selected.ReloadAgentDefinitions(); err == nil || !strings.Contains(err.Error(), "broken.md") {
		t.Fatalf("bad reload = %v", err)
	}
	assertReviewerView(t, selected, "edited")
	assertReviewerView(t, native, "native")
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	if err := selected.ReloadAgentDefinitions(); err != nil {
		t.Fatal(err)
	}
	assertReviewerView(t, selected, "pending")
}

func TestAgentCatalogSlowReloadCannotRestoreOldProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	start, release := make(chan struct{}), make(chan struct{})
	var block atomic.Bool
	profile, err := plugins.NewRuntimeProfile(NewAgentDefinitionDirsModule("test.dirs", func(cwd string) []string {
		if cwd == a && block.CompareAndSwap(true, false) {
			close(start)
			<-release
		}
		return []string{filepath.Join(cwd, "agents")}
	}))
	if err != nil {
		t.Fatal(err)
	}
	writeReviewerDefinition(t, filepath.Join(a, "agents"), "A")
	writeReviewerDefinition(t, filepath.Join(b, "agents"), "B")
	mustWriteRuntimePluginFile(t, filepath.Join(b, "agents", "broken.md"), "---\nname: broken\n---\nbroken")
	writeP234aRestoreSource(t, transcripts, "target", b)
	cfg := p234aEngineConfig(t, transcripts, "host")
	cfg.CWD, cfg.RuntimeProfile, cfg.ToolRegistry, cfg.ChatModel = a, profile, tools.NewBuiltinRegistry(), &fixedResponseModel{}
	eng := NewQueryEngine(cfg)
	t.Cleanup(eng.Close)
	block.Store(true)
	done := make(chan error, 1)
	go func() { done <- eng.ReloadAgentDefinitions() }()
	<-start
	_, err = eng.ResumeSession(t.Context(), "target")
	close(release)
	if reloadErr := <-done; reloadErr == nil || err != nil {
		t.Fatalf("reload = %v, restore = %v", reloadErr, err)
	}
	assertReviewerView(t, eng, "B")
	if !strings.Contains(eng.RuntimeInspectionSnapshot().AgentDiagnostic, "broken.md") {
		t.Fatal("target load lost its diagnostic")
	}
}

type reloadAfterAgentAdmission struct {
	*SubAgentExecutor
	reload func() error
}

func (r reloadAfterAgentAdmission) RecordAgentExecutionAdmission(ctx context.Context, opts tools.AgentExecOptions, messages []*schema.Message) error {
	if err := r.SubAgentExecutor.RecordAgentExecutionAdmission(ctx, opts, messages); err != nil {
		return err
	}
	return r.reload()
}

func TestAgentCatalogAdmittedChildKeepsRoleAcrossReload(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	dir := filepath.Join(root, ".claude", "agents")
	writeReviewerDefinition(t, dir, "before")
	cfg := p234aEngineConfig(t, t.TempDir(), "parent")
	cfg.CWD, cfg.ToolRegistry = root, tools.NewBuiltinRegistry()
	cfg.ChatModel = &funcModel{fn: func(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
		for _, msg := range messages {
			if msg.Role == schema.System && strings.Contains(msg.Content, "execute-before") {
				return schema.AssistantMessage("original role", nil), nil
			}
		}
		return schema.AssistantMessage("different role", nil), nil
	}}
	eng := NewQueryEngine(cfg)
	t.Cleanup(eng.Close)
	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	runner.SetExecutor(reloadAfterAgentAdmission{eng.currentSubagentExecutor(), func() error {
		writeReviewerDefinition(t, dir, "after")
		return eng.ReloadAgentDefinitions()
	}})
	result, err := tools.RunAgent(t.Context(), runner, tools.AgentExecOptions{Task: "review", SubagentType: "reviewer", CWD: root, ParentSessionID: "parent", ParentThreadID: "parent"})
	if err != nil || result == nil || result.Result != "original role" {
		t.Fatalf("execution = %+v, %v", result, err)
	}
	assertReviewerView(t, eng, "after")
}

func TestAgentCatalogComposesConstructorEditsAndDirectoryPolicy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	writeReviewerDefinition(t, filepath.Join(root, "team-agents"), "selected")
	cfg := p234aEngineConfig(t, t.TempDir(), "parent")
	profile, err := plugins.NewRuntimeProfile(
		NewAgentDefinitionDirsModule("test.dirs", func(cwd string) []string { return []string{filepath.Join(cwd, "team-agents")} }),
		NewSubAgentExecutorModule("test.constructor", func(m model.BaseChatModel, r *tools.Registry, cwd string) (*SubAgentExecutor, error) {
			child := NewSubAgentExecutor(m, r, cwd)
			delete(child.AgentDefinitions, "Explore")
			child.AgentDefinitions["embedded"] = BuiltInAgentDef{Name: "embedded", SystemPrompt: "constructor"}
			return child, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	cfg.CWD, cfg.RuntimeProfile, cfg.ChatModel, cfg.ToolRegistry = root, profile, &fixedResponseModel{}, tools.NewBuiltinRegistry()
	e := NewQueryEngine(cfg)
	t.Cleanup(e.Close)
	for _, marker := range []string{"selected", "edited"} {
		writeReviewerDefinition(t, filepath.Join(root, "team-agents"), marker)
		if err := e.ReloadAgentDefinitions(); err != nil {
			t.Fatal(err)
		}
		assertReviewerView(t, e, marker)
		if def, ok := e.AgentDefinition("embedded"); !ok || def.SystemPrompt != "constructor" {
			t.Fatal("lost constructor contribution")
		}
		if _, ok := e.AgentDefinition("Explore"); ok {
			t.Fatal("revived removed constructor definition")
		}
	}
}

func TestAgentCatalogAdministrationInspectsWithoutExecutor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := p234aEngineConfig(t, t.TempDir(), "admin")
	dir := filepath.Join(cfg.CWD, ".claude", "agents")
	writeReviewerDefinition(t, dir, "A")
	e, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{administration: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	writeReviewerDefinition(t, dir, "B")
	if err := e.ReloadAgentDefinitions(); err != nil {
		t.Fatal(err)
	}
	if def, ok := e.AgentDefinition("reviewer"); !ok || def.WhenToUse != "show-B" || e.currentSubagentExecutor() != nil {
		t.Fatal("administrative reload must only refresh inspection")
	}
}

func TestAgentCatalogRejectedDispatchReleasesAdmission(t *testing.T) {
	for _, phase := range []string{"launch", "resident", "evicted"} {
		t.Run(phase, func(t *testing.T) {
			runner := tools.NewAgentRunner(1)
			runner.SetOutputDir(t.TempDir())
			cfg := p234aEngineConfig(t, t.TempDir(), "root")
			cfg.ChatModel, cfg.ToolRegistry = &fixedResponseModel{response: "ok"}, tools.NewBuiltinRegistry()
			e := NewQueryEngine(cfg)
			t.Cleanup(e.Close)
			child := e.currentSubagentExecutor()
			var reject, closed atomic.Bool
			runner.SetLifecycleAdmission(func() bool { return !closed.Load() })
			runner.SetExecutor(reloadAfterAgentAdmission{child, func() error { closed.Store(reject.Load()); return nil }})
			opts := tools.AgentExecOptions{AgentID: "catalog-reject", Task: "first", SubagentType: "reviewer", ParentSessionID: "root", ParentThreadID: "root"}
			if phase != "launch" {
				if _, err := tools.RunAgent(t.Context(), runner, opts); err != nil {
					t.Fatal(err)
				}
				if phase == "evicted" {
					runner.Cleanup(0)
				}
			}
			reject.Store(true)
			var err error
			if phase == "launch" {
				_, err = tools.RunAgent(t.Context(), runner, opts)
			} else {
				_, _, err = runner.ContinueAgentGeneration(opts.AgentID, 1, tools.MessagePayload{Content: "next"})
			}
			if err == nil || !closed.Load() {
				t.Fatalf("expected rejection after admission, got %v", err)
			}
			child.admittedChildrenMu.Lock()
			defer child.admittedChildrenMu.Unlock()
			if len(child.admittedChildren) != 0 {
				t.Fatalf("retained %d rejected admissions", len(child.admittedChildren))
			}
		})
	}
}
