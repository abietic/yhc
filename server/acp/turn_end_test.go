package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

// Command discovery runs after the engine stream closes. Cancel at this
// boundary, without relying on scheduling or cancelling the delivery context.
type cancelOnSnapshot struct {
	*p231WireBuffer
	sess      *Session
	attempted bool
	cancelled bool
}

func (w *cancelOnSnapshot) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(`"sessionUpdate":"available_commands_update"`)) || bytes.Contains(p, []byte(legacyGoalUpdatedMethod)) {
		w.attempted = true
		w.cancelled, _ = w.sess.cancelPrompt(nil)
	}
	return w.p231WireBuffer.Write(p)
}

func TestPromptTerminalStatus(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		reason engine.TerminalReason
		late   bool
		status string
	}{
		{engine.TerminalCompleted, true, "completed"},
		{engine.TerminalModelError, false, "error"},
		{engine.TerminalModelError, true, "error"},
	} {
		t.Run(string(tc.reason), func(t *testing.T) {
			cwd := t.TempDir()
			a, _ := newP233ProtocolAgent(t, cwd, false)
			if tc.reason == engine.TerminalModelError {
				a.mockModel = p233FailingModel{}
			}
			id := newP233Session(t, a, cwd).SessionId
			sess := a.sessions[id]
			wire := &cancelOnSnapshot{p231WireBuffer: newP231WireBuffer(), sess: sess}
			attachP233Writer(t, a, wire)
			if tc.late {
				registerP233ACPCommand(t, sess.Engine, "late-cancel", "/late-cancel")
			}
			resp, err := a.Prompt(t.Context(), acpsdk.PromptRequest{SessionId: id, Prompt: []acpsdk.ContentBlock{acpsdk.TextBlock("run")}})
			if err != nil {
				t.Fatal(err)
			}
			if wire.attempted != tc.late || wire.cancelled {
				t.Fatalf("late cancellation attempted=%t accepted=%t", wire.attempted, wire.cancelled)
			}
			var statuses []string
			for line := range bytes.Lines(wire.Bytes()) {
				var event struct {
					Method string
					Params struct{ Status string }
				}
				if err := json.Unmarshal(line, &event); err != nil {
					t.Fatal(err)
				}
				if event.Method == "_session/status" {
					statuses = append(statuses, event.Params.Status)
				}
			}
			if !slices.Equal(statuses, []string{"processing", tc.status}) || resp.StopReason != acpsdk.StopReasonEndTurn {
				t.Errorf("statuses %v stop %s", statuses, resp.StopReason)
			}
			assertPromptMeta(t, resp, tc.reason, true)
			assertACPCheckpoint(t, sess.Engine, tc.reason, 0)
		})
	}
}

func TestGoalNotificationRetiresCancellation(t *testing.T) {
	m := &mockChatModel{responses: []*schema.Message{p245cUsageMessage("initial", 10), p245cUsageMessage("continuation", 11)}}
	a, _ := newP231WireCaptureAgent(t)
	initializeP245cGoalAgent(t, a)
	sess := installP245cGoalSession(t, a, m)
	createP245cActiveGoal(t, sess.Engine)
	events, _ := sess.Engine.SubmitMessage(t.Context(), "start")
	for range events {
	}
	before, ok := sess.Engine.GoalSnapshot()
	if !ok || before.ContinuationOrdinal == 0 {
		t.Fatal("no continuation")
	}
	wire := &cancelOnSnapshot{p231WireBuffer: newP231WireBuffer(), sess: sess}
	attachP233Writer(t, a, wire)
	params, err := json.Marshal(map[string]any{
		"schemaVersion": 1, "sessionId": string(sess.ID), "requestId": "late-cancel",
		"expectedGoalId": before.GoalID, "expectedRevision": before.Revision,
		"expectedObjectiveRevision": before.ObjectiveRevision, "expectedContinuationOrdinal": before.ContinuationOrdinal,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.handleGoalContinue(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	after, ok := sess.Engine.GoalSnapshot()
	if !ok || after == nil {
		t.Fatal("lost goal after continuation")
	}
	response := got.(*acpGoalResponse)
	if !wire.attempted || wire.cancelled || after.Status != "active" || after.Revision != response.Goal.Revision || after.ContinuationOrdinal <= before.ContinuationOrdinal {
		t.Fatalf("attempted=%t accepted=%t response revision=%d current revision=%d status=%s", wire.attempted, wire.cancelled, response.Goal.Revision, after.Revision, after.Status)
	}
	loaded, err := sess.Engine.GetTranscript().LoadRefProjection()
	if err != nil {
		t.Fatal(err)
	}
	meta := session.ReadSessionMetadataFull(loaded)
	if meta == nil || meta.GoalState == nil || meta.GoalState.Revision != after.Revision || meta.GoalState.Status != after.Status || meta.GoalState.ContinuationOrdinal != after.ContinuationOrdinal {
		t.Fatal("published Goal differs from durable settlement")
	}
}

func assertPromptMeta(t *testing.T, resp acpsdk.PromptResponse, reason engine.TerminalReason, submitted bool) {
	t.Helper()
	if string(resp.Meta["terminal_reason"]) != strconv.Quote(string(reason)) ||
		string(resp.Meta["prompt_submitted"]) != strconv.FormatBool(submitted) {
		t.Errorf("reason %s submitted %s", resp.Meta["terminal_reason"], resp.Meta["prompt_submitted"])
	}
}

func assertACPCheckpoint(t *testing.T, eng *engine.QueryEngine, reason engine.TerminalReason, wantFollowUps int) {
	t.Helper()
	loaded, err := eng.GetTranscript().LoadRefProjection()
	if err != nil {
		t.Fatal(err)
	}
	meta := session.ReadSessionMetadataFull(loaded)
	if meta == nil || meta.Status != string(reason) || meta.MessageCount != len(loaded.Messages) {
		t.Fatalf("checkpoint does not match %s", reason)
	}
	var followUps int
	for _, msg := range loaded.Messages {
		if msg.Role == schema.User && strings.Contains(msg.Content, "second prompt") {
			followUps++
		}
	}
	if followUps != wantFollowUps {
		t.Fatalf("checkpoint has %d follow-ups, want %d", followUps, wantFollowUps)
	}
}

func TestACPResumeTerminalAcrossProcesses(t *testing.T) {
	if stage := os.Getenv("YHC_TEST_ACP_TURN_STAGE"); stage != "" {
		dir := filepath.Clean(os.TempDir())
		if !filepath.IsAbs(dir) || dir != os.Getenv("YHC_TEST_ACP_TURN_DIR") || dir == filepath.Dir(dir) {
			t.Fatal("expected isolated temporary directory")
		}
		runACPResumeStage(t, dir, os.Getenv("YHC_TEST_ACP_TURN_STORE"), stage, engine.TerminalReason(os.Getenv("YHC_TEST_ACP_EXPECT")))
		return
	}
	for _, store := range []string{"jsonl", "sqlite"} {
		t.Run(store, func(t *testing.T) {
			if store == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("SQLite example requires Python 3")
				}
			}
			for _, want := range []engine.TerminalReason{engine.TerminalCompleted, engine.TerminalModelError, engine.TerminalAbortedStreaming} {
				t.Run(string(want), func(t *testing.T) { runACPResumeProcesses(t, store, want) })
			}
		})
	}
}

func runACPResumeProcesses(t *testing.T, store string, want engine.TerminalReason) {
	dir := t.TempDir()
	for _, stage := range []string{"wait", "resume", "open", "reopen"} {
		if stage != "wait" && store == "sqlite" {
			if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", acpTurnID+".jsonl")); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestACPResumeTerminalAcrossProcesses$")
		cmd.Env = []string{
			"YHC_TEST_ACP_TURN_STAGE=" + stage, "YHC_TEST_ACP_TURN_DIR=" + dir, "YHC_TEST_ACP_TURN_STORE=" + store,
			"YHC_TEST_ACP_EXPECT=" + string(want),
			"HOME=" + dir, "USERPROFILE=" + dir, "TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir, "PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT"),
		}
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("%s: %v\n%s", stage, err, out)
		}
	}
}

const acpTurnID = "15061712-79fb-4549-be19-a9289b9172ec"

func runACPResumeStage(t *testing.T, dir, store, stage string, want engine.TerminalReason) {
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "GraphWrite"}, ExecuteCtx: func(context.Context, string) (string, error) {
		t.Error("unapproved tool executed")
		return "", nil
	}})
	model := &mockChatModel{responses: []*schema.Message{{
		Role:         schema.Assistant,
		ToolCalls:    []schema.ToolCall{{ID: "one", Type: "function", Function: schema.FunctionCall{Name: "GraphWrite", Arguments: "{}"}}},
		ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"},
	}}}
	cfg := engine.QueryEngineConfig{
		CWD: dir, TranscriptDir: dir, SessionID: acpTurnID, ChatModel: model, CommandEntrypoint: commands.EntrypointACP,
		PermissionMode: permission.ModeDefault, ToolRegistry: registry, ToolSelection: &tools.ToolSelection{Names: []string{"GraphWrite"}},
		PermissionPrompt: func(context.Context, engine.PermissionPromptRequest) engine.PermissionInteractionResult {
			return engine.PermissionInteractionResult{Decision: engine.PermissionDeny}
		},
	}
	if store == "sqlite" {
		pkg, err := filepath.Abs("../../examples/plugins/sqlite-session")
		if err != nil {
			t.Fatal(err)
		}
		cfg.RuntimeProfile, err = cfg.RuntimeProfile.ConfigureInstalled("", plugins.Selection{
			Packages: map[string]plugins.SelectedPackage{"sqlite-session": {Path: pkg, Enabled: true}},
			Core:     plugins.CoreSelection{Persistence: "package.sqlite-session.persistence"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if stage != "wait" {
		cfg.SessionID = "other"
	}
	blocking := &p233CancellationModel{started: make(chan struct{})}
	if stage == "resume" {
		switch want {
		case engine.TerminalCompleted:
			model.responses = []*schema.Message{schema.AssistantMessage("resolved", nil), schema.AssistantMessage("new answer", nil), schema.AssistantMessage("unexpected extra request", nil)}
		case engine.TerminalModelError:
			cfg.ChatModel = p233FailingModel{}
		case engine.TerminalAbortedStreaming:
			cfg.ChatModel = blocking
		}
	}
	// Exit each subprocess without Close. The next process reads only the
	// turn's own checkpoint, with SQLite's JSONL projection removed.
	eng, err := engine.OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if stage == "wait" {
		events, _ := eng.SubmitMessage(t.Context(), "first")
		var order []engine.QueryEventType
		for evt := range events {
			if evt.Type == engine.EventPermissionRequest || evt.Type == engine.EventTerminal {
				order = append(order, evt.Type)
			}
		}
		if !slices.Equal(order, []engine.QueryEventType{engine.EventPermissionRequest, engine.EventTerminal}) {
			t.Fatalf("order %v", order)
		}
		assertACPCheckpoint(t, eng, engine.TerminalWaitingInput, 0)
		return
	}
	if _, err := eng.ResumeSession(t.Context(), acpTurnID); err != nil {
		t.Fatal(err)
	}
	var followUps, calls int
	if want == engine.TerminalCompleted {
		followUps = 1
	}
	if stage == "resume" {
		if _, ok := eng.PendingProjectGraphPermissionRequest(); !ok {
			t.Fatal("lost waiting input")
		}
		// No connection means the recovered permission is denied. Only a
		// successful model follow-up should allow the next prompt.
		sess := newSession(acpTurnID, eng, dir)
		a := &Agent{sessions: map[acpsdk.SessionId]*Session{acpTurnID: sess}}
		if want == engine.TerminalAbortedStreaming {
			go func() {
				select {
				case <-blocking.started:
					_ = a.Cancel(t.Context(), acpsdk.CancelNotification{SessionId: acpTurnID})
				case <-t.Context().Done():
				}
			}()
		}
		resp, err := a.Prompt(t.Context(), acpsdk.PromptRequest{SessionId: acpTurnID, Prompt: []acpsdk.ContentBlock{acpsdk.TextBlock("second prompt")}})
		if err != nil {
			t.Fatal(err)
		}
		assertPromptMeta(t, resp, want, followUps == 1)
		if want == engine.TerminalCompleted {
			calls = 2
		}
		if (resp.StopReason == acpsdk.StopReasonCancelled) != (want == engine.TerminalAbortedStreaming) {
			t.Fatalf("stop=%s", resp.StopReason)
		}
	}
	if _, ok := eng.PendingProjectGraphPermissionRequest(); ok || model.CallCount() != calls {
		t.Fatalf("pending=%v, model calls=%d want %d", ok, model.CallCount(), calls)
	}
	assertACPCheckpoint(t, eng, want, followUps)
}
