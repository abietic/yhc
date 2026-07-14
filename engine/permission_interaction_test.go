package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/permission"
)

func TestPermissionCoordinatorCanonicalProjectRegistryLifecycle(t *testing.T) {
	root := t.TempDir()
	aliasParent := t.TempDir()
	alias := filepath.Join(aliasParent, "project-alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	other := t.TempDir()
	registry := NewPermissionCoordinatorRegistry()

	first, firstIdentity := registry.acquire(root, "engine-a")
	throughAlias, aliasIdentity := registry.acquire(alias, "engine-b")
	isolated, isolatedIdentity := registry.acquire(other, "engine-c")
	if first != throughAlias {
		t.Fatal("canonical aliases did not reuse one project coordinator")
	}
	if first == isolated {
		t.Fatal("different project roots shared one coordinator")
	}
	if firstIdentity != aliasIdentity {
		t.Fatalf("alias identity mismatch: %#v != %#v", firstIdentity, aliasIdentity)
	}
	if registry.ActiveProjectCount() != 2 || first.EngineCount() != 2 {
		t.Fatalf("registry state = projects %d, engines %d", registry.ActiveProjectCount(), first.EngineCount())
	}

	registry.release(firstIdentity, "engine-a")
	if registry.ActiveProjectCount() != 2 || first.EngineCount() != 1 {
		t.Fatal("non-final engine release removed the shared project runtime")
	}
	registry.release(aliasIdentity, "engine-b")
	if _, ok := registry.CoordinatorForProject(root); ok {
		t.Fatal("final engine release retained an idle coordinator")
	}
	registry.release(isolatedIdentity, "engine-c")
	if registry.ActiveProjectCount() != 0 {
		t.Fatalf("active project count = %d, want 0", registry.ActiveProjectCount())
	}
}

func TestPermissionCoordinatorClassifierWinsUserRaceExactlyOnce(t *testing.T) {
	registry := NewPermissionCoordinatorRegistry()
	coordinator, _ := registry.acquire(t.TempDir(), "engine")
	adapterEntered := make(chan struct{})
	releaseAdapter := make(chan struct{})
	resultCh := make(chan PermissionInteractionResult, 1)
	var commitCount atomic.Int32
	var mu sync.Mutex
	var events []QueryEvent

	go func() {
		resultCh <- coordinator.request(
			context.Background(),
			"engine",
			PermissionPromptRequest{ToolName: "Bash", ToolUseID: "call-race", Input: map[string]any{"command": "go test ./..."}},
			func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
				close(adapterEntered)
				<-releaseAdapter
				return PermissionInteractionResult{Decision: PermissionAllowSession, Message: "late user approval"}
			},
			func(event QueryEvent) {
				mu.Lock()
				events = append(events, event)
				mu.Unlock()
			},
			func(result PermissionInteractionResult) PermissionInteractionResult {
				commitCount.Add(1)
				return result
			},
		)
	}()
	<-adapterEntered
	if !coordinator.resolve("engine", "call-race", PermissionInteractionResult{
		Decision: PermissionAllowOnce,
		Message:  "classifier approved",
	}, "classifier") {
		t.Fatal("classifier did not claim pending request")
	}
	result := <-resultCh
	close(releaseAdapter)
	if result.Decision != PermissionAllowOnce || result.Message != "classifier approved" {
		t.Fatalf("winner result = %#v", result)
	}
	if commitCount.Load() != 1 {
		t.Fatalf("commit count = %d, want 1", commitCount.Load())
	}
	if coordinator.PendingCount() != 0 {
		t.Fatalf("pending count = %d, want 0", coordinator.PendingCount())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 || events[0].Type != EventPermissionRequest || events[1].Type != EventPermissionResolved {
		t.Fatalf("event order = %#v", events)
	}
	if events[1].PermissionResolved.Decision != string(PermissionAllowOnce) || events[1].PermissionResolved.Reason != "classifier" {
		t.Fatalf("terminal event = %#v", events[1].PermissionResolved)
	}
}

func TestPermissionCoordinatorCancellationBeatsLateAdapter(t *testing.T) {
	registry := NewPermissionCoordinatorRegistry()
	coordinator, _ := registry.acquire(t.TempDir(), "engine")
	ctx, cancel := context.WithCancel(context.Background())
	adapterEntered := make(chan struct{})
	releaseAdapter := make(chan struct{})
	resultCh := make(chan PermissionInteractionResult, 1)
	var persisted atomic.Int32
	var eventsMu sync.Mutex
	var events []QueryEvent

	go func() {
		resultCh <- coordinator.request(ctx, "engine", PermissionPromptRequest{
			ToolName: "Bash", ToolUseID: "call-cancel", Input: map[string]any{"command": "go test ./..."},
		}, func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
			close(adapterEntered)
			<-releaseAdapter
			return PermissionInteractionResult{Decision: PermissionAllowAlways}
		}, func(event QueryEvent) {
			eventsMu.Lock()
			events = append(events, event)
			eventsMu.Unlock()
		}, func(result PermissionInteractionResult) PermissionInteractionResult {
			if result.Decision == PermissionAllowAlways {
				persisted.Add(1)
			}
			return result
		})
	}()
	<-adapterEntered
	cancel()
	result := <-resultCh
	close(releaseAdapter)
	if result.Decision != PermissionCancelled {
		t.Fatalf("result = %#v, want cancelled", result)
	}
	if persisted.Load() != 0 {
		t.Fatalf("late adapter persisted %d grant(s)", persisted.Load())
	}
	if coordinator.resolve("engine", "call-cancel", PermissionInteractionResult{Decision: PermissionAllowOnce}, "late") {
		t.Fatal("late response reclaimed a terminal request")
	}
	eventsMu.Lock()
	defer eventsMu.Unlock()
	if len(events) != 2 || events[1].PermissionResolved.Decision != string(PermissionCancelled) {
		t.Fatalf("events = %#v", events)
	}
}

func TestPermissionCoordinatorFinalEngineReleaseSettlesBeforeRegistryRemoval(t *testing.T) {
	root := t.TempDir()
	registry := NewPermissionCoordinatorRegistry()
	coordinator, identity := registry.acquire(root, "engine")
	adapterEntered := make(chan struct{})
	adapterCancelled := make(chan struct{})
	resultCh := make(chan PermissionInteractionResult, 1)
	var orderMu sync.Mutex
	var order []string

	go func() {
		resultCh <- coordinator.request(context.Background(), "engine", PermissionPromptRequest{
			ToolName: "Bash", ToolUseID: "call-shutdown",
		}, func(ctx context.Context, _ PermissionPromptRequest) PermissionInteractionResult {
			close(adapterEntered)
			<-ctx.Done()
			close(adapterCancelled)
			return PermissionInteractionResult{Decision: PermissionCancelled}
		}, func(event QueryEvent) {
			orderMu.Lock()
			order = append(order, string(event.Type))
			orderMu.Unlock()
		}, nil)
	}()
	<-adapterEntered
	registry.release(identity, "engine")
	result := <-resultCh
	<-adapterCancelled
	if result.Decision != PermissionCancelled {
		t.Fatalf("shutdown result = %#v", result)
	}
	if _, ok := registry.CoordinatorForProject(root); ok {
		t.Fatal("registry entry remained after terminal settlement")
	}
	orderMu.Lock()
	defer orderMu.Unlock()
	if len(order) != 2 || order[0] != string(EventPermissionRequest) || order[1] != string(EventPermissionResolved) {
		t.Fatalf("shutdown order = %#v", order)
	}
}

func TestQueryEngineStructuredSessionApprovalAndEvents(t *testing.T) {
	root := t.TempDir()
	var received PermissionPromptRequest
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID: "session", ThreadID: "thread", CWD: root,
		PermissionPrompt: func(ctx context.Context, request PermissionPromptRequest) PermissionInteractionResult {
			received = request
			ReportPermissionPromptRequested(ctx, request.ToolName, request.Input, "duplicate")
			ReportPermissionPromptResolved(ctx, true, "duplicate")
			return PermissionInteractionResult{Decision: PermissionAllowSession, Message: "approved for session"}
		},
	})
	t.Cleanup(eng.Close)
	var events []QueryEvent
	outcome := executeToolCall(context.Background(), QueryParams{
		CanUseTool: eng.wrappedCanUseTool,
		ToolExecutor: func(context.Context, string, string) (string, error) {
			return "ok", nil
		},
	}, nil, &ToolUseContext{SessionID: "session", ThreadID: "thread"}, &schema.ToolCall{
		ID: "call-session", Type: "function",
		Function: schema.FunctionCall{Name: "Bash", Arguments: `{"command":"go test ./..."}`},
	}, func(event QueryEvent) {
		if event.Type == EventPermissionRequest || event.Type == EventPermissionResolved {
			events = append(events, event)
		}
	})
	if outcome == nil || outcome.Result == nil || outcome.Result.Content != "ok" {
		t.Fatalf("tool outcome = %#v", outcome)
	}
	if len(events) != 2 {
		t.Fatalf("permission events = %#v", events)
	}
	if events[1].PermissionResolved.Decision != string(PermissionAllowSession) {
		t.Fatalf("resolved decision = %#v", events[1].PermissionResolved)
	}
	if received.RootSessionID != "session" || received.SessionID != "session" || received.ThreadID != "thread" ||
		received.ProjectIdentity.Root != ResolvePermissionProjectIdentity(root).Root {
		t.Fatalf("request ownership metadata = %#v", received)
	}
	command, path, fingerprint := permissionInvocation(root, "Bash", map[string]any{"command": "go test ./..."})
	if !eng.approvalTracker.IsApprovedInvocationForRootSession("Bash", command, path, fingerprint, "session") {
		t.Fatal("session decision was not committed before tool execution")
	}
}

func TestPermissionSessionGrantDoesNotCoalesceAnotherPendingRequest(t *testing.T) {
	root := t.TempDir()
	registry := NewPermissionCoordinatorRegistry()
	firstRelease := make(chan PermissionInteractionResult, 1)
	secondRelease := make(chan PermissionInteractionResult, 1)
	firstEntered := make(chan struct{})
	secondEntered := make(chan struct{})
	first := NewQueryEngine(QueryEngineConfig{
		SessionID: "root-a", CWD: root, PermissionRegistry: registry,
		PermissionPrompt: blockingPermissionPrompt(firstEntered, firstRelease),
	})
	second := NewQueryEngine(QueryEngineConfig{
		SessionID: "root-b", CWD: root, PermissionRegistry: registry,
		PermissionPrompt: blockingPermissionPrompt(secondEntered, secondRelease),
	})
	t.Cleanup(first.Close)
	t.Cleanup(second.Close)
	coordinator, ok := registry.CoordinatorForProject(root)
	if !ok {
		t.Fatal("shared project coordinator missing")
	}

	firstResult := make(chan bool, 1)
	secondResult := make(chan bool, 1)
	go func() {
		ctx := withPermissionPromptEmitter(withToolUseID(context.Background(), "call-a"), func(QueryEvent) {})
		allowed, _ := first.wrappedCanUseTool(ctx, "Bash", map[string]any{"command": "go test ./..."}, nil)
		firstResult <- allowed
	}()
	go func() {
		ctx := withPermissionPromptEmitter(withToolUseID(context.Background(), "call-b"), func(QueryEvent) {})
		allowed, _ := second.wrappedCanUseTool(ctx, "Bash", map[string]any{"command": "go test ./..."}, nil)
		secondResult <- allowed
	}()
	<-firstEntered
	<-secondEntered
	if coordinator.PendingCount() != 2 {
		t.Fatalf("pending count = %d, want 2", coordinator.PendingCount())
	}
	firstRelease <- PermissionInteractionResult{Decision: PermissionAllowSession}
	if !<-firstResult {
		t.Fatal("source session grant did not allow its request")
	}
	if coordinator.PendingCount() != 1 {
		t.Fatalf("P9.2A coalesced another request; pending = %d", coordinator.PendingCount())
	}
	select {
	case result := <-secondResult:
		t.Fatalf("second request resolved before its own decision: %v", result)
	default:
	}
	secondRelease <- PermissionInteractionResult{Decision: PermissionDeny}
	if <-secondResult {
		t.Fatal("second request unexpectedly allowed")
	}
}

func TestRootAndChildShareSessionApprovalWithoutSharingOtherRoots(t *testing.T) {
	root := t.TempDir()
	registry := NewPermissionCoordinatorRegistry()
	approvals := permission.NewApprovalTracker()
	promptCalls := atomic.Int32{}
	prompt := func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
		promptCalls.Add(1)
		return PermissionInteractionResult{Decision: PermissionAllowSession}
	}
	rootEngine := NewQueryEngine(QueryEngineConfig{
		SessionID: "root", RootSessionID: "root", CWD: root,
		PermissionRegistry: registry, ApprovalTracker: approvals, PermissionPrompt: prompt,
	})
	childEngine := NewQueryEngine(QueryEngineConfig{
		SessionID: "child", RootSessionID: "root", CWD: root,
		PermissionRegistry: registry, ApprovalTracker: approvals,
		PermissionPrompt: func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
			t.Fatal("shared lineage should use the committed session approval")
			return PermissionInteractionResult{Decision: PermissionDeny}
		},
	})
	otherRoot := NewQueryEngine(QueryEngineConfig{
		SessionID: "other", RootSessionID: "other", CWD: root,
		PermissionRegistry: registry, ApprovalTracker: approvals,
		PermissionPrompt: func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
			promptCalls.Add(1)
			return PermissionInteractionResult{Decision: PermissionDeny}
		},
	})
	t.Cleanup(rootEngine.Close)
	t.Cleanup(childEngine.Close)
	t.Cleanup(otherRoot.Close)

	input := map[string]any{"command": "go test ./..."}
	rootCtx := withToolUseID(context.Background(), "root-call")
	if allowed, _ := rootEngine.wrappedCanUseTool(rootCtx, "Bash", input, nil); !allowed {
		t.Fatal("root session approval failed")
	}
	if allowed, _ := childEngine.wrappedCanUseTool(withToolUseID(context.Background(), "child-call"), "Bash", input, nil); !allowed {
		t.Fatal("child did not inherit root-lineage session approval")
	}
	if allowed, _ := otherRoot.wrappedCanUseTool(withToolUseID(context.Background(), "other-call"), "Bash", input, nil); allowed {
		t.Fatal("session approval crossed into another root session")
	}
	if promptCalls.Load() != 2 {
		t.Fatalf("prompt calls = %d, want root plus other root", promptCalls.Load())
	}
}

func TestConcurrentProjectAlwaysGrantsPersistWithoutLostUpdate(t *testing.T) {
	root := t.TempDir()
	var ready sync.WaitGroup
	ready.Add(2)
	release := make(chan struct{})
	prompt := func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
		ready.Done()
		<-release
		return PermissionInteractionResult{Decision: PermissionAllowAlways}
	}
	first := NewQueryEngine(QueryEngineConfig{
		SessionID: "first", CWD: root, PermissionPrompt: prompt,
	})
	second := NewQueryEngine(QueryEngineConfig{
		SessionID: "second", CWD: root, PermissionPrompt: prompt,
	})
	t.Cleanup(first.Close)
	t.Cleanup(second.Close)
	if first.permissionRegistry != second.permissionRegistry || first.permissionCoordinator != second.permissionCoordinator {
		t.Fatal("default same-project engines did not share the process-local coordinator")
	}

	type grantCall struct {
		engine  *QueryEngine
		callID  string
		command string
	}
	results := make(chan bool, 2)
	for _, call := range []grantCall{
		{engine: first, callID: "always-echo", command: "echo approved"},
		{engine: second, callID: "always-printf", command: "printf approved"},
	} {
		go func(call grantCall) {
			ctx := withToolUseID(context.Background(), call.callID)
			allowed, _ := call.engine.wrappedCanUseTool(ctx, "Bash", map[string]any{"command": call.command}, nil)
			results <- allowed
		}(call)
	}
	ready.Wait()
	close(release)
	firstAllowed := <-results
	secondAllowed := <-results
	if !firstAllowed || !secondAllowed {
		t.Fatal("concurrent always grant was downgraded")
	}

	settings, err := os.ReadFile(filepath.Join(root, ".claude", "settings.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{`"Bash(echo *)"`, `"Bash(printf *)"`} {
		if !strings.Contains(string(settings), rule) {
			t.Fatalf("persisted settings missing %s: %s", rule, settings)
		}
	}
}

func blockingPermissionPrompt(entered chan<- struct{}, decisions <-chan PermissionInteractionResult) PermissionPromptFn {
	return func(ctx context.Context, _ PermissionPromptRequest) PermissionInteractionResult {
		entered <- struct{}{}
		select {
		case decision := <-decisions:
			return decision
		case <-ctx.Done():
			return PermissionInteractionResult{Decision: PermissionCancelled}
		}
	}
}
