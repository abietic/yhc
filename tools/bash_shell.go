package tools

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abietic/yhc/engine/containment"
	"github.com/google/uuid"
)

// ErrSandboxBindingExpired reports that the exact Guest authority admitted by
// policy no longer matches the execution target at submission time.
var ErrSandboxBindingExpired = errors.New("sandbox_binding_expired")

// Preserve the bounded shell diagnostic and the underlying I/O error.
type shellReceiptError struct{ error }

func (e shellReceiptError) Unwrap() []error { return []error{ErrToolResultUnknown, e.error} }

// ShellResult holds the output and metadata from a shell command execution.
type ShellResult struct {
	// An interrupted wait for a shell slot never submitted the command.
	unconfirmed bool
	Stdout      string
	Stderr      string
	ExitCode    int
	CWD         string
	Duration    time.Duration
	TimedOut    bool
	Canceled    bool
	Truncated   bool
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
	stopOnce  sync.Once
	stopping  chan struct{}
	cwd       string
	env       map[string]string
	shellID   string
	startedAt time.Time
	stderrBuf *stderrBuffer
	policy    *containment.Snapshot
	binding   *containment.Binding
	outputMax int64

	commandSlot chan struct{} // serializes the shell protocol and CWD access
}

func (s *PersistentShell) acquireCommandSlot(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case s.commandSlot <- struct{}{}:
	}
	if ctx.Err() != nil {
		s.releaseCommandSlot()
		return false
	}
	return true
}

func (s *PersistentShell) releaseCommandSlot() {
	<-s.commandSlot
}

// UpdateCWD sends a pwd command to the shell and returns the current directory.
func (s *PersistentShell) UpdateCWD() string {
	s.commandSlot <- struct{}{}
	defer s.releaseCommandSlot()

	if s.isStopping() {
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
	shells          map[string]*PersistentShell
	backgroundOwner string
	mu              sync.RWMutex
	defaultShell    string
	policy          *containment.Snapshot
	binding         *containment.Binding
	bindingDigest   string
	executionProof  containment.ExecutionProof
	start           func(*exec.Cmd) error
	// captureRootIdentityForTest supplies a platform-neutral root identity
	// oracle to white-box tests. Production uses the selected platform adapter.
	captureRootIdentityForTest func(string) (containment.RootIdentity, error)
	// beforeGuestStartForTest holds the final identity check immediately before
	// exec.Cmd.Start. Production code leaves it nil.
	beforeGuestStartForTest func()
	// beforeGuestCommandSubmissionForTest holds the last revalidation boundary
	// before a command is written to an already-running Guest shell.
	beforeGuestCommandSubmissionForTest func()
	// beforeFirstPolicyCommitForTest lets white-box tests hold the gap between
	// the optimistic read and the authoritative write-lock commit. Production
	// code leaves it nil.
	beforeFirstPolicyCommitForTest func()
}

func (m *ShellManager) captureGuestRootIdentity(path string) (containment.RootIdentity, error) {
	if capture := m.captureRootIdentityForTest; capture != nil {
		return capture(path)
	}
	return containment.CaptureRootIdentity(path)
}

func (m *ShellManager) revalidateGuestRootIdentity(identity containment.RootIdentity) error {
	if m.captureRootIdentityForTest == nil {
		return containment.RevalidateRootIdentity(identity)
	}
	if identity.Path == "" || identity.Device == 0 || identity.Inode == 0 {
		return fmt.Errorf("guest root identity invalid")
	}
	current, err := m.captureGuestRootIdentity(identity.Path)
	if err != nil || current != identity {
		return fmt.Errorf("guest root identity changed")
	}
	return nil
}

// NewShellManager creates a new shell manager with no active shells.
func NewShellManager() *ShellManager {
	return &ShellManager{
		shells:          make(map[string]*PersistentShell),
		backgroundOwner: uuid.NewString(),
		defaultShell:    "default",
	}
}

func validateGuestBindingForShell(binding *containment.Binding) (containment.ExecutionProof, error) {
	if binding == nil || binding.ProcessClass() != containment.ProcessClassGuest || binding.Digest() == "" || binding.Policy() == nil {
		return containment.ExecutionProof{}, fmt.Errorf("shell guest binding must be valid")
	}
	if binding.Availability() == containment.BindingAvailable && containment.IsContainedAdapter(binding.AdapterFamily()) {
		spec := binding.Policy().Spec()
		if spec.Root.Path == "" || spec.Root.Device == 0 || spec.Root.Inode == 0 || spec.Descendants.Mode != containment.DescendantCleanupRequired || spec.Resources.WallTimeMillis <= 0 || spec.Resources.OutputBytes <= 0 {
			return containment.ExecutionProof{}, fmt.Errorf("shell guest policy is incomplete")
		}
		runtime := containment.AxisRootIdentity | containment.AxisDescendantCleanup | containment.AxisWallTime | containment.AxisOutput
		proof, err := containment.NewExecutionProof(binding, runtime)
		if err != nil || proof.RuntimeAxes != runtime || proof.Enforced != binding.AdapterAxes()|runtime {
			return containment.ExecutionProof{}, fmt.Errorf("shell guest execution proof unavailable")
		}
		return proof, nil
	}
	return containment.ExecutionProof{}, nil
}

// NewShellManagerWithGuestBinding pins an immutable Guest binding. An
// unavailable binding remains composable but fails closed on its first spawn.
func NewShellManagerWithGuestBinding(binding *containment.Binding) (*ShellManager, error) {
	proof, err := validateGuestBindingForShell(binding)
	if err != nil {
		return nil, err
	}
	return &ShellManager{shells: make(map[string]*PersistentShell), backgroundOwner: uuid.NewString(), defaultShell: "default", policy: binding.Policy(), binding: binding, bindingDigest: binding.Digest(), executionProof: proof}, nil
}

// BindGuestBinding atomically pins the first Guest binding and rejects replacement.
func (m *ShellManager) BindGuestBinding(binding *containment.Binding) error {
	return m.bindGuestBinding(binding, false)
}

// BindFreshGuestBinding claims an initialized, unused manager returned by a
// session factory. A rejected claim leaves the existing owner untouched.
func (m *ShellManager) BindFreshGuestBinding(binding *containment.Binding) error {
	return m.bindGuestBinding(binding, true)
}

func (m *ShellManager) bindGuestBinding(binding *containment.Binding, fresh bool) error {
	proof, err := validateGuestBindingForShell(binding)
	if m == nil || err != nil {
		return fmt.Errorf("shell guest binding must be valid")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if fresh && (m.shells == nil || m.binding != nil || m.policy != nil || len(m.shells) != 0) {
		return fmt.Errorf("shell constructor must return a fresh, unbound manager")
	}
	if m.binding != nil && m.binding.Digest() != binding.Digest() {
		return fmt.Errorf("shell guest binding replacement rejected")
	}
	if m.policy != nil && m.policy.Digest() != binding.PolicyDigest() {
		return fmt.Errorf("shell execution policy mismatch")
	}
	m.binding, m.bindingDigest, m.policy, m.executionProof = binding, binding.Digest(), binding.Policy(), proof
	return nil
}

func (m *ShellManager) GuestExecutionProof() containment.ExecutionProof {
	if m == nil {
		return containment.ExecutionProof{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.executionProof
}

// GuestExecutionIdentity returns a detached Guest containment projection. It
// never exposes the manager's pinned binding.
func (m *ShellManager) GuestExecutionIdentity() (containment.ExecutionIdentity, error) {
	if m == nil {
		return containment.ExecutionIdentity{}, fmt.Errorf("shell guest binding must be valid")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return containment.ExecutionIdentityFor(m.binding, m.executionProof)
}

// RevalidateGuestExecutionIdentity returns the current detached identity only
// when its bound workspace object still matches the host filesystem.
func (m *ShellManager) RevalidateGuestExecutionIdentity() (containment.ExecutionIdentity, error) {
	identity, err := m.GuestExecutionIdentity()
	if err != nil {
		return containment.ExecutionIdentity{}, err
	}
	if identity.Availability == containment.BindingAvailable && containment.IsContainedAdapter(identity.Adapter) {
		if err := m.revalidateGuestRootIdentity(identity.Root); err != nil {
			return containment.ExecutionIdentity{}, fmt.Errorf("guest root identity changed")
		}
	}
	return identity, nil
}

func (m *ShellManager) GuestBindingDigest() string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.bindingDigest
}

// NewShellManagerWithExecutionPolicy creates a manager pinned to one immutable
// execution identity before any persistent process can start.
func NewShellManagerWithExecutionPolicy(policy *containment.Snapshot) *ShellManager {
	if policy == nil || policy.Digest() == "" {
		panic("tools: shell execution policy must be valid")
	}
	return &ShellManager{
		shells:          make(map[string]*PersistentShell),
		backgroundOwner: uuid.NewString(),
		defaultShell:    "default",
		policy:          policy,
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
	var cmd *exec.Cmd
	var binding *containment.Binding
	var outputMax int64
	if m.binding != nil {
		binding = m.binding
		if binding.Availability() != containment.BindingAvailable {
			return nil, fmt.Errorf("shell guest binding unavailable")
		}
		spec := binding.Policy().Spec()
		if cwd == "" {
			cwd = spec.CWD
		}
		executable := "bash"
		if containment.IsContainedAdapter(binding.AdapterFamily()) {
			if err := m.revalidateGuestRootIdentity(spec.Root); err != nil {
				return nil, ErrSandboxBindingExpired
			}
			requestedRoot, err := m.captureGuestRootIdentity(cwd)
			if err != nil || requestedRoot != spec.Root {
				return nil, fmt.Errorf("shell guest working directory rejected")
			}
			cwd = spec.CWD
			executable = "/bin/bash"
			outputMax = spec.Resources.OutputBytes
		}
		env := append([]string(nil), os.Environ()...)
		request := containment.SpawnRequest{Binding: binding, Executable: executable, Args: []string{"--noediting", "--noprofile", "--norc"}, Dir: cwd, Env: env}
		spawn, err := binding.Prepare(context.Background(), request)
		if err != nil || spawn.BindingDigest != m.bindingDigest || spawn.Dir != cwd || !equalStringSlices(spawn.Env, env) {
			closeSpawnExtraFiles(spawn.ExtraFiles)
			return nil, fmt.Errorf("shell guest binding preparation rejected")
		}
		// Persistent shells outlive individual tool calls. Their lifecycle is
		// owned explicitly by Kill/KillAll, so do not bind them to a request
		// context that could kill only the process-group leader.
		cmd = exec.CommandContext(context.Background(), spawn.Path, spawn.Args...)
		cmd.Dir, cmd.Env = spawn.Dir, append([]string(nil), spawn.Env...)
		cmd.ExtraFiles = spawn.ExtraFiles
		defer closeSpawnExtraFiles(spawn.ExtraFiles)
	} else {
		cmd = exec.CommandContext(context.Background(), "bash", "--noediting", "--noprofile", "--norc")
		if cwd != "" {
			cmd.Dir = cwd
		}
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

	if binding != nil {
		if beforeStart := m.beforeGuestStartForTest; beforeStart != nil {
			beforeStart()
		}
		if m.binding != binding || binding.Digest() != m.bindingDigest {
			return nil, ErrSandboxBindingExpired
		}
		if containment.IsContainedAdapter(binding.AdapterFamily()) {
			if err := m.revalidateGuestRootIdentity(binding.Policy().Spec().Root); err != nil {
				return nil, ErrSandboxBindingExpired
			}
		}
	}
	start := m.start
	if start == nil {
		start = (*exec.Cmd).Start
	}
	if err := start(cmd); err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}

	shell := &PersistentShell{
		cmd:       cmd,
		stdin:     stdinPipe,
		stdoutRC:  stdoutPipe,
		stderrRC:  stderrPipe,
		stdout:    bufio.NewReaderSize(stdoutPipe, 64*1024),
		stderr:    bufio.NewReaderSize(stderrPipe, 64*1024),
		cwd:       cwd,
		env:       make(map[string]string),
		stopping:  make(chan struct{}),
		shellID:   id,
		policy:    m.policy,
		binding:   binding,
		outputMax: outputMax,
		startedAt: time.Now(),
		stderrBuf: &stderrBuffer{max: outputMax},

		commandSlot: make(chan struct{}, 1),
	}

	// Drain stderr in background to prevent blocking
	go shell.drainStderr()

	// Guest creation is already pinned to policy CWD; avoid an extra unbounded
	// protocol round trip before the WallTime clock exists.
	if binding == nil {
		shell.cwd = shell.getCWDUnsafe()
	}

	return shell, nil
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func closeSpawnExtraFiles(files []*os.File) {
	for _, file := range files {
		if file != nil {
			_ = file.Close()
		}
	}
}

// ExecutionPolicyDigest returns the identity pinned before this shell spawned.
func (s *PersistentShell) ExecutionPolicyDigest() string {
	if s == nil || s.policy == nil {
		return ""
	}
	return s.policy.Digest()
}

// getCWDUnsafe reads the current working directory without locking.
// Caller must hold the command slot or ensure exclusive access.
func (s *PersistentShell) getCWDUnsafe() string {
	sentinel := uuid.New().String()
	startMarker := fmt.Sprintf("___SENTINEL_START_%s___", sentinel)
	endMarker := fmt.Sprintf("___SENTINEL_END_%s_", sentinel)

	cmd := fmt.Sprintf("builtin printf '%%s\\n' '%s'; builtin pwd; builtin printf '%%s0___\\n' '%s'\n", startMarker, endMarker)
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

// stderrBuffer is a byte-bounded collector; it deliberately does not retain a
// line slice per fragment, so empty-line floods cannot grow its metadata.
type stderrBuffer struct {
	mu        sync.Mutex
	max       int64
	data      strings.Builder
	truncated bool
}

func (b *stderrBuffer) append(fragment string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.max <= 0 {
		b.data.WriteString(fragment)
		return
	}
	remaining := b.max - int64(b.data.Len())
	if remaining <= 0 {
		b.truncated = true
		return
	}
	if int64(len(fragment)) > remaining {
		fragment = fragment[:remaining]
		b.truncated = true
	}
	b.data.WriteString(fragment)
}

func (b *stderrBuffer) drain() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	result, truncated := b.data.String(), b.truncated
	b.data.Reset()
	b.truncated = false
	return result, truncated
}

// drainStderr reads stderr in background to prevent pipe blocking.
func (s *PersistentShell) drainStderr() {
	for {
		fragment, err := readShellFragment(s.stderr)
		if fragment != "" {
			s.stderrBuf.append(fragment)
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			break
		}
	}
}

// getStderrBuffer returns collected stderr for a shell.
func (s *PersistentShell) getStderrBuffer() (string, bool) {
	return s.stderrBuf.drain()
}

// readShellFragment never asks bufio to allocate an unbounded line. ErrBufferFull
// returns a bounded fragment; callers continue until the protocol sentinel.
func readShellFragment(reader *bufio.Reader) (string, error) {
	fragment, err := reader.ReadSlice('\n')
	return string(fragment), err
}

// readAvailableShellFragment waits for the first byte, then releases already
// buffered output without waiting for a line delimiter or a full buffer.
func readAvailableShellFragment(reader *bufio.Reader) (string, error) {
	if _, err := reader.Peek(1); err != nil {
		return "", err
	}
	fragment, _ := reader.Peek(reader.Buffered())
	if end := bytes.IndexByte(fragment, '\n'); end >= 0 {
		fragment = fragment[:end+1]
	}
	output := string(fragment)
	_, err := reader.Discard(len(fragment))
	return output, err
}

func appendBoundedShellOutput(output *strings.Builder, max int64, fragment string, truncated *bool) {
	if fragment == "" {
		return
	}
	if max <= 0 {
		output.WriteString(fragment)
		return
	}
	remaining := max - int64(output.Len())
	if remaining <= 0 {
		*truncated = true
		return
	}
	if int64(len(fragment)) > remaining {
		fragment = fragment[:remaining]
		*truncated = true
	}
	output.WriteString(fragment)
}

// shellOutputBeforePartialMarker releases bytes held for the delimiter scan
// without exposing the beginning of an unfinished shell control marker.
func shellOutputBeforePartialMarker(window, marker string) string {
	for offset := range len(window) {
		if strings.HasPrefix(marker, window[offset:]) {
			return window[:offset]
		}
	}
	return window
}

// normalizeShellOutput preserves the historical line-oriented Bash result:
// CRLF becomes LF and exactly one terminal line delimiter is omitted.
func normalizeShellOutput(raw string) string {
	parts := strings.Split(raw, "\n")
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for index := range parts {
		parts[index] = strings.TrimRight(parts[index], "\r")
	}
	return strings.Join(parts, "\n")
}

const maxShellProtocolBytes = 16 * 1024

func readShellProtocol(reader *bufio.Reader, initial, endMarker string) (string, int, error) {
	protocol := initial
	for {
		if index := strings.Index(protocol, endMarker); index >= 0 {
			rest := protocol[index+len(endMarker):]
			if terminator := strings.Index(rest, "___"); terminator >= 0 {
				code, err := strconv.ParseUint(rest[:terminator], 10, 8)
				if err != nil {
					return "", 0, errors.New("invalid shell exit status")
				}
				return protocol[:index], int(code), nil
			}
		}
		if len(protocol) >= maxShellProtocolBytes {
			return "", 0, fmt.Errorf("shell terminal protocol exceeded limit")
		}
		fragment, err := readShellFragment(reader)
		if len(protocol)+len(fragment) > maxShellProtocolBytes {
			return "", 0, fmt.Errorf("shell terminal protocol exceeded limit")
		}
		protocol += fragment
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return "", 0, fmt.Errorf("shell terminal protocol incomplete")
		}
	}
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
		if err := ctx.Err(); err != nil {
			return shellInterruptedBeforeSubmission(err), nil
		}
		var err error
		shell, err = m.getOrCreateAt(shellID, cwd, requested)
		if err != nil {
			return nil, err
		}

		if !shell.acquireCommandSlot(ctx) {
			return shellInterruptedBeforeSubmission(ctx.Err()), nil
		}
		if !shell.isStopping() && m.isCurrent(shellID, shell) {
			break
		}
		shell.releaseCommandSlot()
	}
	defer shell.releaseCommandSlot()
	return m.executeLocked(ctx, shell, command, timeout, nil)
}

func shellInterruptedBeforeSubmission(err error) *ShellResult {
	if errors.Is(err, context.DeadlineExceeded) {
		return &ShellResult{Stdout: "(command timed out)", TimedOut: true}
	}
	return &ShellResult{Stdout: "(command canceled)", Canceled: true}
}

// executeBackground runs only on the shell allocated for this background
// handle. A stopped handle must never create a replacement generation.
func (m *ShellManager) executeBackground(ctx context.Context, shell *PersistentShell, command string, timeout time.Duration, observeOutput func(string)) (*ShellResult, error) {
	if !shell.acquireCommandSlot(ctx) {
		return shellInterruptedBeforeSubmission(ctx.Err()), nil
	}
	defer shell.releaseCommandSlot()
	if shell.isStopping() || !m.isCurrent(shell.shellID, shell) {
		return &ShellResult{Canceled: true, CWD: shell.cwd}, nil
	}
	return m.executeLocked(ctx, shell, command, timeout, observeOutput)
}

func (m *ShellManager) executeLocked(ctx context.Context, shell *PersistentShell, command string, timeout time.Duration, observeOutput func(string)) (*ShellResult, error) {
	shellID := shell.shellID
	if shell.binding != nil {
		if shell.binding.Digest() != m.GuestBindingDigest() {
			m.retireLocked(shellID, shell)
			return nil, ErrSandboxBindingExpired
		}
		if containment.IsContainedAdapter(shell.binding.AdapterFamily()) && m.revalidateGuestRootIdentity(shell.binding.Policy().Spec().Root) != nil {
			m.retireLocked(shellID, shell)
			return nil, ErrSandboxBindingExpired
		}
	}

	// Create a context with timeout if specified
	if shell.binding != nil && containment.IsContainedAdapter(shell.binding.AdapterFamily()) {
		limit := time.Duration(shell.binding.Policy().Spec().Resources.WallTimeMillis) * time.Millisecond
		if timeout <= 0 || timeout > limit {
			timeout = limit
		}
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	start := time.Now()

	// Generate unique sentinel markers for this execution
	sentinel := uuid.New().String()
	startMarker := fmt.Sprintf("___SENTINEL_START_%s___", sentinel)
	cwdMarker := fmt.Sprintf("___SENTINEL_CWD_%s___", sentinel)
	endMarker := fmt.Sprintf("___SENTINEL_END_%s_", sentinel)

	// Drain any existing stderr before our command
	_, _ = shell.getStderrBuffer()

	// Parse command input separately from the protocol suffix. This preserves
	// multiline option/alias changes and keeps trailing comments or heredoc
	// delimiters from consuming protocol syntax. eval runs in the persistent
	// shell and merges stderr for the complete command, without a subshell.
	// Emit the markers with builtin printf so command aliases and functions
	// named echo or printf cannot intercept them.
	quotedCommand := "'" + strings.ReplaceAll(command, "'", "'\"'\"'") + "'"
	wrappedCmd := fmt.Sprintf("builtin printf '%%s\\n' '%s'; builtin eval -- %s 2>&1\n__eino_status=$?\nbuiltin printf '%s%%s%s%%s___\\n' \"$PWD\" \"$__eino_status\"\n",
		startMarker, quotedCommand, cwdMarker, endMarker)

	if shell.binding != nil && containment.IsContainedAdapter(shell.binding.AdapterFamily()) {
		if beforeSubmission := m.beforeGuestCommandSubmissionForTest; beforeSubmission != nil {
			beforeSubmission()
		}
		if err := m.revalidateGuestRootIdentity(shell.binding.Policy().Spec().Root); err != nil {
			m.retireLocked(shellID, shell)
			return nil, ErrSandboxBindingExpired
		}
	}

	if err := ctx.Err(); err != nil {
		return shellInterruptedBeforeSubmission(err), nil
	}
	n, err := io.WriteString(shell.stdin, wrappedCmd)
	if err != nil {
		if shell.isStopping() {
			return &ShellResult{Stdout: "(command canceled)", CWD: shell.cwd, Duration: time.Since(start), Canceled: true, unconfirmed: n > 0}, nil
		}
		m.retireLocked(shellID, shell)
		if n > 0 {
			return nil, shellReceiptError{fmt.Errorf("partial write to shell: %w", err)}
		}
		return nil, fmt.Errorf("write to shell: %w", err)
	}

	// Read output between sentinels using a dedicated goroutine that
	// terminates cleanly once the end sentinel is found.
	type readResult struct {
		output    string
		cwd       string
		exitCode  int
		truncated bool
		err       error
	}
	resultCh := make(chan readResult, 1)

	// Extract progress callback for streaming shell output to TUI
	progressFn, _ := ctx.Value(progressKeyType{}).(func(ToolProgressEvent))

	go func() {
		var output strings.Builder
		truncated := false
		inOutput := false
		terminalWindow := ""
		var recentLines []string
		lineCount := 0
		partialLine := false
		lastEmit := time.Now()
		const emitInterval = 500 * time.Millisecond
		const maxRecent = 5

		finish := func(cwd string, exitCode int, err error) {
			captured := output.String()
			if truncated {
				captured = trimIncompleteUTF8Suffix(captured)
			}
			normalized := normalizeShellOutput(captured)
			if truncated {
				normalized += "\n[stdout truncated]"
			}
			resultCh <- readResult{output: normalized, cwd: cwd, exitCode: exitCode, truncated: truncated, err: err}
		}

		observeProgress := func(fragment string) {
			if fragment == "" {
				return
			}
			if observeOutput != nil {
				observeOutput(fragment)
			}
			lineCount += strings.Count(fragment, "\n")
			partialLine = !strings.HasSuffix(fragment, "\n")
			progressLine := strings.TrimRight(fragment, "\n\r")
			if len(progressLine) > 4*1024 {
				progressLine = progressLine[len(progressLine)-4*1024:] + "[fragment truncated]"
			}
			if len(recentLines) >= maxRecent {
				recentLines = recentLines[1:]
			}
			recentLines = append(recentLines, progressLine)
			if progressFn != nil && time.Since(lastEmit) >= emitInterval {
				visibleLines := lineCount
				if partialLine {
					visibleLines++
				}
				progressFn(ToolProgressEvent{
					ToolName: "Bash",
					Content:  fmt.Sprintf("[%d lines] %s", visibleLines, strings.Join(recentLines, "\n")),
				})
				lastEmit = time.Now()
			}
		}

		for {
			readFragment := readShellFragment
			if inOutput && observeOutput != nil {
				readFragment = readAvailableShellFragment
			}
			fragment, readErr := readFragment(shell.stdout)
			if !inOutput {
				if strings.Contains(fragment, startMarker) {
					inOutput = true
					continue
				}
				if readErr != nil && !errors.Is(readErr, bufio.ErrBufferFull) {
					resultCh <- readResult{err: readErr}
					return
				}
				continue
			}

			combined := terminalWindow + fragment
			if index := strings.Index(combined, cwdMarker); index >= 0 {
				prefix := combined[:index]
				appendBoundedShellOutput(&output, shell.outputMax, prefix, &truncated)
				observeProgress(prefix)
				commandCWD, exitCode, err := readShellProtocol(shell.stdout, combined[index+len(cwdMarker):], endMarker)
				finish(commandCWD, exitCode, err)
				return
			}

			safe := len(combined)
			if !strings.HasSuffix(combined, "\n") {
				// Hold only a possible split marker. Keeping a fixed-width
				// suffix would hide short progress writes between reads.
				windowStart := max(0, len(combined)-len(cwdMarker)+1)
				safe = windowStart + len(shellOutputBeforePartialMarker(combined[windowStart:], cwdMarker))
			}
			if safe > 0 {
				prefix := combined[:safe]
				appendBoundedShellOutput(&output, shell.outputMax, prefix, &truncated)
				observeProgress(prefix)
				terminalWindow = combined[safe:]
			} else {
				terminalWindow = combined
			}
			if readErr != nil && !errors.Is(readErr, bufio.ErrBufferFull) {
				appendBoundedShellOutput(&output, shell.outputMax,
					shellOutputBeforePartialMarker(terminalWindow, cwdMarker), &truncated)
				finish("", 0, readErr)
				return
			}
		}
	}()

	// Wait for either result or context cancellation.
	var result readResult
	var timedOut, canceled bool

	select {
	case <-ctx.Done():
		m.retireLocked(shellID, shell)
		result = <-resultCh
		// A complete terminal record wins even when cancellation races
		// delivery. A killed process alone cannot prove an action failed.
		if result.err != nil {
			timedOut = ctx.Err() == context.DeadlineExceeded
			canceled = !timedOut
		}
	case result = <-resultCh:
		if result.err != nil {
			if !shell.isStopping() {
				m.retireLocked(shellID, shell)
				diagnostic := ""
				if result.output != "" {
					diagnostic = "\n[partial shell output]\n" + truncateShellText(result.output, bashMaxOutputPerStream, "stdout")
				}
				return nil, shellReceiptError{fmt.Errorf("read from shell: %w%s", result.err, diagnostic)}
			}
			canceled = true
		}
	}

	duration := time.Since(start)
	if timedOut || canceled {
		if result.output != "" {
			result.output += "\n"
		}
		if timedOut {
			result.output += "(command timed out)"
		} else {
			result.output += "(command canceled)"
		}
		result.exitCode = 0
		result.cwd = ""
	}

	// The terminal protocol captures the persistent shell CWD inside the same
	// wall-time-bounded read as command output.
	currentCWD := shell.cwd
	if !shell.isStopping() && result.cwd != "" {
		currentCWD = result.cwd
		shell.cwd = currentCWD
	}

	// Collect stderr
	stderr, stderrTruncated := shell.getStderrBuffer()
	if stderrTruncated {
		stderr = trimIncompleteUTF8Suffix(stderr) + "[stderr truncated]"
	}

	return &ShellResult{
		unconfirmed: timedOut || canceled,
		Stdout:      result.output,
		Stderr:      stderr,
		ExitCode:    result.exitCode,
		CWD:         currentCWD,
		Duration:    duration,
		TimedOut:    timedOut,
		Canceled:    canceled,
		Truncated:   result.truncated || stderrTruncated,
	}, nil
}

// isCurrent reports whether shell is still the manager's active generation for id.
func (m *ShellManager) isCurrent(id string, shell *PersistentShell) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.shells[id] == shell
}

// retireLocked removes and terminates a shell generation. The caller must hold
// the command slot so no other command can use the process while it is being retired.
func (m *ShellManager) retireLocked(id string, shell *PersistentShell) {
	m.mu.Lock()
	if m.shells[id] == shell {
		delete(m.shells, id)
	}
	m.mu.Unlock()

	shell.terminate()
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

	shell.terminate()
	return nil
}

// KillAll terminates all active shell sessions.
func (m *ShellManager) KillAll() error {
	m.mu.Lock()
	shells := make([]*PersistentShell, 0, len(m.shells))
	for _, shell := range m.shells {
		shells = append(shells, shell)
	}
	m.shells = make(map[string]*PersistentShell)
	backgroundShells.Range(func(key, value any) bool {
		if value.(*backgroundShellEntry).owner == m.backgroundOwner {
			backgroundShells.CompareAndDelete(key, value)
		}
		return true
	})
	m.mu.Unlock()

	for _, shell := range shells {
		shell.terminate()
	}
	return nil
}

func (s *PersistentShell) isStopping() bool {
	select {
	case <-s.stopping:
		return true
	default:
		return false
	}
}

// terminate interrupts active pipe I/O without the execution lock. Only one
// caller may signal and reap a generation, even across cancellation and EOF.
func (s *PersistentShell) terminate() {
	s.stopOnce.Do(func() {
		close(s.stopping)
		killProcessGroup(s.cmd)
		_ = s.stdin.Close()
		_ = s.stdoutRC.Close()
		_ = s.stderrRC.Close()
		_ = s.cmd.Wait()
	})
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
		shell.commandSlot <- struct{}{}
		infos = append(infos, ShellInfo{
			ID:        shell.shellID,
			CWD:       shell.cwd,
			Running:   !shell.isStopping(),
			StartedAt: shell.startedAt,
		})
		shell.releaseCommandSlot()
	}
	return infos
}
