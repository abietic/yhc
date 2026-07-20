package engine

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

func TestCommandExecutorDispatchesAndAppliesExactlyOnce(t *testing.T) {
	root := t.TempDir()
	additional := filepath.Join(root, "additional")
	var dispatches atomic.Int32
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-owner-once",
		CWD:               root,
		TranscriptDir:     filepath.Join(root, "transcripts"),
		CommandEntrypoint: commands.EntrypointHeadless,
	})
	t.Cleanup(eng.Close)
	if err := eng.GetCommandRegistry().Register(&commands.Command{
		Name:           "counted-add-dir",
		Kind:           commands.CommandKindRuntimeMutation,
		Entrypoints:    commands.EntrypointsHeadless,
		SideEffect:     commands.SideEffectProcessLocal,
		ResultKind:     commands.ResultKindAction,
		ExecutionOwner: commands.ExecutionOwnerEngine,
		Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
			dispatches.Add(1)
			return &commands.CommandResult{
				Output: "directory added",
				Action: commands.ActionAddDir,
				Data:   map[string]any{"path": additional},
			}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	events := drainRuntimeEvents(t, eng, "/counted-add-dir")
	assertSingleCommandResultThenTerminal(t, events, CommandResultSucceeded)
	if got := dispatches.Load(); got != 1 {
		t.Fatalf("command dispatches = %d, want 1", got)
	}
	dirs := eng.GetWorkingDirectories()
	if len(dirs) != 2 || dirs[1] != additional {
		t.Fatalf("working directories = %#v", dirs)
	}
}

func TestCommandExecutorRejectsInvalidTypedPayloadBeforeMutation(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-invalid-payload",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		Model:             "model-before",
		CommandEntrypoint: commands.EntrypointHeadless,
	})
	t.Cleanup(eng.Close)
	if err := eng.GetCommandRegistry().Register(&commands.Command{
		Name:           "bad-model-payload",
		Kind:           commands.CommandKindRuntimeMutation,
		Entrypoints:    commands.EntrypointsHeadless,
		SideEffect:     commands.SideEffectProcessLocal,
		ResultKind:     commands.ResultKindAction,
		ExecutionOwner: commands.ExecutionOwnerEngine,
		Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
			return &commands.CommandResult{
				Action: commands.ActionChangeModel,
				Data:   map[string]any{"model": 42},
			}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	events := drainRuntimeEvents(t, eng, "/bad-model-payload")
	result := assertSingleCommandResultThenTerminal(t, events, CommandResultFailed)
	if !strings.Contains(result.Error, `"model" must be a string`) {
		t.Fatalf("typed payload error = %q", result.Error)
	}
	if got := eng.GetModelName(); got != "model-before" {
		t.Fatalf("model mutated after invalid payload: %q", got)
	}
}

func TestCommandExecutorRejectsEntrypointOwnerBeforeDispatch(t *testing.T) {
	var dispatches atomic.Int32
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-entrypoint-owner",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		CommandEntrypoint: commands.EntrypointHeadless,
	})
	t.Cleanup(eng.Close)
	if err := eng.GetCommandRegistry().Register(&commands.Command{
		Name:           "entrypoint-side-effect",
		Kind:           commands.CommandKindUIAction,
		Entrypoints:    commands.EntrypointsHeadless,
		SideEffect:     commands.SideEffectProcessLocal,
		ResultKind:     commands.ResultKindUI,
		ExecutionOwner: commands.ExecutionOwnerEntrypoint,
		Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
			dispatches.Add(1)
			return &commands.CommandResult{Output: "should not execute"}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	events := drainRuntimeEvents(t, eng, "/entrypoint-side-effect")
	assertSingleCommandResultThenTerminal(t, events, CommandResultUnsupported)
	if got := dispatches.Load(); got != 0 {
		t.Fatalf("entrypoint-owned handler dispatches = %d, want 0", got)
	}
}

func TestCommandExecutorRejectsHiddenEntrypointOwnerBeforeDispatch(t *testing.T) {
	var dispatches atomic.Int32
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-hidden-entrypoint-owner",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		CommandEntrypoint: commands.EntrypointHeadless,
	})
	t.Cleanup(eng.Close)
	if err := eng.GetCommandRegistry().Register(&commands.Command{
		Name:           "hidden-entrypoint-side-effect",
		Kind:           commands.CommandKindUIAction,
		Entrypoints:    commands.EntrypointsHeadless,
		Availability:   commands.AvailabilityHidden,
		SideEffect:     commands.SideEffectProcessLocal,
		ResultKind:     commands.ResultKindUI,
		ExecutionOwner: commands.ExecutionOwnerEntrypoint,
		Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
			dispatches.Add(1)
			return &commands.CommandResult{Output: "should not execute"}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	events := drainRuntimeEvents(t, eng, "/hidden-entrypoint-side-effect")
	assertSingleCommandResultThenTerminal(t, events, CommandResultUnsupported)
	if got := dispatches.Load(); got != 0 {
		t.Fatalf("hidden entrypoint-owned handler dispatches = %d, want 0", got)
	}
}

func TestCommandExecutorPlanModeReturnsTypedFollowUp(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-plan",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		PermissionMode:    permission.ModeDefault,
		CommandEntrypoint: commands.EntrypointPlain,
	})
	t.Cleanup(eng.Close)

	events := drainRuntimeEvents(t, eng, "/plan design the migration")
	if len(events) != 3 ||
		events[0].Type != EventPlanStateTransition ||
		events[1].Type != EventCommandResult ||
		events[2].Type != EventTerminal {
		t.Fatalf("plan command event order = %#v", events)
	}
	result := events[1].CommandResult
	if result == nil || result.Status != CommandResultSucceeded {
		t.Fatalf("plan command result = %#v", result)
	}
	if result.Action != commands.ActionPlanMode ||
		result.FollowUpPrompt != "design the migration" {
		t.Fatalf("plan result = %#v", result)
	}
	if got := eng.PermissionMode(); got != permission.ModePlan {
		t.Fatalf("permission mode = %q, want plan", got)
	}
	for index, event := range events {
		if event.Sequence != uint64(index+1) {
			t.Fatalf("plan command sequence[%d] = %d, want %d", index, event.Sequence, index+1)
		}
	}
	replayed := NewRuntimeStateStore()
	if err := replayed.Replay(events); err != nil {
		t.Fatalf("replay plan command events: %v", err)
	}
	thread, ok := replayed.ThreadSnapshot("command-plan")
	if !ok || thread.Plan == nil ||
		thread.Plan.Phase != PlanPhaseActive ||
		thread.Plan.PermissionMode != string(permission.ModePlan) ||
		thread.Plan.Sequence != 1 ||
		thread.LastSequence != 3 {
		t.Fatalf("replayed plan command thread = %#v, ok=%v", thread, ok)
	}
}

func TestCommandTurnAdmissionRejectsConcurrentMutationsWithoutSequenceGap(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-concurrent-admission",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		PermissionMode:    permission.ModeDefault,
		CommandEntrypoint: commands.EntrypointPlain,
		ChatModel: &p170BlockingModel{
			started: started,
			release: release,
		},
	})
	t.Cleanup(eng.Close)
	eng.SetResumedMessages([]*schema.Message{
		{Role: schema.User, Content: "preserve this message"},
	})

	modelEvents, _ := eng.SubmitMessage(context.Background(), "block the turn")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("model turn did not reach the blocking model")
	}
	beforeSequence := eng.runtimeState.LastSequence("command-concurrent-admission")

	for _, input := range []string{"/clear", "/plan concurrent change"} {
		events := drainRuntimeEvents(t, eng, input)
		result := assertSingleCommandResultThenTerminal(
			t,
			events,
			CommandResultFailed,
		)
		if !strings.Contains(result.Error, ErrPlanTransitionInFlight.Error()) {
			t.Fatalf("%s admission error = %q", input, result.Error)
		}
		for _, event := range events {
			if event.Sequence != 0 || event.TurnID != "" {
				t.Fatalf("%s unadmitted event gained runtime identity: %#v", input, event)
			}
		}
	}
	if got := eng.runtimeState.LastSequence("command-concurrent-admission"); got != beforeSequence {
		t.Fatalf("unadmitted commands advanced sequence from %d to %d", beforeSequence, got)
	}
	if got := eng.GetMessages(); len(got) != 1 ||
		got[0].Content != "preserve this message" {
		t.Fatalf("concurrent clear mutated messages: %#v", got)
	}
	if got := eng.PermissionMode(); got != permission.ModeDefault {
		t.Fatalf("concurrent plan mutated permission mode to %q", got)
	}
	if err := eng.RuntimeStateError(); err != nil {
		t.Fatalf("unadmitted command reached runtime reducer: %v", err)
	}

	close(release)
	var accepted []QueryEvent
	for event := range modelEvents {
		accepted = append(accepted, event)
	}
	for index, event := range accepted {
		want := uint64(index + 1)
		if index > 0 {
			want = accepted[index-1].Sequence + 1
		}
		if event.Sequence != want {
			t.Fatalf(
				"accepted model sequence[%d] = %d, want %d",
				index,
				event.Sequence,
				want,
			)
		}
	}
	if err := eng.RuntimeStateError(); err != nil {
		t.Fatalf("runtime reducer rejected accepted model turn: %v", err)
	}
}

func TestCommandTerminalReleasesAdmissionBeforeFollowUp(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-terminal-boundary",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		CommandEntrypoint: commands.EntrypointPlain,
	})
	t.Cleanup(eng.Close)

	firstStream, _ := eng.SubmitMessage(context.Background(), "/clear")
	var firstEvents []QueryEvent
	var followUpStream <-chan QueryEvent
	for event := range firstStream {
		firstEvents = append(firstEvents, event)
		if event.Type == EventTerminal {
			followUpStream, _ = eng.SubmitMessage(
				context.Background(),
				"/clear",
			)
		}
	}
	if followUpStream == nil {
		t.Fatal("first command did not publish terminal")
	}
	var followUpEvents []QueryEvent
	for event := range followUpStream {
		followUpEvents = append(followUpEvents, event)
	}
	assertSingleCommandResultThenTerminal(
		t,
		firstEvents,
		CommandResultSucceeded,
	)
	assertSingleCommandResultThenTerminal(
		t,
		followUpEvents,
		CommandResultSucceeded,
	)
	if followUpEvents[0].Sequence != firstEvents[1].Sequence+1 ||
		followUpEvents[0].TurnID == "" {
		t.Fatalf(
			"terminal follow-up was not admitted contiguously: first=%#v follow-up=%#v",
			firstEvents,
			followUpEvents,
		)
	}
}

func TestCommandExecutorForkCreatesAndSwitchesOnce(t *testing.T) {
	root := t.TempDir()
	transcriptDir := filepath.Join(root, "transcripts")
	sourceID := "11111111-1111-4111-8111-111111111111"
	messages := []*schema.Message{
		{Role: schema.User, Content: "source question"},
		{Role: schema.Assistant, Content: "source answer"},
	}
	recorder := transcript.NewRecorder(sourceID, transcriptDir)
	if err := recorder.ReplaceWithReplacements(messages, nil); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Flush(); err != nil {
		t.Fatal(err)
	}
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         sourceID,
		CWD:               root,
		TranscriptDir:     transcriptDir,
		CommandEntrypoint: commands.EntrypointPlain,
	})
	t.Cleanup(eng.Close)
	eng.SetResumedMessages(messages)

	events := drainRuntimeEvents(t, eng, "/fork one-owner")
	result := commandResultFromEvents(t, events)
	if result.Status != CommandResultSucceeded || result.Action != commands.ActionFork {
		t.Fatalf("fork result = %#v", result)
	}
	if eng.SessionID() == sourceID {
		t.Fatal("fork did not switch to the child session")
	}
	for _, event := range events {
		if event.SessionID != sourceID || event.ThreadID != sourceID {
			t.Fatalf(
				"fork source turn drifted to session/thread %q/%q: %#v",
				event.SessionID,
				event.ThreadID,
				event,
			)
		}
	}
	if events[len(events)-1].Type != EventTerminal {
		t.Fatalf("fork source turn did not terminate: %#v", events)
	}
	sourceThread, ok := eng.runtimeState.ThreadSnapshot(sourceID)
	if !ok || sourceThread.Status != RuntimeThreadCompleted {
		t.Fatalf("fork source runtime thread = %#v, ok=%v", sourceThread, ok)
	}
	branches, err := session.ListBranches(sourceID, transcriptDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(branches) != 1 {
		t.Fatalf("fork branches = %#v, want exactly one", branches)
	}
}

func TestRuntimeReplayRetainsTypedCommandOutcomes(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-typed-replay",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		Model:             "model-before",
		CommandEntrypoint: commands.EntrypointPlain,
	})
	t.Cleanup(eng.Close)
	if err := eng.GetCommandRegistry().Register(&commands.Command{
		Name:           "bad-replay-model",
		Kind:           commands.CommandKindRuntimeMutation,
		Entrypoints:    commands.EntrypointsPlain,
		SideEffect:     commands.SideEffectProcessLocal,
		ResultKind:     commands.ResultKindAction,
		ExecutionOwner: commands.ExecutionOwnerEngine,
		Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
			return &commands.CommandResult{
				Action: commands.ActionChangeModel,
				Data:   map[string]any{"model": 42},
			}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	var events []QueryEvent
	events = append(events, drainRuntimeEvents(t, eng, "/clear")...)
	events = append(events, drainRuntimeEvents(t, eng, "/undo")...)
	events = append(events, drainRuntimeEvents(t, eng, "/bad-replay-model")...)

	replayed := NewRuntimeStateStore()
	if err := replayed.Replay(events); err != nil {
		t.Fatal(err)
	}
	thread, ok := replayed.ThreadSnapshot("command-typed-replay")
	if !ok {
		t.Fatal("replay omitted command thread")
	}
	var records []RuntimeEventRecord
	for _, record := range thread.Events {
		if record.Type == EventCommandResult {
			records = append(records, record)
		}
	}
	if len(records) != 3 {
		t.Fatalf("typed command records = %#v", records)
	}
	if records[0].Command != "clear" ||
		records[0].CommandAction != commands.ActionClear ||
		records[0].CommandStatus != CommandResultSucceeded {
		t.Fatalf("succeeded command replay = %#v", records[0])
	}
	if records[1].Command != "undo" ||
		records[1].CommandStatus != CommandResultUnsupported {
		t.Fatalf("unsupported command replay = %#v", records[1])
	}
	if records[2].Command != "bad-replay-model" ||
		records[2].CommandAction != commands.ActionChangeModel ||
		records[2].CommandStatus != CommandResultFailed ||
		records[2].CommandError == "" {
		t.Fatalf("failed command replay = %#v", records[2])
	}
}

func TestCommandExecutorRenamePersistsOnce(t *testing.T) {
	root := t.TempDir()
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-rename-once",
		CWD:               root,
		TranscriptDir:     filepath.Join(root, "transcripts"),
		CommandEntrypoint: commands.EntrypointPlain,
	})
	t.Cleanup(eng.Close)

	events := drainRuntimeEvents(t, eng, "/rename canonical-owner")
	assertSingleCommandResultThenTerminal(t, events, CommandResultSucceeded)
	loaded, err := eng.GetTranscript().LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	var titles int
	for _, metadata := range loaded.Metadata {
		if metadata.Key == "customTitle" && metadata.Value == "canonical-owner" {
			titles++
		}
	}
	if titles != 1 {
		t.Fatalf("persisted customTitle entries = %d, want 1", titles)
	}
}

func TestCommandExecutorPermissionMutationPersistsOnce(t *testing.T) {
	root := t.TempDir()
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-permission-once",
		CWD:               root,
		TranscriptDir:     filepath.Join(root, "transcripts"),
		CommandEntrypoint: commands.EntrypointPlain,
	})
	t.Cleanup(eng.Close)

	events := drainRuntimeEvents(
		t,
		eng,
		`/permissions add allow "Read(/tmp/*)" --local`,
	)
	result := assertSingleCommandResultThenTerminal(
		t,
		events,
		CommandResultSucceeded,
	)
	if result.Action != commands.ActionPermissions {
		t.Fatalf("permission action = %q", result.Action)
	}
	rules, err := permission.LoadPermissionRules(root)
	if err != nil {
		t.Fatal(err)
	}
	var matching int
	for _, rule := range rules {
		if rule.Action == permission.ActionAllow &&
			permission.FormatRuleString(rule.ToolName, rule.InputPattern) == "Read(/tmp/*)" {
			matching++
		}
	}
	if matching != 1 {
		t.Fatalf("matching persisted rules = %d, rules=%#v", matching, rules)
	}
}

func TestDeferredHistoryCommandFailsBeforeMutation(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:         "command-deferred-history",
		CWD:               t.TempDir(),
		TranscriptDir:     t.TempDir(),
		CommandEntrypoint: commands.EntrypointPlain,
	})
	t.Cleanup(eng.Close)
	eng.SetResumedMessages([]*schema.Message{
		{Role: schema.User, Content: "keep me"},
		{Role: schema.Assistant, Content: "still here"},
	})

	events := drainRuntimeEvents(t, eng, "/undo")
	assertSingleCommandResultThenTerminal(t, events, CommandResultUnsupported)
	if got := eng.GetMessages(); len(got) != 2 ||
		got[0].Content != "keep me" ||
		got[1].Content != "still here" {
		t.Fatalf("deferred history command mutated messages: %#v", got)
	}
}

func assertSingleCommandResultThenTerminal(
	t *testing.T,
	events []QueryEvent,
	status CommandResultStatus,
) *CommandResultEvent {
	t.Helper()
	if len(events) != 2 ||
		events[0].Type != EventCommandResult ||
		events[1].Type != EventTerminal {
		t.Fatalf("command event order = %#v", events)
	}
	result := events[0].CommandResult
	if result == nil || result.Status != status {
		t.Fatalf("command result = %#v, want status %q", result, status)
	}
	return result
}

func commandResultFromEvents(t *testing.T, events []QueryEvent) *CommandResultEvent {
	t.Helper()
	var result *CommandResultEvent
	for _, event := range events {
		if event.Type == EventCommandResult {
			if result != nil {
				t.Fatal("received duplicate command result events")
			}
			result = event.CommandResult
		}
	}
	if result == nil {
		t.Fatal("missing command result event")
	}
	return result
}
