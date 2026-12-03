package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/abietic/yhc/engine/containment"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

func TestSessionShellModuleCreatesFreshManagerForRootAndChild(t *testing.T) {
	var mu sync.Mutex
	var managers []*tools.ShellManager
	profile, err := plugins.NewRuntimeProfile(NewSessionShellModule(
		"test.session-shell",
		func(string) (*tools.ShellManager, error) {
			manager := tools.NewShellManager()
			mu.Lock()
			managers = append(managers, manager)
			mu.Unlock()
			return manager, nil
		},
	))
	if err != nil {
		t.Fatal(err)
	}

	cwd := t.TempDir()
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "shell-module-root",
		ThreadID:       "shell-module-root",
		CWD:            cwd,
		TranscriptDir:  t.TempDir(),
		ChatModel:      &fixedResponseModel{response: "child complete"},
		ToolRegistry:   tools.NewBuiltinRegistry(),
		MCPManager:     tools.NewMCPToolManager(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if _, err := engine.shellManager.GetOrCreateAt("parent", cwd); err != nil {
		t.Fatal(err)
	}

	result, err := engine.subagentExecutor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
		Task: "finish", SubagentType: "general-purpose", TranscriptDir: t.TempDir(),
	})
	if err != nil || result == nil || result.Result != "child complete" {
		t.Fatalf("child execution result=%#v err=%v", result, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(managers) != 2 || managers[0] == managers[1] {
		t.Fatalf("shell factory managers = %#v, want distinct root and child managers", managers)
	}
	if len(managers[0].ListShells()) != 1 || managers[0].GuestBindingDigest() == managers[1].GuestBindingDigest() {
		t.Fatal("child execution did not preserve an independent binding and the active parent shell")
	}
}

func TestSessionShellModuleDefersToInjectedManager(t *testing.T) {
	var calls int
	profile, err := plugins.NewRuntimeProfile(NewSessionShellModule(
		"test.session-shell",
		func(string) (*tools.ShellManager, error) {
			calls++
			return tools.NewShellManager(), nil
		},
	))
	if err != nil {
		t.Fatal(err)
	}
	borrowed := tools.NewShellManager()
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "borrowed-shell",
		CWD:            t.TempDir(),
		TranscriptDir:  t.TempDir(),
		ShellManager:   borrowed,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer borrowed.KillAll()
	if _, err := borrowed.GetOrCreateAt("borrowed", engine.GetCWD()); err != nil {
		t.Fatal(err)
	}
	engine.Close()
	if len(borrowed.ListShells()) != 1 {
		t.Fatal("closing the borrowing engine killed its caller's shell")
	}
	if calls != 0 {
		t.Fatalf("shell module factory calls = %d, want 0 for injected manager", calls)
	}
}

func TestSessionShellModuleRejectsManagerWithActiveShell(t *testing.T) {
	shared := tools.NewShellManager()
	if _, err := shared.GetOrCreate("still-owned"); err != nil {
		t.Fatal(err)
	}
	defer shared.KillAll()
	profile, err := plugins.NewRuntimeProfile(NewSessionShellModule(
		"test.session-shell",
		func(string) (*tools.ShellManager, error) { return shared, nil },
	))
	if err != nil {
		t.Fatal(err)
	}
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "reused-shell",
		CWD:            t.TempDir(),
		TranscriptDir:  t.TempDir(),
	})
	if engine != nil || err == nil {
		t.Fatalf("OpenQueryEngine engine=%p err=%v, want fresh-manager rejection", engine, err)
	}
	if len(shared.ListShells()) != 1 {
		t.Fatal("failed construction released the factory-owned manager")
	}
}

func TestSessionShellModuleRejectsRestoreBeforeIdentityPublication(t *testing.T) {
	hostRoot := t.TempDir()
	restoredRoot := filepath.Join(hostRoot, "restored")
	if err := os.Mkdir(restoredRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	transcriptDir := t.TempDir()
	const sessionID = "shell-module-restore"
	writeP234aRestoreSource(t, transcriptDir, sessionID, restoredRoot)
	want := errors.New("target shell rejected")
	var attempts int
	profile, err := plugins.NewRuntimeProfile(NewSessionShellModule(
		"test.session-shell",
		func(cwd string) (*tools.ShellManager, error) {
			if cwd != restoredRoot {
				t.Fatalf("staged constructor called for %q, want %q", cwd, restoredRoot)
			}
			attempts++
			if attempts == 1 {
				return nil, want
			}
			return tools.NewShellManager(), nil
		},
	))
	if err != nil {
		t.Fatal(err)
	}
	config := p234aEngineConfig(t, transcriptDir, "shell-module-host")
	config.CWD = hostRoot
	config.SandboxSelection, err = NewSandboxSelection(containment.ProfileWorkspaceWrite, containment.SelectionDefault, nil)
	if err != nil {
		t.Fatal(err)
	}
	config.RuntimeProfile = profile
	engine, err := OpenRestoreStagingQueryEngine(config)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	if _, err := engine.ResumeSession(t.Context(), sessionID); !errors.Is(err, want) {
		t.Fatalf("staged resume error = %v, want %v", err, want)
	}
	if got := engine.GetCWD(); got != hostRoot {
		t.Fatalf("failed restore CWD = %q, want %q", got, hostRoot)
	}
	if _, err := engine.ResumeSession(t.Context(), sessionID); err != nil {
		t.Fatalf("retry staged resume: %v", err)
	}
	if attempts != 2 || engine.GetCWD() != restoredRoot || engine.shellManager.GuestBindingDigest() != engine.ExecutionBindingMatrix().Guest().Digest() {
		t.Fatal("retry did not publish the target manager and Guest binding together")
	}
	guest := engine.ExecutionBindingMatrix().Guest()
	if guest.Availability() == containment.BindingAvailable && containment.IsContainedAdapter(guest.AdapterFamily()) {
		proof := engine.shellManager.GuestExecutionProof()
		if proof.BindingDigest != guest.Digest() || proof.PolicyDigest != guest.PolicyDigest() {
			t.Fatal("configured manager lost the target Guest execution proof")
		}
	}
	if err := engine.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
}

func TestSessionShellModuleStagedSameGuestAndSelection(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("enabled-%t", enabled), func(t *testing.T) {
			var calls int
			mod := NewSessionShellModule("test.shell", func(string) (*tools.ShellManager, error) {
				calls++
				return tools.NewShellManager(), nil
			})
			profile, err := plugins.ComposeSelectedRuntimeProfile(map[string]bool{mod.Name: enabled}, append(plugins.BuiltinRuntimeModules(), mod)...)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			root, err = canonicalExistingDirectory(root)
			if err != nil {
				t.Fatal(err)
			}
			config := p234aEngineConfig(t, t.TempDir(), "placeholder")
			config.RuntimeProfile, config.CWD = profile, root
			writeP234aRestoreSource(t, config.TranscriptDir, "same-root", root)
			eng, err := OpenRestoreStagingQueryEngine(config)
			if err != nil {
				t.Fatal(err)
			}
			defer eng.Close()
			placeholder := eng.shellManager
			if calls != 0 {
				t.Fatal("factory received the staging host")
			}
			if _, err := eng.ResumeSession(t.Context(), "same-root"); err != nil {
				t.Fatal(err)
			}
			if (calls == 1) != enabled || (eng.shellManager != placeholder) != enabled {
				t.Fatalf("enabled=%t factory calls=%d, retained placeholder=%t", enabled, calls, eng.shellManager == placeholder)
			}
			if err := eng.CommitRestoreStaging(); err != nil {
				t.Fatal(err)
			}
			if enabled && calls != 1 {
				t.Fatal("commit allocated a second manager")
			}
		})
	}
}

func TestSessionShellModuleOrdinaryRestoreReleasesOnlyCandidateOnFailure(t *testing.T) {
	host, target, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	writeP234aRestoreSource(t, transcripts, "target", target)
	var managers []*tools.ShellManager
	reject := true
	want := errors.New("target hooks rejected")
	profile, err := plugins.NewRuntimeProfile(NewSessionShellModule("test.shell", func(string) (*tools.ShellManager, error) {
		manager := tools.NewShellManager()
		managers = append(managers, manager)
		return manager, nil
	}), plugins.RuntimeModule{Name: "test.hooks", Requires: []string{"yhc.hooks"}, Configure: func(f *plugins.RuntimeFactories) error {
		f.LoadShellHooks = func(cwd string) (*hooks.ShellHookConfig, error) {
			if cwd == target && reject {
				// Make candidate disposal observable when a later admission fails.
				if _, err := managers[1].GetOrCreateAt("candidate", target); err != nil {
					return nil, err
				}
				return nil, want
			}
			return nil, nil
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	config := p234aEngineConfig(t, transcripts, "source")
	config.RuntimeProfile, config.CWD = profile, host
	eng, err := OpenQueryEngine(config)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	source := eng.shellManager
	if _, err := source.GetOrCreateAt("source", host); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.ResumeSession(t.Context(), "target"); !errors.Is(err, want) {
		t.Fatalf("resume: %v", err)
	}
	if eng.shellManager != source || len(source.ListShells()) != 1 || len(managers) != 2 || len(managers[1].ListShells()) != 0 {
		t.Fatal("failed restore lost the source shell or retained a rejected candidate")
	}
	reject = false
	if _, err := eng.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	if len(managers) != 3 || eng.shellManager != managers[2] || len(source.ListShells()) != 0 {
		t.Fatal("successful restore did not transfer ownership and stop old shells")
	}
}
