//go:build !desktop_slim

package cmd

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/abietic/yhc/engine"
)

func TestCLIRequiresTerminalOutcome(t *testing.T) {
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
	defer eng.Close()
	for _, reason := range []engine.TerminalReason{"", engine.TerminalAbortedTools, engine.TerminalMaxTurns, engine.TerminalHookStopped, engine.TerminalCompleted} {
		t.Run(string(reason), func(t *testing.T) {
			stream := func() <-chan engine.QueryEvent {
				ch := make(chan engine.QueryEvent, 1)
				if reason != "" {
					ch <- engine.QueryEvent{Type: engine.EventTerminal, TerminalInfo: &engine.Terminal{Reason: reason}}
				}
				close(ch)
				return ch
			}
			headless := collectHeadlessEvents(t.Context(), io.Discard, stream())
			plain := drivePlainQueryEvents(t.Context(), eng, nil, io.Discard, io.Discard, stream())
			if (headless.ExitCode == ExitSuccess) != (reason == engine.TerminalCompleted) || (plain == nil) != (reason == engine.TerminalCompleted) {
				t.Errorf("headless %s, plain %v", headless.Status, plain)
			}
			if reason == engine.TerminalAbortedTools && (headless.ExitCode != ExitCancelled || !errors.Is(plain, context.Canceled)) {
				t.Error("missing cancellation")
			}
		})
	}
}
