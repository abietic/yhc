package tui

import (
	"fmt"
	"os"

	"golang.org/x/term"
)

// TerminalState holds the saved terminal state for restoration on panic/crash.
type TerminalState struct {
	fd    int
	state *term.State
}

// SaveTerminalState captures the current terminal state so it can be restored
// if the program panics or exits abnormally while in raw/alternate-screen mode.
func SaveTerminalState() *TerminalState {
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return nil
	}
	return &TerminalState{fd: fd, state: state}
}

// Restore returns the terminal to the saved state. It also writes escape
// sequences to exit alternate screen and show the cursor, in case those
// were left active by a crash.
func (ts *TerminalState) Restore() {
	if ts == nil || ts.state == nil {
		return
	}
	// Exit alternate screen buffer
	_, _ = fmt.Fprint(os.Stdout, "\x1b[?1049l")
	// Show cursor (in case it was hidden)
	_, _ = fmt.Fprint(os.Stdout, "\x1b[?25h")
	// Disable mouse tracking (in case it was enabled)
	_, _ = fmt.Fprint(os.Stdout, "\x1b[?1003l\x1b[?1006l")
	// Reset text attributes
	_, _ = fmt.Fprint(os.Stdout, "\x1b[0m")
	// Restore terminal state (cooked mode, echo, etc.)
	_ = term.Restore(ts.fd, ts.state)
}

// PanicRecovery is intended to be used as a deferred call in the TUI entry
// point. It recovers from panics, restores the terminal, then re-panics so
// the stack trace is still printed.
func PanicRecovery(ts *TerminalState) {
	if r := recover(); r != nil {
		ts.Restore()
		// Re-panic to show the stack trace
		panic(r)
	}
}
