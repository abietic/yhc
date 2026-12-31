package engine

import (
	"errors"
	"fmt"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/transcript"
)

func TestTurnAdmissionBeforeReservation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prompt  string
		failure error
		want    TerminalReason
		command bool
	}{
		{"busy", "hello", ErrPlanTransitionInFlight, TerminalModelError, false},
		{"busy-command", "/clear", ErrPlanTransitionInFlight, TerminalModelError, true},
		{"scan-before-busy", "/clear", transcript.ErrIncompleteScan, TerminalPersistenceError, true},
		{"oversized", "hello", transcript.ErrRecordTooLarge, TerminalPersistenceError, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &canonicalScriptModel{}
			eng := NewQueryEngine(QueryEngineConfig{
				CWD: t.TempDir(), TranscriptDir: t.TempDir(), SessionID: "admission",
				CommandEntrypoint: commands.EntrypointPlain, ChatModel: model,
			})
			t.Cleanup(eng.Close)
			if _, err := eng.beginPlanTurn("owner"); err != nil {
				t.Fatal(err)
			}
			defer eng.endPlanTurn("owner")
			if tc.failure != ErrPlanTransitionInFlight {
				eng.queryKernelSelection.err = fmt.Errorf("load session: %w", tc.failure)
			}

			stream, immediate := eng.SubmitMessage(t.Context(), tc.prompt)
			final, events := collectPromptInputEvents(t, stream)
			if immediate.Reason != tc.want || !errors.Is(immediate.Err, tc.failure) ||
				final.Reason != tc.want || !errors.Is(final.Err, tc.failure) {
				t.Fatalf("immediate=%+v terminal=%+v", immediate, final)
			}
			for _, event := range events {
				if event.Sequence != 0 || event.TurnID != "" {
					t.Fatalf("rejection acquired an identity: %+v", event)
				}
			}
			if tc.command {
				assertSingleCommandResultThenTerminal(t, events, CommandResultFailed)
			} else if len(events) != 1 || events[0].Type != EventTerminal {
				t.Fatalf("unexpected prompt events: %+v", events)
			}
			if eng.runtimeState.LastSequence("admission") != 0 || model.callCount != 0 || eng.RuntimeStateError() != nil {
				t.Fatal("non-admitted turn reached the reducer or model")
			}
			if _, err := eng.beginPlanTurn("other"); !errors.Is(err, ErrPlanTransitionInFlight) {
				t.Fatalf("lost original owner: %v", err)
			}
		})
	}
}
