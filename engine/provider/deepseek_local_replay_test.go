package provider

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/provider/agenticdeepseek"
	"github.com/cloudwego/eino/schema"
)

func TestDeepSeekLocalToolReplayPreservesOutputOrder(t *testing.T) {
	const firstCall = `{"type":"function_call","id":"fc-1","call_id":"call-1","name":"record","arguments":"{\"value\":\"first\"}"}`
	const secondCall = `{"type":"function_call","id":"fc-2","call_id":"call-2","name":"record","arguments":"{\"value\":\"second\"}"}`
	const response = `{"id":"fixture-response","object":"response","status":"completed","model":"deepseek-flash","output":[
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"before"}]},` + firstCall + `,
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"between"}]},` + secondCall + `,
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"after"}]}
	],"usage":{"input_tokens":9,"output_tokens":5,"total_tokens":14,"input_tokens_details":{"cached_tokens":4},"output_tokens_details":{"reasoning_tokens":0}}}`
	wire := "data: {\"type\":\"response.output_text.delta\",\"sequence_number\":0,\"output_index\":0,\"delta\":\"before\"}\n\n" +
		"data: {\"type\":\"response.output_item.done\",\"sequence_number\":1,\"output_index\":1,\"item\":" + firstCall + "}\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"sequence_number\":2,\"output_index\":2,\"delta\":\"between\"}\n\n" +
		"data: {\"type\":\"response.output_item.done\",\"sequence_number\":3,\"output_index\":3,\"item\":" + secondCall + "}\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"sequence_number\":4,\"output_index\":4,\"delta\":\"after\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"sequence_number\":5,\"response\":" + strings.ReplaceAll(response, "\n", "") + "}\n\n"
	want := []string{"before", "call-1", "between", "call-2", "after"}
	for _, fixture := range []struct {
		name   string
		stream bool
		chunk  int
	}{
		{name: "buffered"},
		{name: "whole-burst", stream: true, chunk: 1 << 16},
		{name: "split-bytes", stream: true, chunk: 1},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var attempts int
			var replay []byte
			transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				defer func() { _ = req.Body.Close() }()
				if req.Method != http.MethodPost || req.URL.Path != "/responses" {
					return nil, errors.New("unexpected fixture request")
				}
				attempts++
				data, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}
				if attempts == 2 {
					replay = data
				}
				if attempts == 1 && fixture.stream {
					return &http.Response{
						StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
						Body: io.NopCloser(fragmentedDeepSeekBody{Reader: strings.NewReader(wire), max: fixture.chunk}),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(response)),
				}, nil
			})
			inner, err := agenticdeepseek.New(t.Context(), &agenticdeepseek.Config{
				APIKey: "fixture", Model: agenticdeepseek.FlashModel,
				HTTPClient: &http.Client{Transport: transport},
			})
			if err != nil {
				t.Fatal(err)
			}
			model := wrapAgenticModel(inner)
			user := schema.UserMessage("fixture")
			input := []*schema.Message{user}
			var assistant *schema.Message
			if fixture.stream {
				reader, err := model.Stream(t.Context(), input)
				if err != nil {
					t.Fatal(err)
				}
				defer reader.Close()
				var executed atomic.Int32
				executor := execution.NewStreamingToolExecutor(execution.StreamingToolExecutorConfig{
					Ctx: t.Context(), Execute: func(call *schema.ToolCall) *execution.ToolResult {
						executed.Add(1)
						return &execution.ToolResult{ToolCallID: call.ID, ToolName: call.Function.Name, Result: "ok"}
					},
				})
				defer executor.Discard()
				var delivered []string
				result, err := execution.ProcessStream(t.Context(), reader, executor, func(event execution.QueryEvent) {
					if event.Type != "assistant" {
						return
					}
					if executed.Load() != 0 {
						t.Error("tool executed before terminal commit")
					}
					if event.Message.Content != "" {
						delivered = append(delivered, event.Message.Content)
					}
					for _, call := range event.Message.ToolCalls {
						delivered = append(delivered, call.ID)
					}
				})
				executor.GetRemainingResults(false)
				if err != nil || result == nil || !result.ToolCallsCommitted || executed.Load() != 2 ||
					len(result.AssistantMessages) != 1 || !slices.Equal(delivered, want) {
					t.Fatalf("round did not commit ordered output: %v, %v, %d", err, delivered, executed.Load())
				}
				assistant = result.AssistantMessages[0]
			} else {
				assistant, err = model.Generate(t.Context(), input)
				if err != nil {
					t.Fatal(err)
				}
			}
			encoded, err := json.Marshal(assistant)
			if err != nil {
				t.Fatal(err)
			}
			var restored schema.Message
			if err := json.Unmarshal(encoded, &restored); err != nil {
				t.Fatal(err)
			}
			next := []*schema.Message{user, &restored, schema.ToolMessage("first result", "call-1"), schema.ToolMessage("second result", "call-2")}
			if _, err := model.Generate(t.Context(), next); err != nil {
				t.Fatal(err)
			}
			if attempts != 2 {
				t.Fatalf("requests = %d, want 2", attempts)
			}
			var request struct {
				Input []struct {
					Role      string
					Type      string
					CallID    string `json:"call_id"`
					Arguments string
					Output    []struct{ Text string }
					Content   []struct{ Text string }
				}
			}
			if err := json.Unmarshal(replay, &request); err != nil {
				t.Fatal(err)
			}
			var projected, results []string
			for _, item := range request.Input {
				switch item.Type {
				case "message":
					if item.Role == "assistant" {
						for _, part := range item.Content {
							projected = append(projected, part.Text)
						}
					}
				case "function_call":
					projected = append(projected, item.CallID)
					if item.Arguments != (map[string]string{
						"call-1": `{"value":"first"}`, "call-2": `{"value":"second"}`,
					})[item.CallID] {
						t.Errorf("wrong arguments for %s", item.CallID)
					}
				case "function_call_output":
					for _, part := range item.Output {
						results = append(results, item.CallID+":"+part.Text)
					}
				}
			}
			if !slices.Equal(projected, want) {
				t.Errorf("replay order = %v, want %v", projected, want)
			}
			if !slices.Equal(results, []string{"call-1:first result", "call-2:second result"}) {
				t.Errorf("replayed tool results = %v", results)
			}
		})
	}
}
