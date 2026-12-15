package engine

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/execution"
)

func TestDesktopTransferModelRequest(t *testing.T) {
	const (
		page   = "mcp__yhc-chat-browser__observe"
		window = "mcp__yhc-computer-use__observe"
		write  = "mcp__yhc-computer-use__type_text"
	)
	for _, tt := range []struct {
		name                string
		names               []string
		transfer, confirmed bool
	}{
		{"confirmed", []string{"Bash", page, window, write, "WebFetch", "ToolSearch"}, true, true},
		{"paired", []string{"Bash", page, window, write, "WebFetch", "ToolSearch"}, true, false},
		{"browser only", []string{page, "Bash"}, false, false},
		{"window only", []string{window, write}, false, false},
		{"read only", []string{page, window}, false, false},
		{"another server", []string{page, "mcp__other__observe", write}, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var infos []*schema.ToolInfo
			for _, name := range tt.names {
				infos = append(infos, &schema.ToolInfo{Name: name})
			}
			tools := &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "deepseek-v4-pro", Tools: infos}}
			system := schema.SystemMessage("original")
			var called bool
			r := runCanonicalModelRound(t.Context(), canonicalModelRoundInput{
				params:            QueryParams{ChatModel: &canonicalScriptModel{}, QuerySource: QuerySourceSDK, ToolUseContext: tools},
				confirmedReadback: tt.confirmed,
				toolUseContext:    tools,
				fullSystemPrompt:  system,
				yield:             func(QueryEvent) {},
				messagesForQuery:  []*schema.Message{schema.UserMessage("copy to the shared window")},
				deps: &QueryDeps{UUID: func() string { return "transfer" }, CallModel: func(_ context.Context, _ model.BaseChatModel, _ []*schema.Message, sys *schema.Message, received []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
					called = true
					if !reflect.DeepEqual(received, infos) || !reflect.DeepEqual(opts.Tools, infos) || opts.SystemPrompt.Content != sys.Content {
						t.Fatal("tool or system projection diverged")
					}
					if strings.Contains(sys.Content, "already verified") != tt.confirmed {
						t.Error("post-readback stop instruction must require a confirmed receipt")
					}
					if tt.transfer && !tt.confirmed {
						for _, word := range []string{page, window, write, "Bash", "ToolSearch", "WebFetch"} {
							if !strings.Contains(sys.Content, word) {
								t.Errorf("missing %s in paired desktop instructions", word)
							}
						}
					} else if !tt.transfer && sys.Content != "original" {
						t.Error("unrelated request changed")
					}
					return &execution.CallModelResult{StreamReader: schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage("ok", nil)})}, nil
				}},
			})
			if r.terminal != nil || !called || system.Content != "original" {
				t.Fatalf("unexpected dispatch: %v", r.terminal)
			}
		})
	}
}
