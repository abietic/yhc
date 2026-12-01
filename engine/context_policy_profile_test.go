package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

type rejectingManualCompaction struct{ compact.StandardCompaction }

func (rejectingManualCompaction) Manual(context.Context, []*schema.Message, int, compact.LLMCompactOptions) (*compact.AutoCompactResult, error) {
	return nil, errors.New("injected manual summary failure")
}

func TestSelectedManualCompactionFailsBeforeTranscriptCommit(t *testing.T) {
	store := t.TempDir()
	recorder := transcript.NewRecorder("manual", store)
	if err := recorder.RecordLifecycleBoundary(transcript.LifecycleCheckpoint, []*schema.Message{schema.UserMessage("saved history")}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := session.WriteSessionMetadata(recorder, &session.SessionMetadataFull{SessionID: "manual", QueryKernelVersion: queryKernelVersionProjectGraph, QueryKernelStage: string(queryKernelStageFull)}); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Close(); err != nil {
		t.Fatal(err)
	}
	base, err := plugins.NewRuntimeProfile(plugins.NewCompactionModule("test.manual", rejectingManualCompaction{}))
	if err != nil {
		t.Fatal(err)
	}
	selected, err := base.WithCore(plugins.CoreSelection{Compaction: "test.manual"})
	if err != nil {
		t.Fatal(err)
	}
	model := &captureInputModel{}
	eng, err := OpenQueryEngine(QueryEngineConfig{SessionID: "manual", CWD: t.TempDir(), TranscriptDir: store, ChatModel: model, Model: "test-model", RuntimeProfile: selected, CommandEntrypoint: commands.EntrypointPlain})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	result := assertSingleCommandResultThenTerminal(t, drainRuntimeEvents(t, eng, "/compact"), CommandResultFailed)
	if !strings.Contains(result.Error, "injected manual summary failure") || len(model.inputs) != 0 {
		t.Fatalf("manual policy: %s, model calls %d", result.Error, len(model.inputs))
	}
	loaded, err := recorder.LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 1 || loaded.Messages[0].Content != "saved history" {
		t.Fatalf("lost saved history: %v", loaded.Messages)
	}
}

type failedContextPreparation struct{ compact.StandardContext }

func (failedContextPreparation) Prepare(context.Context, compact.PreparationRequest) ([]*schema.Message, int, error) {
	return nil, 0, errors.New("preparation unavailable")
}

func TestSelectedPreparationErrorStopsBeforeModel(t *testing.T) {
	base, err := plugins.NewRuntimeProfile(plugins.NewContextModule("test.prepare", failedContextPreparation{}))
	if err != nil {
		t.Fatal(err)
	}
	selected, err := base.WithCore(plugins.CoreSelection{Context: "test.prepare"})
	if err != nil {
		t.Fatal(err)
	}
	model := &captureInputModel{}
	result := Query(t.Context(), QueryParams{RuntimeProfile: selected, Messages: []*schema.Message{schema.UserMessage("keep")}, ChatModel: model}, func(QueryEvent) {})
	if result.Err == nil || !strings.Contains(result.Err.Error(), "preparation unavailable") || len(model.inputs) != 0 {
		t.Fatalf("prep error: %#v calls=%d", result, len(model.inputs))
	}
}
