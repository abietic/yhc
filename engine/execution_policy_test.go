package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/containment"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/tools"
)

func TestP420EngineBindsOneDisabledPolicyToProcessOwners(t *testing.T) {
	cwd := t.TempDir()
	policy := ResolveDisabledExecutionPolicy(cwd, commands.EntrypointHeadless)
	hookExecutor := hooks.NewExecutor()
	shellManager := tools.NewShellManager()
	mcpManager := tools.NewMCPToolManager()
	engine := NewQueryEngine(QueryEngineConfig{
		SessionID:         "p42-root",
		CWD:               cwd,
		CommandEntrypoint: commands.EntrypointHeadless,
		ExecutionPolicy:   policy,
		HookExecutor:      hookExecutor,
		ShellManager:      shellManager,
		MCPManager:        mcpManager,
	})
	defer engine.Close()

	digest := policy.Digest()
	if digest == "" || engine.ExecutionPolicySnapshot().Digest() != digest {
		t.Fatalf("engine execution policy = %q, want %q", engine.ExecutionPolicySnapshot().Digest(), digest)
	}
	if shellManager.ExecutionPolicyDigest() != digest ||
		hookExecutor.ExecutionPolicyDigest() != digest ||
		mcpManager.ExecutionPolicyDigest() != digest {
		t.Fatalf(
			"owner digests shell=%q hook=%q mcp=%q, want %q",
			shellManager.ExecutionPolicyDigest(),
			hookExecutor.ExecutionPolicyDigest(),
			mcpManager.ExecutionPolicyDigest(),
			digest,
		)
	}
	if err := shellManager.BindExecutionPolicy(nil); err == nil {
		t.Fatal("shell manager accepted nil policy replacement")
	}
	if err := hookExecutor.BindExecutionPolicy(nil); err == nil {
		t.Fatal("hook executor accepted nil policy replacement")
	}
	if err := mcpManager.BindExecutionPolicy(nil); err == nil {
		t.Fatal("MCP manager accepted nil policy replacement")
	}
	diagnostic := policy.Diagnostic()
	if diagnostic.Profile != containment.ProfileDangerFullAccess ||
		diagnostic.State != containment.StateDisabled {
		t.Fatalf("compatibility diagnostic = %#v", diagnostic)
	}
}

func TestP420PermissionModesAndExactGrantDoNotChangePolicy(t *testing.T) {
	cwd := t.TempDir()
	policy := ResolveDisabledExecutionPolicy(cwd, commands.EntrypointHeadless)
	modes := []permission.Mode{
		permission.ModeDefault,
		permission.ModePlan,
		permission.ModeAcceptEdits,
		permission.ModeAuto,
		permission.ModeBypassPermissions,
	}
	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			approvals := permission.NewApprovalTracker()
			approvals.Approve(permission.ApprovalKey{
				ToolName: "Bash", CommandPattern: "printf ok", ExactCommand: true,
			}, "user", true)
			engine := NewQueryEngine(QueryEngineConfig{
				SessionID:         "p42-" + string(mode),
				CWD:               cwd,
				CommandEntrypoint: commands.EntrypointHeadless,
				ExecutionPolicy:   policy,
				PermissionMode:    mode,
				ApprovalTracker:   approvals,
			})
			defer engine.Close()
			if got := engine.ExecutionPolicySnapshot().Digest(); got != policy.Digest() {
				t.Fatalf("policy changed under mode/grant: %q != %q", got, policy.Digest())
			}
		})
	}
}

func TestP420EntrypointsAndConcurrentChildDerivation(t *testing.T) {
	cwd := t.TempDir()
	entrypoints := []commands.Entrypoint{
		commands.EntrypointTUI,
		commands.EntrypointPlain,
		commands.EntrypointHeadless,
		commands.EntrypointHeadlessGoal,
		commands.EntrypointACP,
	}
	seen := make(map[string]struct{}, len(entrypoints))
	for _, entrypoint := range entrypoints {
		policy := ResolveDisabledExecutionPolicy(cwd, entrypoint)
		if policy.Diagnostic().State != containment.StateDisabled {
			t.Fatalf("%s state = %q", entrypoint, policy.Diagnostic().State)
		}
		seen[policy.Digest()] = struct{}{}
	}
	if len(seen) != len(entrypoints) {
		t.Fatalf("entrypoint identities collapsed: %d digests for %d roots", len(seen), len(entrypoints))
	}

	parent := ResolveDisabledExecutionPolicy(cwd, commands.EntrypointHeadless)
	executor := &SubAgentExecutor{CWD: cwd, ExecutionPolicy: parent}
	const workers = 32
	digests := make(chan string, workers)
	errs := make(chan error, workers)
	var wait sync.WaitGroup
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			child, err := executor.childExecutionPolicy(context.Background(), cwd, "child-a")
			if err != nil {
				errs <- err
				return
			}
			digests <- child.Digest()
		}()
	}
	wait.Wait()
	close(errs)
	close(digests)
	for err := range errs {
		t.Fatal(err)
	}
	var want string
	for digest := range digests {
		if want == "" {
			want = digest
		}
		if digest != want {
			t.Fatalf("concurrent child digest = %q, want %q", digest, want)
		}
	}
	child, err := executor.childExecutionPolicy(context.Background(), cwd, "child-a")
	if err != nil {
		t.Fatal(err)
	}
	spec := child.Spec()
	if spec.Entrypoint != containment.EntrypointChildAgent ||
		spec.Lineage.ParentDigest != parent.Digest() ||
		spec.Lineage.ChildID == "" {
		t.Fatalf("child lineage = %#v", spec.Lineage)
	}
}

func TestP420ChildPolicyRequiresExplicitParentAuthority(t *testing.T) {
	cwd := t.TempDir()
	missingParent := &SubAgentExecutor{CWD: cwd}
	if _, err := missingParent.childExecutionPolicy(
		context.Background(),
		cwd,
		"missing-parent",
	); err == nil {
		t.Fatal("child execution synthesized authority without a parent policy")
	}

	constructed := NewSubAgentExecutor(nil, nil, cwd)
	child, err := constructed.childExecutionPolicy(
		context.Background(),
		cwd,
		"constructor-child",
	)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := child.Spec().Lineage.ParentDigest, constructed.ExecutionPolicy.Digest(); got != want {
		t.Fatalf("constructor child parent digest = %q, want %q", got, want)
	}
}

func TestP420ChildReusesOnlyItsParentBoundMCPManager(t *testing.T) {
	rootCWD := t.TempDir()
	childCWD := t.TempDir()
	manager := tools.NewMCPToolManager()
	root := NewQueryEngine(QueryEngineConfig{
		CWD:               rootCWD,
		CommandEntrypoint: commands.EntrypointHeadless,
		ExecutionPolicy:   ResolveDisabledExecutionPolicy(rootCWD, commands.EntrypointHeadless),
		MCPManager:        manager,
	})
	defer root.Close()

	childPolicy, err := root.ExecutionPolicySnapshot().DeriveExactChildFor(childCWD, "child-mcp")
	if err != nil {
		t.Fatal(err)
	}
	child := NewQueryEngine(QueryEngineConfig{
		CWD:             childCWD,
		ExecutionPolicy: childPolicy,
		MCPManager:      manager,
	})
	defer child.Close()
	if got, want := manager.ExecutionPolicyDigest(), root.ExecutionPolicySnapshot().Digest(); got != want {
		t.Fatalf("shared parent manager digest = %q, want %q", got, want)
	}

	t.Run("unrelated root fails closed", func(t *testing.T) {
		unrelated := tools.NewMCPToolManager()
		unrelatedPolicy := ResolveDisabledExecutionPolicy(rootCWD, commands.EntrypointACP)
		if err := unrelated.BindExecutionPolicy(unrelatedPolicy); err != nil {
			t.Fatal(err)
		}
		defer func() {
			recovered := recover()
			if recovered == nil || !strings.Contains(fmt.Sprint(recovered), "MCP execution policy replacement rejected") {
				t.Fatalf("unrelated manager construction panic = %v", recovered)
			}
		}()
		_ = NewQueryEngine(QueryEngineConfig{
			CWD:             childCWD,
			ExecutionPolicy: childPolicy,
			MCPManager:      unrelated,
		})
	})
}
