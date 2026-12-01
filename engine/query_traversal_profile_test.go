package engine

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/cloudwego/eino/compose"
)

func TestProjectGraphTraversalProfileCompilesProductionGraph(t *testing.T) {
	t.Parallel()

	var compiled atomic.Int32
	var maxSteps atomic.Int64
	profile, err := plugins.NewRuntimeProfile(plugins.NewTraversalModule(
		"test.bounded-graph",
		func(compile plugins.CompileTraversal) (plugins.Traversal, error) {
			compiled.Add(1)
			maxSteps.Store(256)
			return compile(256)
		},
	))
	if err != nil {
		t.Fatalf("compose traversal profile: %v", err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Query: "test.bounded-graph"})
	if err != nil {
		t.Fatalf("select traversal core: %v", err)
	}

	kernel, err := projectGraphQueryKernelForProfile(context.Background(), profile)
	if err != nil {
		t.Fatalf("select traversal: %v", err)
	}
	if kernel == nil || kernel.traversal == nil {
		t.Fatal("configured traversal did not build a production kernel")
	}
	if got := compiled.Load(); got != 1 {
		t.Fatalf("provider compilation count = %d, want 1", got)
	}
	if got := maxSteps.Load(); got != 256 {
		t.Fatalf("provider max steps = %d, want 256", got)
	}
}

func TestProjectGraphTraversalProfilePropagatesCompileFailure(t *testing.T) {
	t.Parallel()

	sentinel := errors.New("bounded graph unavailable")
	profile, err := plugins.NewRuntimeProfile(plugins.NewTraversalModule(
		"test.failed-graph",
		func(plugins.CompileTraversal) (plugins.Traversal, error) {
			return nil, sentinel
		},
	))
	if err != nil {
		t.Fatalf("compose traversal profile: %v", err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Query: "test.failed-graph"})
	if err != nil {
		t.Fatalf("select traversal core: %v", err)
	}

	terminal := Query(context.Background(), QueryParams{RuntimeProfile: profile}, nil)
	if !errors.Is(terminal.Err, sentinel) {
		t.Fatalf("direct Query traversal error = %v, want sentinel", terminal.Err)
	}
	if terminal.Reason != TerminalModelError {
		t.Fatalf("direct Query terminal reason = %q, want %q", terminal.Reason, TerminalModelError)
	}
}

func TestQueryUsesTraversalProfile(t *testing.T) {
	t.Parallel()

	var invoked atomic.Int32
	profile, err := plugins.NewRuntimeProfile(plugins.NewTraversalModule(
		"test.direct-query-graph",
		func(compile plugins.CompileTraversal) (plugins.Traversal, error) {
			delegate, err := compile(0)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context, input plugins.TraversalInput, options ...compose.Option) error {
				invoked.Add(1)
				return delegate(ctx, input, options...)
			}, nil
		},
	))
	if err != nil {
		t.Fatalf("compose traversal profile: %v", err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Query: "test.direct-query-graph"})
	if err != nil {
		t.Fatalf("select traversal core: %v", err)
	}

	_ = Query(context.Background(), QueryParams{RuntimeProfile: profile}, nil)
	if got := invoked.Load(); got != 1 {
		t.Fatalf("direct Query traversal invocations = %d, want 1", got)
	}
}

func TestBoundedTraversalProfileEnforcesComposeStepLimit(t *testing.T) {
	t.Parallel()

	profile, err := plugins.NewRuntimeProfile(plugins.NewTraversalModule(
		"test.one-step-graph",
		func(compile plugins.CompileTraversal) (plugins.Traversal, error) {
			return compile(1)
		},
	))
	if err != nil {
		t.Fatalf("compose traversal profile: %v", err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Query: "test.one-step-graph"})
	if err != nil {
		t.Fatalf("select traversal core: %v", err)
	}

	terminal := Query(context.Background(), QueryParams{RuntimeProfile: profile}, nil)
	if terminal.Err == nil || !strings.Contains(strings.ToLower(terminal.Err.Error()), "step") {
		t.Fatalf("bounded Query error = %v, want compose step-limit error", terminal.Err)
	}
}

func TestQueryEngineTraversalProfileCompilesOnceAfterTurnAdmission(t *testing.T) {
	t.Parallel()

	var compiled atomic.Int32
	profile, err := plugins.NewRuntimeProfile(plugins.NewTraversalModule(
		"test.once-graph",
		func(compile plugins.CompileTraversal) (plugins.Traversal, error) {
			compiled.Add(1)
			return compile(0)
		},
	))
	if err != nil {
		t.Fatalf("compose traversal profile: %v", err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Query: "test.once-graph"})
	if err != nil {
		t.Fatalf("select traversal core: %v", err)
	}

	engine := &QueryEngine{
		config: QueryEngineConfig{RuntimeProfile: profile},
		queryKernelSelection: sessionQueryKernelSelection{
			kind:    queryKernelProjectGraph,
			version: queryKernelVersionProjectGraph,
			stage:   queryKernelStageFull,
		},
	}
	for range 2 {
		kernel, err := engine.queryKernelForTurn(context.Background())
		if err != nil {
			t.Fatalf("select turn kernel: %v", err)
		}
		if kernel == nil {
			t.Fatal("turn kernel is nil")
		}
	}
	if got := compiled.Load(); got != 1 {
		t.Fatalf("provider compilation count = %d, want 1", got)
	}
}
