package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/provider"
	"github.com/cloudwego/eino/schema"
)

func TestFinalRoundSystemPlacementOnLocalWire(t *testing.T) {
	for _, tc := range []struct {
		name     string
		adapter  provider.Provider
		model    string
		selector string
		tail     bool
	}{
		{"default", provider.ProviderAgenticQwen, "local", "", false},
		{"another model", provider.ProviderAgenticQwen, "local", "#other", false},
		{"explicit backend", provider.ProviderAgenticQwen, "local", "#local", true},
		{"other chat adapter", provider.ProviderAgenticGLM, "glm-5.3-flash", "#glm-5.3-flash", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type message struct {
				Role    string
				Content any
			}
			requests := make(chan []message, 3)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Messages []message }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				select {
				case requests <- body.Messages:
				default:
					t.Error("unexpected extra request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				delta := `{"role":"assistant","content":"done"}`
				finish := "stop"
				if len(requests) == 1 {
					delta = `{"role":"assistant","tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"Read","arguments":"{}"}}]}`
					finish = "tool_calls"
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"id\":\"chatcmpl-test\",\"model\":%q,\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", tc.model, delta, finish)
			}))
			defer server.Close()
			endpoint := server.URL + "/v1"
			selector := tc.selector
			if selector != "" {
				selector = endpoint + selector
			}
			t.Setenv("YHC_LOCAL_TRAILING_SYSTEM", selector)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			mdl, err := provider.NewChatModel(ctx, provider.Config{Provider: tc.adapter, Model: tc.model, BaseURL: endpoint, APIKey: "local"})
			if err != nil {
				t.Fatal(err)
			}
			limit := 2
			term := Query(ctx, QueryParams{
				Messages:     []*schema.Message{schema.UserMessage("read")},
				SystemPrompt: schema.SystemMessage("fixed"),
				QuerySource:  QuerySourceSDK, MaxTurns: &limit, ChatModel: mdl,
				ToolExecutor: func(context.Context, string, string) (string, error) { return "checked", nil },
			}, func(QueryEvent) {})
			if term.Reason != TerminalCompleted || len(requests) != 2 {
				t.Fatalf("terminal=%v err=%v requests=%d", term.Reason, term.Err, len(requests))
			}
			first, last := <-requests, <-requests
			if len(first) < 2 || len(last) < 4 || first[0].Role != "system" || first[0].Content != "fixed" {
				t.Fatalf("first=%v last=%v", first, last)
			}
			if tc.tail {
				if last[0] != first[0] || last[len(last)-2].Role != "tool" || last[len(last)-1].Role != "system" || !strings.HasPrefix(fmt.Sprint(last[len(last)-1].Content), "Round limit: ") {
					t.Fatalf("expected intact prefix and trailing system, got %v", last)
				}
			} else if !strings.HasPrefix(fmt.Sprint(last[0].Content), "fixed\n\nRound limit: ") || last[len(last)-1].Role != "tool" {
				t.Fatalf("unexpected default placement %v", last)
			}
			count := 0
			for _, m := range last {
				count += strings.Count(fmt.Sprint(m.Content), "final model round")
			}
			if count != 1 {
				t.Fatalf("got %d notices", count)
			}
		})
	}
}
