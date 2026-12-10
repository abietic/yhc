package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

// preferBashPreviewContext keeps the test history intact until the model-round
// preview selector runs. It makes the smaller Bash output the first candidate.
type preferBashPreviewContext struct{}

func (preferBashPreviewContext) Budget(messages []*schema.Message) []*schema.Message {
	return messages
}

func (preferBashPreviewContext) Prepare(_ context.Context, req compact.PreparationRequest) ([]*schema.Message, int, error) {
	return req.Messages, 0, nil
}

func (preferBashPreviewContext) ToolResultPreviewPriority(candidate compact.ToolResultPreviewCandidate) int {
	if candidate.ToolName == "Bash" {
		return 1
	}
	return 0
}

func TestConfiguredContextPreviewPriorityReachesModelAndTranscript(t *testing.T) {
	profile := previewPriorityProfile(t)
	recorder := transcript.NewRecorder("preview-priority", t.TempDir())
	messages := previewPriorityMessages()
	state := NewContentReplacementState()
	model := &captureInputModel{}

	terminal := Query(t.Context(), QueryParams{
		RuntimeProfile: profile,
		Messages:       messages,
		ChatModel:      model,
		ToolUseContext: &ToolUseContext{ContentReplacementState: state},
		Deps:           &QueryDeps{Transcript: recorder},
	}, nil)
	if terminal.Reason != TerminalCompleted || model.calls != 1 {
		t.Fatalf("terminal=%#v model calls=%d", terminal, model.calls)
	}
	modelMessages := model.inputs[0]
	if got := previewPriorityContent(t, modelMessages, "bash-result"); !strings.Contains(got, "<tool-result-budget-exceeded>") {
		t.Fatalf("Bash model content was not selected for preview: %q", got[:min(80, len(got))])
	}
	if got := previewPriorityContent(t, modelMessages, "read-result"); got != messages[1].Content {
		t.Fatalf("Read model content changed: %d bytes", len(got))
	}
	loaded, err := recorder.LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Replacements) != 1 || loaded.Replacements[0].ToolUseID != "bash-result" {
		t.Fatalf("persisted replacements = %#v", loaded.Replacements)
	}
}

func TestConfiguredContextPreviewPriorityReusesSavedPreview(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	results := previewPriorityMessages()
	history := append([]*schema.Message{
		schema.UserMessage("inspect both tools"),
		{Role: schema.Assistant, ToolCalls: []schema.ToolCall{
			{ID: "bash-result", Function: schema.FunctionCall{Name: "Bash", Arguments: "{}"}},
			{ID: "read-result", Function: schema.FunctionCall{Name: "Read", Arguments: "{}"}},
		}},
	}, results...)
	// The historical policy shortened Read. The selected policy prefers Bash.
	const saved = "old-format preview: 已保存\n"
	recorder := transcript.NewRecorder("target", dir)
	if err := recorder.RecordLifecycleBoundary(transcript.LifecycleCheckpoint, history,
		[]transcript.Replacement{{ToolUseID: "read-result", Replacement: saved}}, nil); err != nil {
		t.Fatal(err)
	}
	writeProjectGraphRootTestMetadata(t, recorder, &session.SessionMetadataFull{SessionID: "target", CWD: project})
	if err := recorder.Close(); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"cold", "resume"} {
		t.Run(mode, func(t *testing.T) {
			model := &captureInputModel{}
			cfg := QueryEngineConfig{CWD: project, SessionID: "target", TranscriptDir: dir, ChatModel: model, RuntimeProfile: previewPriorityProfile(t)}
			if mode == "resume" {
				cfg.SessionID, cfg.CWD = "source", t.TempDir()
			}
			eng := NewQueryEngine(cfg)
			t.Cleanup(eng.Close)
			if mode == "resume" {
				if _, err := eng.ResumeSession(t.Context(), "target"); err != nil {
					t.Fatal(err)
				}
			}
			events := drainRuntimeEvents(t, eng, "continue")
			if model.calls != 1 {
				t.Fatalf("model calls=%d, last event=%v", model.calls, events[len(events)-1].TerminalInfo)
			}
			if got := previewPriorityContent(t, model.inputs[0], "read-result"); got != saved {
				t.Fatalf("saved preview changed: %d bytes", len(got))
			}
			if got := previewPriorityContent(t, model.inputs[0], "bash-result"); got != results[0].Content {
				t.Fatal("already-seen raw result was previewed")
			}
			loaded, err := eng.GetTranscript().LoadFull()
			if err != nil {
				t.Fatal(err)
			}
			if len(loaded.Replacements) != 1 || loaded.Replacements[0].Replacement != saved {
				t.Fatalf("restored replacement history changed: %d records", len(loaded.Replacements))
			}
		})
	}
}

func TestBuiltinPreviewOrderOnlyRanksNewEligibleResults(t *testing.T) {
	base, err := plugins.NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	profile, err := base.WithCore(plugins.CoreSelection{Context: "yhc.preview-oldest-first"})
	if err != nil {
		t.Fatal(err)
	}
	results := previewPriorityMessages()
	for _, tc := range []struct {
		name        string
		preparation compact.ContextPreparation
		want        string
	}{
		{"default", base.ContextProvider(), "read-result"},
		{"oldest", profile.ContextProvider(), "bash-result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy, _ := tc.preparation.(compact.ToolResultPreviewPolicy)
			legacy := newSessionPreviewHistory(results, &transcript.LoadResult{})
			out, err := applyToolResultBudget(results, legacy, nil, policy, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(out.NewReplacements) != 1 || out.NewReplacements[0].ToolUseID != tc.want {
				t.Fatalf("new preview = %v, want %s", len(out.NewReplacements), tc.want)
			}
			exempt, err := applyToolResultBudget(results, NewContentReplacementState(), map[string]bool{"Bash": true}, policy, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(exempt.NewReplacements) != 0 {
				t.Fatal("exempt result counted toward the aggregate budget")
			}
		})
	}
}

type rejectingPreviewJournal struct {
	*transcript.Recorder
	err error
}

func (j rejectingPreviewJournal) RecordContentReplacements([]transcript.Replacement) error {
	return j.err
}

func TestPreviewJournalFailureLeavesNewResultsEligible(t *testing.T) {
	dir := t.TempDir()
	failure := errors.New("preview append unavailable")
	recorder, err := transcript.NewRecorderWithJournal("retry", dir, rejectingPreviewJournal{transcript.NewRecorder("retry", dir), failure})
	if err != nil {
		t.Fatal(err)
	}
	state := NewContentReplacementState()
	model := &captureInputModel{}
	params := QueryParams{
		RuntimeProfile: previewPriorityProfile(t), Messages: previewPriorityMessages(), ChatModel: model,
		ToolUseContext: &ToolUseContext{ContentReplacementState: state}, Deps: &QueryDeps{Transcript: recorder},
	}
	terminal := Query(t.Context(), params, nil)
	if terminal.Reason != TerminalPersistenceError || !errors.Is(terminal.Err, failure) || model.calls != 0 {
		t.Fatalf("failed append: terminal=%v model calls=%d", terminal, model.calls)
	}
	if len(state.SeenIDs) != 0 || len(state.Replacements) != 0 {
		t.Fatal("unrecorded preview decision was frozen")
	}
	if err := recorder.Close(); err != nil {
		t.Fatal(err)
	}
	retry := transcript.NewRecorder("retry", dir)
	params.Deps.Transcript = retry
	if terminal := Query(t.Context(), params, nil); terminal.Reason != TerminalCompleted || model.calls != 1 {
		t.Fatalf("retry: terminal=%v model calls=%d", terminal, model.calls)
	}
	if err := retry.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := transcript.NewRecorder("retry", dir)
	t.Cleanup(func() { _ = reopened.Close() })
	loaded, err := reopened.LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Replacements) != 1 || loaded.Replacements[0].Replacement != previewPriorityContent(t, model.inputs[0], "bash-result") {
		t.Fatal("reopened journal did not reproduce the preview sent on retry")
	}
}

func previewPriorityProfile(t *testing.T) *plugins.RuntimeProfile {
	t.Helper()
	base, err := plugins.NewRuntimeProfile(plugins.NewContextModule("test.preview-priority", preferBashPreviewContext{}))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := base.WithCore(plugins.CoreSelection{Context: "test.preview-priority"})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func previewPriorityMessages() []*schema.Message {
	return []*schema.Message{
		{Role: schema.Tool, ToolName: "Bash", ToolCallID: "bash-result", Content: strings.Repeat("b", 90_000)},
		{Role: schema.Tool, ToolName: "Read", ToolCallID: "read-result", Content: strings.Repeat("r", 110_001)},
	}
}

func previewPriorityContent(t *testing.T, messages []*schema.Message, toolUseID string) string {
	t.Helper()
	for _, message := range messages {
		if message != nil && message.ToolCallID == toolUseID {
			return message.Content
		}
	}
	t.Fatalf("model did not receive tool result %q", toolUseID)
	return ""
}

type uncertainPreviewJournal struct {
	*transcript.Recorder
	visible bool
	readErr error
	appends int
}

func (j *uncertainPreviewJournal) RecordContentReplacements(records []transcript.Replacement) error {
	j.appends++
	if j.appends == 1 {
		if j.visible {
			if err := j.Recorder.RecordContentReplacements(records); err != nil {
				return err
			}
		}
		return &transcript.DurabilityUncertainError{Operation: "preview append", Err: errors.New("confirmation lost")}
	}
	return j.Recorder.RecordContentReplacements(records)
}

func (j *uncertainPreviewJournal) LoadFullContext(ctx context.Context) (*transcript.LoadResult, error) {
	if j.readErr != nil {
		return nil, j.readErr
	}
	return j.Recorder.LoadFullContext(ctx)
}

func TestPreviewJournalUncertainRetryReadsBeforeAppending(t *testing.T) {
	for _, tc := range []struct {
		name        string
		visible     bool
		wantAppends int
	}{{"visible", true, 1}, {"absent", false, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			j := &uncertainPreviewJournal{Recorder: transcript.NewRecorder("retry", dir), visible: tc.visible}
			rec, err := transcript.NewRecorderWithJournal("retry", dir, j)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = rec.Close() })
			messages := previewPriorityMessages()
			if err := rec.RecordMessages(messages); err != nil {
				t.Fatal(err)
			}
			state := NewContentReplacementState()
			model := &captureInputModel{}
			params := QueryParams{
				RuntimeProfile: previewPriorityProfile(t), Messages: messages, ChatModel: model,
				ToolUseContext: &ToolUseContext{ContentReplacementState: state}, Deps: &QueryDeps{Transcript: rec},
			}
			first := Query(t.Context(), params, nil)
			if first.Reason != TerminalPersistenceError || !transcript.IsDurabilityUncertain(first.Err) || len(state.SeenIDs) != 0 || model.calls != 0 {
				t.Fatalf("uncertain append: terminal=%v, frozen=%d, calls=%d", first, len(state.SeenIDs), model.calls)
			}
			j.readErr = errors.New("journal unavailable")
			if retry := Query(t.Context(), params, nil); !errors.Is(retry.Err, j.readErr) || j.appends != 1 || model.calls != 0 {
				t.Fatalf("failed reconciliation: terminal=%v appends=%d calls=%d", retry, j.appends, model.calls)
			}
			j.readErr = nil
			last := Query(t.Context(), params, nil)
			if last.Reason != TerminalCompleted || j.appends != tc.wantAppends || model.calls != 1 {
				t.Fatalf("reconciled retry: terminal=%v appends=%d calls=%d", last, j.appends, model.calls)
			}
			loaded, err := rec.LoadFull()
			if err != nil {
				t.Fatal(err)
			}
			if len(loaded.Replacements) != 1 || loaded.Replacements[0].Replacement != previewPriorityContent(t, model.inputs[0], "bash-result") {
				t.Fatal("model projection and recovered journal differ")
			}
		})
	}
}
