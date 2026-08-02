package tools

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/abietic/yhc/engine/containment"
)

// ShellResult holds the output and metadata from a shell command execution.
type ShellResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	CWD      string
	Duration time.Duration
	TimedOut bool
	Canceled bool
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
	stdoutRC  io.ReadCloser
	stderrRC  io.ReadCloser
	stdout    *bufio.Reader
	stderr    *bufio.Reader
	mu        sync.Mutex
	cwd       string
	env       map[string]string
	running   bool
	shellID   string
	startedAt time.Time
	stderrBuf *stderrBuffer
	policy    *containment.Snapshot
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
	policy       *containment.Snapshot
	// beforeFirstPolicyCommitForTest lets white-box tests hold the gap between
	// the optimistic read and the authoritative write-lock commit. Production
	// code leaves it nil.
	beforeFirstPolicyCommitForTest func()
}

// NewShellManager creates a new shell manager with no active shells.
func NewShellManager() *ShellManager {
	return &ShellManager{
		shells:       make(map[string]*PersistentShell),
		defaultShell: "default",
	}
}

// NewShellManagerWithExecutionPolicy creates a manager pinned to one immutable
// execution identity before any persistent process can start.
func NewShellManagerWithExecutionPolicy(policy *containment.Snapshot) *ShellManager {
	if policy == nil || policy.Digest() == "" {
		panic("tools: shell execution policy must be valid")
	}
	return &ShellManager{
		shells:       make(map[string]*PersistentShell),
		defaultShell: "default",
		policy:       policy,
	}
}

// BindExecutionPolicy freezes the manager identity. A different digest is
// rejected even before first spawn so two roots cannot share and replace it.
func (m *ShellManager) BindExecutionPolicy(policy *containment.Snapshot) error {
	if m == nil || policy == nil || policy.Digest() == "" {
		return fmt.Errorf("shell execution policy must be valid")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.policy != nil && m.policy.Digest() != policy.Digest() {
		return fmt.Errorf("shell execution policy replacement rejected")
	}
	if m.policy == nil {
		m.policy = policy
	}
	if m.policy.Digest() != policy.Digest() {
		return fmt.Errorf("shell execution policy replacement rejected")
	}
	return nil
}

// ExecutionPolicyDigest returns the manager's immutable execution identity.
func (m *ShellManager) ExecutionPolicyDigest() string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.policy == nil {
		return ""
	}
	return m.policy.Digest()
}

// GetOrCreate returns an existing shell by ID or creates a new one.
func (m *ShellManager) GetOrCreate(id string) (*PersistentShell, error) {
	return m.GetOrCreateAt(id, "")
}

// GetOrCreateAt returns an existing shell by ID or creates a new one whose
// process starts in cwd. The working directory is only applied at creation so
// subsequent shell-local cd commands remain persistent.
func (m *ShellManager) GetOrCreateAt(id, cwd string) (*PersistentShell, error) {
	return m.getOrCreateAt(id, cwd, nil)
}

func (m *ShellManager) getOrCreateAt(
	id, cwd string,
	requested *containment.Snapshot,
) (*PersistentShell, error) {
	if id == "" {
		id = m.defaultShell
	}

	m.mu.RLock()
	policyUnbound := m.policy == nil
	beforePolicyCommit := m.beforeFirstPolicyCommitForTest
	if m.policy != nil && requested != nil && m.policy.Digest() != requested.Digest() {
		m.mu.RUnlock()
		return nil, fmt.Errorf("shell execution policy mismatch")
	}
	if shell, ok := m.shells[id]; ok {
		m.mu.RUnlock()
		return shell, nil
	}
	m.mu.RUnlock()
	if policyUnbound && beforePolicyCommit != nil {
		beforePolicyCommit()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.policy == nil {
		if requested == nil {
			requested = containment.DisabledCompatibilitySnapshot(cwd, containment.EntrypointEmbedded)
		}
		if requested == nil || requested.Digest() == "" {
			return nil, fmt.Errorf("shell execution policy unavailable")
		}
		m.policy = requested
	} else if requested != nil && m.policy.Digest() != requested.Digest() {
		return nil, fmt.Errorf("shell execution policy mismatch")
	}

	// Double-check after acquiring write lock
	if shell, ok := m.shells[id]; ok {
		return shell, nil
	}

	shell, err := m.startShell(id, cwd)
	if err != nil {
		return nil, fmt.Errorf("failed to start shell %q: %w", id, err)
	}
	m.shells[id] = shell
	return shell, nil
}

// startShell spawns a new bash process and wires up its stdin/stdout/stderr.
func (m *ShellManager) startShell(id, cwd string) (*PersistentShell, error) {
	cmd := exec.Command("bash", "--noediting", "--noprofile", "--norc")
	if cwd != "" {
		cmd.Dir = cwd
	}
	setProcessGroup(cmd)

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
		stdoutRC:  stdoutPipe,
		stderrRC:  stderrPipe,
		stdout:    bufio.NewReaderSize(stdoutPipe, 64*1024),
		stderr:    bufio.NewReaderSize(stderrPipe, 64*1024),
		cwd:       "",
		env:       make(map[string]string),
		running:   true,
		shellID:   id,
		policy:    m.policy,
		startedAt: time.Now(),
		stderrBuf: &stderrBuffer{},
	}

	// Drain stderr in background to prevent blocking
	go shell.drainStderr()

	// Get initial CWD
	shell.cwd = shell.getCWDUnsafe()

	return shell, nil
}

// ExecutionPolicyDigest returns the identity pinned before this shell spawned.
func (s *PersistentShell) ExecutionPolicyDigest() string {
	if s == nil || s.policy == nil {
		return ""
	}
	return s.policy.Digest()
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

// drainStderr reads stderr in background to prevent pipe blocking.
func (s *PersistentShell) drainStderr() {
	for {
		line, err := s.stderr.ReadString('\n')
		if line != "" {
			s.stderrBuf.append(strings.TrimRight(line, "\n\r"))
		}
		if err != nil {
			break
		}
	}
}

// getStderrBuffer returns collected stderr for a shell.
func (s *PersistentShell) getStderrBuffer() string {
	return s.stderrBuf.drain()
}

// Execute runs a command in the specified shell and returns the result.
// It uses sentinel markers to delimit command output and extract the exit code.
func (m *ShellManager) Execute(ctx context.Context, shellID, command string, timeout time.Duration) (*ShellResult, error) {
	return m.ExecuteAt(ctx, shellID, "", command, timeout)
}

// ExecuteAt runs a command in a persistent shell whose first generation starts
// in cwd. It never mutates the process-wide current directory.
func (m *ShellManager) ExecuteAt(ctx context.Context, shellID, cwd, command string, timeout time.Duration) (*ShellResult, error) {
	requested, _ := containment.FromContext(ctx)
	if shellID == "" {
		shellID = m.defaultShell
	}

	var shell *PersistentShell
	for {
		var err error
		shell, err = m.getOrCreateAt(shellID, cwd, requested)
		if err != nil {
			return nil, err
		}

		shell.mu.Lock()
		if shell.running && m.isCurrent(shellID, shell) {
			break
		}
		shell.mu.Unlock()
	}
	defer shell.mu.Unlock()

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
	shell.getStderrBuffer()

	// Write the command wrapped in sentinels
	// The end sentinel includes the exit code of the command
	wrappedCmd := fmt.Sprintf("echo '%s'; %s 2>&1; echo '%s'\"$?\"'___'\n",
		startMarker, command, endMarker)

	_, err := io.WriteString(shell.stdin, wrappedCmd)
	if err != nil {
		m.retireLocked(shellID, shell)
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
		var exitCode int
		var recentLines []string // ring buffer of last 5 lines
		lineCount := 0           // total lines seen
		lastEmit := time.Now()   // throttle progress emission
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
	var exitCode int
	timedOut := false
	canceled := false

	select {
	case <-ctx.Done():
		if ctx.Err() == context.DeadlineExceeded {
			timedOut = true
			output = "(command timed out)"
		} else {
			canceled = true
			output = "(command canceled)"
		}
		m.retireLocked(shellID, shell)
		<-resultCh
	case res := <-resultCh:
		if res.err != nil {
			m.retireLocked(shellID, shell)
			return nil, fmt.Errorf("read from shell: %w", res.err)
		}
		output = res.output
		exitCode = res.exitCode
	}

	duration := time.Since(start)

	// Get updated CWD after command execution (only if not timed out)
	currentCWD := shell.cwd
	if !timedOut && shell.running {
		currentCWD = shell.getCWDUnsafe()
		shell.cwd = currentCWD
	}

	// Collect stderr
	stderr := shell.getStderrBuffer()

	return &ShellResult{
		Stdout:   output,
		Stderr:   stderr,
		ExitCode: exitCode,
		CWD:      currentCWD,
		Duration: duration,
		TimedOut: timedOut,
		Canceled: canceled,
	}, nil
}

// isCurrent reports whether shell is still the manager's active generation for id.
func (m *ShellManager) isCurrent(id string, shell *PersistentShell) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.shells[id] == shell
}

// retireLocked removes and terminates a shell generation. The caller must hold
// shell.mu so no other command can use the process while it is being retired.
func (m *ShellManager) retireLocked(id string, shell *PersistentShell) {
	m.mu.Lock()
	if m.shells[id] == shell {
		delete(m.shells, id)
	}
	m.mu.Unlock()

	if !shell.running {
		return
	}
	shell.running = false
	_ = shell.stdin.Close()
	killProcessGroup(shell.cmd)
	_ = shell.stdoutRC.Close()
	_ = shell.stderrRC.Close()
	_ = shell.cmd.Wait()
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
	killProcessGroup(shell.cmd)
	_ = shell.stdoutRC.Close()
	_ = shell.stderrRC.Close()

	_ = shell.cmd.Wait()

	return nil
}

// ListShells returns metadata about all active shell sessions.
func (m *ShellManager) ListShells() []ShellInfo {
	m.mu.RLock()
	shells := make([]*PersistentShell, 0, len(m.shells))
	for _, shell := range m.shells {
		shells = append(shells, shell)
	}
	m.mu.RUnlock()

	infos := make([]ShellInfo, 0, len(shells))
	for _, shell := range shells {
		shell.mu.Lock()
		infos = append(infos, ShellInfo{
			ID:        shell.shellID,
			CWD:       shell.cwd,
			Running:   shell.running,
			StartedAt: shell.startedAt,
		})
		shell.mu.Unlock()
	}
	return infos
}
