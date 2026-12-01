package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
)

func failFastModelRecoveryProfile(t *testing.T) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{
		ModelRecovery: "yhc.fail-fast",
	})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestFailFastModelRecoverySurfacesWithoutAnotherDispatch(t *testing.T) {
	for _, test := range []struct {
		name      string
		errorType string
		want      TerminalReason
		stopText  string
	}{
		{name: "prompt", errorType: "413", want: TerminalPromptTooLong, stopText: "native recovery failure"},
		{name: "media", errorType: "media_size", want: TerminalImageError, stopText: "Image input could not be accepted"},
		{name: "output", errorType: "max_output_tokens", want: TerminalModelError, stopText: "native recovery failure"},
	} {
		t.Run(test.name, func(t *testing.T) {
			model := &scriptedOverflowModel{streams: [][]*schema.Message{{
				overflowAPIError(test.errorType, "native recovery failure"),
			}}}
			hookExec := hooks.NewExecutor()
			stopFailure := make(chan *schema.Message, 1)
			hookExec.RegisterStopFailure(func(message *schema.Message) {
				stopFailure <- message
			})
			maxTurns := 4
			events, terminal := collectEvents(t.Context(), QueryParams{
				RuntimeProfile: failFastModelRecoveryProfile(t),
				Messages: []*schema.Message{{
					Role: schema.User, Content: "exercise recovery",
				}},
				SystemPrompt: &schema.Message{Role: schema.System, Content: "system"},
				QuerySource:  QuerySourceSDK,
				MaxTurns:     &maxTurns,
				ChatModel:    model,
				HookExecutor: hookExec,
				ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{
					MainLoopModel: "test-model",
				}},
			})

			if terminal.Reason != test.want {
				t.Fatalf("terminal = %#v, want %q", terminal, test.want)
			}
			if model.callCount != 1 {
				t.Fatalf("model calls = %d, want one dispatch", model.callCount)
			}
			for _, event := range events {
				if event.Type == EventCompactBoundary || event.Type == EventAttachment {
					t.Fatalf("declined recovery emitted recovery event: %#v", event)
				}
			}
			select {
			case message := <-stopFailure:
				if message == nil || !strings.Contains(message.Content, test.stopText) {
					t.Fatalf("stop-failure message = %#v", message)
				}
			case <-time.After(300 * time.Millisecond):
				t.Fatal("stop-failure hook did not receive the native error")
			}
		})
	}
}
