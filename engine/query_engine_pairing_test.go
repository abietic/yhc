package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/transcript"
)

type pairingCaptureModel struct {
	inputs [][]*schema.Message
}

func (m *pairingCaptureModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *pairingCaptureModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.inputs = append(m.inputs, append([]*schema.Message(nil), input...))
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done"}}), nil
}

func writeTranscriptMessages(t *testing.T, dir, sessionID string, messages []*schema.Message) {
	t.Helper()
	rec := transcript.NewRecorder(sessionID, filepath.Join(dir, "transcripts"))
	if err := rec.Replace(messages); err != nil {
		t.Fatalf("replace transcript: %v", err)
	}
	if err := rec.Flush(); err != nil {
		t.Fatalf("flush transcript: %v", err)
	}
}

func TestQueryEngineReloadRepairsMissingToolResult(t *testing.T) {
	dir := t.TempDir()
	writeTranscriptMessages(t, dir, "session-pairing-missing", []*schema.Message{
		{Role: schema.User, Content: "run a command"},
		{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{
			ID:   "call_missing_1",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      "Bash",
				Arguments: `{"command":"pwd"}`,
			},
		}}},
	})

	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:     "session-pairing-missing",
		TranscriptDir: filepath.Join(dir, "transcripts"),
		CWD:           dir,
	})

	msgs := eng.GetMessages()
	if len(msgs) != 3 {
		t.Fatalf("expected missing tool result to be synthesized on reload, got %#v", msgs)
	}
	if msgs[1].Role != schema.Assistant || len(msgs[1].ToolCalls) != 1 {
		t.Fatalf("expected assistant tool call to survive reload repair, got %#v", msgs[1])
	}
	if msgs[2].Role != schema.Tool || msgs[2].ToolCallID != "call_missing_1" {
		t.Fatalf("expected synthesized tool result for missing call, got %#v", msgs[2])
	}
	if msgs[2].ToolName != "Bash" {
		t.Fatalf("expected synthesized tool result to keep tool name, got %#v", msgs[2])
	}
	if msgs[2].Content != syntheticToolResultPlaceholder {
		t.Fatalf("expected synthetic placeholder content, got %q", msgs[2].Content)
	}
	if msgs[2].Extra == nil || msgs[2].Extra["is_error"] != true {
		t.Fatalf("expected synthesized tool result to be marked error, got %#v", msgs[2].Extra)
	}
}

func TestQueryEngineReloadStripsOrphanAndDuplicateToolResults(t *testing.T) {
	dir := t.TempDir()
	writeTranscriptMessages(t, dir, "session-pairing-dedup", []*schema.Message{
		{Role: schema.Tool, ToolCallID: "call_orphan_1", ToolName: "Bash", Content: "orphan"},
		{Role: schema.User, Content: "run a command"},
		{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{
			ID:   "call_ok_1",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      "Bash",
				Arguments: `{"command":"echo hi"}`,
			},
		}}},
		{Role: schema.Tool, ToolCallID: "call_ok_1", ToolName: "Bash", Content: "ok"},
		{Role: schema.Tool, ToolCallID: "call_ok_1", ToolName: "Bash", Content: "duplicate"},
		{Role: schema.Tool, ToolCallID: "call_orphan_2", ToolName: "Bash", Content: "orphan"},
	})

	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:     "session-pairing-dedup",
		TranscriptDir: filepath.Join(dir, "transcripts"),
		CWD:           dir,
	})

	msgs := eng.GetMessages()
	if len(msgs) != 3 {
		t.Fatalf("expected orphan and duplicate tool results to be stripped, got %#v", msgs)
	}
	if msgs[0].Role != schema.User || msgs[1].Role != schema.Assistant || msgs[2].Role != schema.Tool {
		t.Fatalf("unexpected repaired transcript shape: %#v", msgs)
	}
	if msgs[2].ToolCallID != "call_ok_1" || msgs[2].Content != "ok" {
		t.Fatalf("expected only the first matching tool result to survive, got %#v", msgs[2])
	}
}

func TestQueryEngineReloadDedupesAssistantToolCallsAndSynthesizesOneResult(t *testing.T) {
	dir := t.TempDir()
	writeTranscriptMessages(t, dir, "session-pairing-assistant-dedup", []*schema.Message{
		{Role: schema.User, Content: "run a command"},
		{Role: schema.Assistant, ToolCalls: []schema.ToolCall{
			{
				ID:   "call_same_1",
				Type: "function",
				Function: schema.FunctionCall{
					Name:      "Bash",
					Arguments: `{"command":"pwd"}`,
				},
			},
			{
				ID:   "call_same_1",
				Type: "function",
				Function: schema.FunctionCall{
					Name:      "Bash",
					Arguments: `{"command":"pwd"}`,
				},
			},
		}},
	})

	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:     "session-pairing-assistant-dedup",
		TranscriptDir: filepath.Join(dir, "transcripts"),
		CWD:           dir,
	})

	msgs := eng.GetMessages()
	if len(msgs) != 3 {
		t.Fatalf("expected duplicate tool use ids to collapse to one synthesized pair, got %#v", msgs)
	}
	if len(msgs[1].ToolCalls) != 1 {
		t.Fatalf("expected assistant tool calls to dedupe to one entry, got %#v", msgs[1])
	}
	if msgs[2].ToolCallID != "call_same_1" {
		t.Fatalf("expected only one synthesized tool result for deduped tool call, got %#v", msgs[2])
	}
}

func TestQueryEngineNextTurnUsesReloadRepairedPairing(t *testing.T) {
	dir := t.TempDir()
	writeTranscriptMessages(t, dir, "session-pairing-next-turn", []*schema.Message{
		{Role: schema.User, Content: "run a command"},
		{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{
			ID:   "call_resume_1",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      "Bash",
				Arguments: `{"command":"pwd"}`,
			},
		}}},
	})

	model := &pairingCaptureModel{}
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-pairing-next-turn",
		TranscriptDir:      filepath.Join(dir, "transcripts"),
		CWD:                dir,
		CustomSystemPrompt: "You are helpful.",
		MaxTurns:           4,
		ChatModel:          model,
	})

	events, _ := eng.SubmitMessage(context.Background(), "next")
	_ = drainEngineEvents(t, events)

	if len(model.inputs) != 1 {
		t.Fatalf("expected one captured model input, got %d", len(model.inputs))
	}
	input := model.inputs[0]
	if len(input) != 5 {
		t.Fatalf("expected system prompt plus repaired history and new prompt, got %#v", input)
	}
	if input[0].Role != schema.System {
		t.Fatalf("expected system prompt first in captured model input, got %#v", input[0])
	}
	if input[1].Role != schema.User || input[1].Content != "run a command" {
		t.Fatalf("unexpected first repaired input message: %#v", input[1])
	}
	if input[2].Role != schema.Assistant || len(input[2].ToolCalls) != 1 {
		t.Fatalf("expected repaired assistant tool call before continuation, got %#v", input[2])
	}
	if input[3].Role != schema.Tool || input[3].ToolCallID != "call_resume_1" || input[3].Content != syntheticToolResultPlaceholder {
		t.Fatalf("expected repaired synthetic tool result before continuation, got %#v", input[3])
	}
	if input[4].Role != schema.User || input[4].Content != "next" {
		t.Fatalf("expected new user prompt after repaired tool pair, got %#v", input[4])
	}
}
