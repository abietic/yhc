package tools

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
)

// ShellResult holds the output and metadata from a shell command execution.
type ShellResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	CWD      string
	Duration time.Duration
	TimedOut bool
}

// ShellInfo provides metadata about a running shell session.
type ShellInfo struct {
	ID        string
	CWD       string
	Running   bool
	StartedAt time.Time
}

// PersistentShell represents a long-lived shell process that accepts
// multiple commands over its lifetime via stdin/stdout.
type PersistentShell struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    *bufio.Reader
	stderr    *bufio.Reader
	mu        sync.Mutex
	cwd       string
	env       map[string]string
	running   bool
	shellID   string
	startedAt time.Time
}

// UpdateCWD sends a pwd command to the shell and returns the current directory.
func (s *PersistentShell) UpdateCWD() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return s.cwd
	}

	sentinel := uuid.New().String()
	startMarker := fmt.Sprintf("___SENTINEL_START_%s___", sentinel)
	endMarker := fmt.Sprintf("___SENTINEL_END_%s_", sentinel)

	cmd := fmt.Sprintf("echo '%s'; pwd; echo '%s'\"$?\"'___'\n", startMarker, endMarker)
	_, err := io.WriteString(s.stdin, cmd)
	if err != nil {
		return s.cwd
	}

	// Read until we find the end sentinel
	inOutput := false
	var output strings.Builder
	for {
		line, err := s.stdout.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimRight(line, "\n\r")

		if strings.Contains(line, startMarker) {
			inOutput = true
			continue
		}
		if strings.Contains(line, endMarker) {
			break
		}
		if inOutput {
			output.WriteString(line)
		}
	}

	if result := strings.TrimSpace(output.String()); result != "" {
		s.cwd = result
	}
	return s.cwd
}

// ShellManager manages multiple persistent shell sessions.
type ShellManager struct {
	shells       map[string]*PersistentShell
	mu           sync.RWMutex
	defaultShell string
}

// NewShellManager creates a new shell manager with no active shells.
func NewShellManager() *ShellManager {
	return &ShellManager{
		shells:       make(map[string]*PersistentShell),
		defaultShell: "default",
	}
}

// GetOrCreate returns an existing shell by ID or creates a new one.
func (m *ShellManager) GetOrCreate(id string) (*PersistentShell, error) {
	if id == "" {
		id = m.defaultShell
	}

	m.mu.RLock()
	if shell, ok := m.shells[id]; ok && shell.running {
		m.mu.RUnlock()
		return shell, nil
	}
	m.mu.RUnlock()

	m.mu.Lock()
	defer m.mu.Unlock()

	// Double-check after acquiring write lock
	if shell, ok := m.shells[id]; ok && shell.running {
		return shell, nil
	}

	shell, err := m.startShell(id)
	if err != nil {
		return nil, fmt.Errorf("failed to start shell %q: %w", id, err)
	}
	m.shells[id] = shell
	return shell, nil
}

// startShell spawns a new bash process and wires up its stdin/stdout/stderr.
func (m *ShellManager) startShell(id string) (*PersistentShell, error) {
	cmd := exec.Command("bash", "--noediting", "--noprofile", "--norc")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}

	shell := &PersistentShell{
		cmd:       cmd,
		stdin:     stdinPipe,
		stdout:    bufio.NewReaderSize(stdoutPipe, 64*1024),
		stderr:    bufio.NewReaderSize(stderrPipe, 64*1024),
		cwd:       "",
		env:       make(map[string]string),
		running:   true,
		shellID:   id,
		startedAt: time.Now(),
	}

	// Drain stderr in background to prevent blocking
	go shell.drainStderr()

	// Get initial CWD
	shell.cwd = shell.getCWDUnsafe()

	return shell, nil
}

// getCWDUnsafe reads the current working directory without locking.
// Caller must hold shell.mu or ensure exclusive access.
func (s *PersistentShell) getCWDUnsafe() string {
	sentinel := uuid.New().String()
	startMarker := fmt.Sprintf("___SENTINEL_START_%s___", sentinel)
	endMarker := fmt.Sprintf("___SENTINEL_END_%s_", sentinel)

	cmd := fmt.Sprintf("echo '%s'; pwd; echo '%s'\"0\"'___'\n", startMarker, endMarker)
	_, err := io.WriteString(s.stdin, cmd)
	if err != nil {
		return ""
	}

	inOutput := false
	var output strings.Builder
	for {
		line, err := s.stdout.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimRight(line, "\n\r")
		if strings.Contains(line, startMarker) {
			inOutput = true
			continue
		}
		if strings.Contains(line, endMarker) {
			break
		}
		if inOutput {
			output.WriteString(line)
		}
	}
	return strings.TrimSpace(output.String())
}

// stderrBuffer collects stderr lines from the shell process.
type stderrBuffer struct {
	mu    sync.Mutex
	lines []string
}

func (b *stderrBuffer) append(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = append(b.lines, line)
}

func (b *stderrBuffer) drain() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	result := strings.Join(b.lines, "\n")
	b.lines = b.lines[:0]
	return result
}

var shellStderrBuffers sync.Map // shellID -> *stderrBuffer

// drainStderr reads stderr in background to prevent pipe blocking.
func (s *PersistentShell) drainStderr() {
	buf := &stderrBuffer{}
	shellStderrBuffers.Store(s.shellID, buf)
	for {
		line, err := s.stderr.ReadString('\n')
		if line != "" {
			buf.append(strings.TrimRight(line, "\n\r"))
		}
		if err != nil {
			break
		}
	}
}

// getStderrBuffer returns collected stderr for a shell.
func getStderrBuffer(shellID string) string {
	if val, ok := shellStderrBuffers.Load(shellID); ok {
		return val.(*stderrBuffer).drain()
	}
	return ""
}

// Execute runs a command in the specified shell and returns the result.
// It uses sentinel markers to delimit command output and extract the exit code.
func (m *ShellManager) Execute(ctx context.Context, shellID string, command string, timeout time.Duration) (*ShellResult, error) {
	if shellID == "" {
		shellID = m.defaultShell
	}

	shell, err := m.GetOrCreate(shellID)
	if err != nil {
		return nil, err
	}

	shell.mu.Lock()
	defer shell.mu.Unlock()

	if !shell.running {
		return nil, fmt.Errorf("shell %q is not running", shellID)
	}

	// Create a context with timeout if specified
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	start := time.Now()

	// Generate unique sentinel markers for this execution
	sentinel := uuid.New().String()
	startMarker := fmt.Sprintf("___SENTINEL_START_%s___", sentinel)
	endMarker := fmt.Sprintf("___SENTINEL_END_%s_", sentinel)

	// Drain any existing stderr before our command
	getStderrBuffer(shellID)

	// Write the command wrapped in sentinels
	// The end sentinel includes the exit code of the command
	wrappedCmd := fmt.Sprintf("echo '%s'; %s 2>&1; echo '%s'\"$?\"'___'\n",
		startMarker, command, endMarker)

	_, err = io.WriteString(shell.stdin, wrappedCmd)
	if err != nil {
		shell.running = false
		return nil, fmt.Errorf("write to shell: %w", err)
	}

	// Read output between sentinels using a dedicated goroutine that
	// terminates cleanly once the end sentinel is found.
	type readResult struct {
		output   string
		exitCode int
		err      error
	}
	resultCh := make(chan readResult, 1)

	// Extract progress callback for streaming shell output to TUI
	progressFn, _ := ctx.Value(progressKeyType{}).(func(ToolProgressEvent))

	go func() {
		var output strings.Builder
		inOutput := false
		exitCode := 0
		var recentLines []string      // ring buffer of last 5 lines
		lineCount := 0                // total lines seen
		lastEmit := time.Now()        // throttle progress emission
		const emitInterval = 500 * time.Millisecond
		const maxRecent = 5

		for {
			line, readErr := shell.stdout.ReadString('\n')
			if line != "" {
				line = strings.TrimRight(line, "\n\r")

				if strings.Contains(line, startMarker) {
					inOutput = true
					continue
				}

				if strings.Contains(line, endMarker) {
					exitCode = parseExitCode(line, endMarker)
					resultCh <- readResult{output: output.String(), exitCode: exitCode}
					return
				}

				if inOutput {
					if output.Len() > 0 {
						output.WriteByte('\n')
					}
					output.WriteString(line)
					lineCount++

					// Track recent lines for progress display
					if len(recentLines) >= maxRecent {
						recentLines = recentLines[1:]
					}
					recentLines = append(recentLines, line)

					// Emit progress at intervals (throttled)
					if progressFn != nil && time.Since(lastEmit) >= emitInterval {
						progressFn(ToolProgressEvent{
							ToolName: "Bash",
							Content:  fmt.Sprintf("[%d lines] %s", lineCount, strings.Join(recentLines, "\n")),
						})
						lastEmit = time.Now()
					}
				}
			}

			if readErr != nil {
				resultCh <- readResult{err: readErr}
				return
			}
		}
	}()

	// Wait for either result or context cancellation.
	var output string
	exitCode := 0
	timedOut := false

	select {
	case <-ctx.Done():
		timedOut = true
		output = "(command timed out)"
	case res := <-resultCh:
		if res.err != nil {
			shell.running = false
			return nil, fmt.Errorf("read from shell: %w", res.err)
		}
		output = res.output
		exitCode = res.exitCode
	}

	duration := time.Since(start)

	// Get updated CWD after command execution (only if not timed out)
	cwd := shell.cwd
	if !timedOut && shell.running {
		cwd = shell.getCWDUnsafe()
		shell.cwd = cwd
	}

	// Collect stderr
	stderr := getStderrBuffer(shellID)

	return &ShellResult{
		Stdout:   output,
		Stderr:   stderr,
		ExitCode: exitCode,
		CWD:      cwd,
		Duration: duration,
		TimedOut: timedOut,
	}, nil
}

// parseExitCode extracts the exit code from the end sentinel line.
// Expected format: ___SENTINEL_END_<uuid>_<exitcode>___
func parseExitCode(line, endMarker string) int {
	idx := strings.Index(line, endMarker)
	if idx < 0 {
		return -1
	}
	// endMarker is "___SENTINEL_END_<uuid>_", remaining is "<exitcode>___"
	rest := line[idx+len(endMarker):]
	// Strip trailing "___"
	rest = strings.TrimSuffix(rest, "___")
	rest = strings.TrimSpace(rest)

	code := 0
	for _, ch := range rest {
		if ch >= '0' && ch <= '9' {
			code = code*10 + int(ch-'0')
		} else {
			break
		}
	}
	return code
}

// Kill terminates a specific shell session.
func (m *ShellManager) Kill(id string) error {
	if id == "" {
		id = m.defaultShell
	}

	m.mu.Lock()
	shell, ok := m.shells[id]
	if ok {
		delete(m.shells, id)
	}
	m.mu.Unlock()

	if !ok {
		return fmt.Errorf("shell %q not found", id)
	}

	return killShell(shell)
}

// KillAll terminates all active shell sessions.
func (m *ShellManager) KillAll() error {
	m.mu.Lock()
	shells := make([]*PersistentShell, 0, len(m.shells))
	for _, shell := range m.shells {
		shells = append(shells, shell)
	}
	m.shells = make(map[string]*PersistentShell)
	m.mu.Unlock()

	var firstErr error
	for _, shell := range shells {
		if err := killShell(shell); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// killShell closes stdin and sends SIGKILL to the shell process.
func killShell(shell *PersistentShell) error {
	shell.mu.Lock()
	defer shell.mu.Unlock()

	if !shell.running {
		return nil
	}
	shell.running = false

	// Close stdin to signal EOF
	_ = shell.stdin.Close()

	// Kill the process group
	if shell.cmd.Process != nil {
		// Kill the process group to ensure all children are terminated
		_ = syscall.Kill(-shell.cmd.Process.Pid, syscall.SIGKILL)
	}

	// Wait for the process to exit (with a short timeout)
	done := make(chan error, 1)
	go func() {
		done <- shell.cmd.Wait()
	}()

	select {
	case <-done:
		// Process exited
	case <-time.After(5 * time.Second):
		// Force kill if wait times out
		if shell.cmd.Process != nil {
			_ = shell.cmd.Process.Kill()
		}
	}

	// Cleanup stderr buffer
	shellStderrBuffers.Delete(shell.shellID)

	return nil
}

// ListShells returns metadata about all active shell sessions.
func (m *ShellManager) ListShells() []ShellInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	infos := make([]ShellInfo, 0, len(m.shells))
	for _, shell := range m.shells {
		infos = append(infos, ShellInfo{
			ID:        shell.shellID,
			CWD:       shell.cwd,
			Running:   shell.running,
			StartedAt: shell.startedAt,
		})
	}
	return infos
}
