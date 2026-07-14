//go:build unix

package tui

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/internal/tui/terminalcap"
)

const tuiWorkflowHelperEnv = "EINO_AGENT_TUI_WORKFLOW_HELPER"

func TestTUIWorkflowPTY(t *testing.T) {
	if os.Getenv(tuiWorkflowHelperEnv) == "1" {
		runTUIWorkflowHelper(t)
		return
	}

	command := exec.Command(os.Args[0], "-test.run=^TestTUIWorkflowPTY$")
	command.Env = append(os.Environ(), tuiWorkflowHelperEnv+"=1")
	terminal, err := pty.StartWithSize(command, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("start workflow PTY: %v", err)
	}
	defer terminal.Close() //nolint:errcheck

	output := &lockedPTYOutput{}
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buffer := make([]byte, 8192)
		for {
			count, readErr := terminal.Read(buffer)
			if count > 0 {
				output.append(buffer[:count])
			}
			if readErr != nil {
				return
			}
		}
	}()

	waitPTYContains(t, command, output, "PTY workflow target line 290")
	writePTY(t, terminal, "\x1b[200~PTY_PASTE\nSECOND_LINE\x1b[201~")
	waitPTYContains(t, command, output, "PTY_PASTE")
	waitPTYContains(t, command, output, "SECOND_LINE")

	if err := pty.Setsize(terminal, &pty.Winsize{Cols: 100, Rows: 28}); err != nil {
		t.Fatalf("resize workflow PTY: %v", err)
	}
	waitPTYContains(t, command, output, "100x28")

	writePTY(t, terminal, "\x1b[<0;3;6M")
	writePTY(t, terminal, "\x1b[<32;16;6M")
	waitPTYContains(t, command, output, "SEL")
	writePTY(t, terminal, "\x1b[<0;16;6m")

	// Escape must be sent as separate terminal keys; adjacent ESC bytes are an
	// ambiguous Alt sequence in a real parser.
	mark := output.size()
	writePTY(t, terminal, "\x1b")
	waitPTYContainsAfter(t, command, output, mark, "NOSEL DRAFT")
	mark = output.size()
	writePTY(t, terminal, "\x1b")
	waitPTYContainsAfter(t, command, output, mark, "NOSEL EMPTY")
	attentionStarted := time.Now()
	writePTY(t, terminal, "/agent\r")
	waitPTYContains(t, command, output, "Agent threads")
	waitPTYContains(t, command, output, "beta builder")
	writePTY(t, terminal, "alpha scout\r")
	waitPTYContains(t, command, output, "inspect runtime")
	waitPTYContains(t, command, output, "Bash command")
	waitPTYContains(t, command, output, "make test")
	t.Logf("attention locate and first transcript: actions=3 elapsed=%s", time.Since(attentionStarted))
	writePTY(t, terminal, "a")
	waitPTYContains(t, command, output, "thread:@alpha scout")
	mark = output.size()
	writePTY(t, terminal, "/agent\rmain\r")
	waitPTYContainsAfter(t, command, output, mark, "thread:main")

	evictedStarted := time.Now()
	writePTY(t, terminal, "/agent\r")
	waitPTYContains(t, command, output, "Agent threads")
	writePTY(t, terminal, "gamma reviewer")
	waitPTYContains(t, command, output, "failed")
	waitPTYContains(t, command, output, "disk")
	writePTY(t, terminal, "\r")
	waitPTYContains(t, command, output, "failure explanation preserved in TUI")
	waitPTYContains(t, command, output, "thread:@gamma reviewer")
	t.Logf("failed evicted transcript retrieval: actions=3 elapsed=%s", time.Since(evictedStarted))
	mark = output.size()
	writePTY(t, terminal, "/agent\rmain\r")
	waitPTYContainsAfter(t, command, output, mark, "thread:main")

	writePTY(t, terminal, "\x03")
	waitPTYContains(t, command, output, "Request interrupted")
	waitPTYContains(t, command, output, "CANCEL")
	writePTY(t, terminal, "\x04")

	waitDone := make(chan error, 1)
	go func() { waitDone <- command.Wait() }()
	select {
	case waitErr := <-waitDone:
		if waitErr != nil {
			t.Fatalf("workflow helper failed: %v\n%s", waitErr, output.raw())
		}
	case <-time.After(15 * time.Second):
		_ = command.Process.Kill()
		<-waitDone
		t.Fatalf("workflow helper timed out\n%s", output.raw())
	}
	_ = terminal.Close()
	select {
	case <-readDone:
	case <-time.After(time.Second):
		t.Fatal("workflow PTY reader did not finish")
	}

	raw := output.raw()
	for _, sequence := range []string{
		"\x1b[?1049h", "\x1b[?1049l",
		"\x1b[?2004h", "\x1b[?2004l",
		"\x1b[?1002h", "\x1b[?1002l",
		"\x1b[?1006h", "\x1b[?1006l",
		"\x1b[?25h",
	} {
		if !strings.Contains(raw, sequence) {
			t.Fatalf("workflow terminal output missing cleanup %q\n%q", sequence, raw)
		}
	}
	cleanupIndex := strings.LastIndex(raw, "\x1b[?1049l")
	restoredIndex := strings.LastIndex(raw, "PTY_HELPER_RESTORED")
	if cleanupIndex < 0 || restoredIndex <= cleanupIndex {
		t.Fatalf("restore marker did not follow terminal cleanup: cleanup=%d marker=%d\n%q", cleanupIndex, restoredIndex, raw)
	}
}

func runTUIWorkflowHelper(t *testing.T) {
	t.Helper()
	app, catalog, details := newThreadNavigationTestApp(t)
	for index := range catalog.Threads {
		if catalog.Threads[index].ThreadID == "child-alpha" {
			catalog.Threads[index].Mode = engine.ThreadModeLiveAttach
			catalog.Threads[index].Status = engine.RuntimeThreadWaitingInput
			catalog.Threads[index].PermissionCount = 1
		}
	}
	alpha := details["agent-alpha"]
	alpha.Agent.Status = "waiting_input"
	alpha.Thread.Status = engine.RuntimeThreadWaitingInput
	details["agent-alpha"] = alpha
	startedAt := time.Date(2026, 7, 14, 1, 0, 0, 0, time.UTC)
	catalog.Threads = append(catalog.Threads, engine.RuntimeThreadCatalogEntry{
		ThreadID: "child-gamma", AgentID: "agent-gamma", Name: "gamma reviewer",
		Status: engine.RuntimeThreadFailed, Mode: engine.ThreadModeEvictedTranscript,
		StartedAt: startedAt,
	})
	details["agent-gamma"] = engine.AgentDetailSnapshot{
		Revision: 1,
		Agent: engine.RuntimeAgentSnapshot{
			AgentID: "agent-gamma", ThreadID: "child-gamma", Name: "gamma reviewer", Status: "failed",
			Error: "model request failed", TranscriptPath: "/tmp/agent-gamma.jsonl", OutputFile: "/tmp/agent-gamma.output",
		},
		Thread: engine.RuntimeThreadSnapshot{
			ThreadID: "child-gamma", AgentID: "agent-gamma", Status: engine.RuntimeThreadFailed,
			LastTerminal: &engine.RuntimeTerminalSnapshot{Reason: engine.TerminalModelError, Error: "model request failed"},
		},
		Messages: []engine.AgentDetailMessage{{
			ID: "gamma-system", Role: "system", Content: "failure explanation preserved in TUI", Completed: true,
		}},
		Output: "bounded output tail remains available", Storage: "evicted",
	}
	for index := 0; index < 300; index++ {
		app.chat.AppendSystem(fmt.Sprintf("PTY workflow target line %02d", index))
	}
	app.enqueueThreadAttention(threadAttentionRequest{
		ID: "pty-permission", ThreadID: "child-alpha", AgentID: "agent-alpha",
		Kind: threadAttentionPermission, Tool: "Bash", Input: `{"command":"make test"}`, Source: "prompter",
	})
	cancelled := false
	app.running = true
	app.cancelFn = func() { cancelled = true }
	app.sessionStart = time.Now()
	app.reducedMotion = true
	app.fullscreen = true
	app.mouseEnabled = true
	app.terminalCaps = terminalcap.Capabilities{
		Platform: "linux", Terminal: "wezterm", Interactive: true,
		FocusReporting: true, Mouse: true, BracketedPaste: true,
	}
	app.statusLineHook = func(left, _ string) (string, string) {
		marker := fmt.Sprintf(" %dx%d", app.width, app.height)
		if app.selection.HasSelection() {
			marker += " SEL"
		} else {
			marker += " NOSEL"
		}
		if app.textarea.Value() == "" {
			marker += " EMPTY"
		} else {
			marker += " DRAFT"
		}
		if cancelled {
			marker += " CANCEL"
		}
		return left + marker, "pty"
	}

	program := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion())
	app.SetProgram(program)
	if _, err := program.Run(); err != nil {
		t.Fatalf("run workflow TUI: %v", err)
	}
	fmt.Fprint(os.Stdout, "PTY_HELPER_RESTORED")
}

type lockedPTYOutput struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (o *lockedPTYOutput) append(value []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, _ = o.buffer.Write(value)
}

func (o *lockedPTYOutput) raw() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buffer.String()
}

func (o *lockedPTYOutput) size() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buffer.Len()
}

func (o *lockedPTYOutput) plainAfter(offset int) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	raw := o.buffer.String()
	if offset < 0 || offset > len(raw) {
		offset = 0
	}
	return xansi.Strip(raw[offset:])
}

func (o *lockedPTYOutput) plain() string {
	return xansi.Strip(o.raw())
}

func waitPTYContains(t *testing.T, command *exec.Cmd, output *lockedPTYOutput, needle string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(output.plain(), needle) {
			return
		}
		if command.ProcessState != nil && command.ProcessState.Exited() {
			t.Fatalf("workflow helper exited before %q\n%s", needle, output.raw())
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("wait for workflow output %q timed out\n%s", needle, output.raw())
}

func waitPTYContainsAfter(t *testing.T, command *exec.Cmd, output *lockedPTYOutput, offset int, needle string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(output.plainAfter(offset), needle) {
			return
		}
		if command.ProcessState != nil && command.ProcessState.Exited() {
			t.Fatalf("workflow helper exited before new output %q\n%s", needle, output.raw())
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("wait for new workflow output %q timed out\n%s", needle, output.raw())
}

func writePTY(t *testing.T, terminal *os.File, value string) {
	t.Helper()
	if _, err := terminal.Write([]byte(value)); err != nil {
		t.Fatalf("write workflow PTY input %q: %v", value, err)
	}
}
