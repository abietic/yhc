package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DefaultShellHookTimeout is the default timeout for shell hook execution.
// Mirrors TOOL_HOOK_EXECUTION_TIMEOUT_MS in the reference (10 minutes).
const DefaultShellHookTimeout = 10 * time.Minute

// ShellHook represents a user-defined shell command that executes at a
// specific hook point. Mirrors the HookCommand type from the reference.
type ShellHook struct {
	// Command is the shell command to run (passed to sh -c).
	Command string `json:"command"`

	// Timeout is the maximum duration the hook may run before being killed.
	// Zero means use DefaultShellHookTimeout.
	Timeout time.Duration `json:"timeout"`

	// Phase is "pre" or "post", indicating when the hook fires relative to
	// tool execution.
	Phase string `json:"phase"`

	// ToolPattern is a glob/regex pattern that matches tool names.
	// Empty or "*" matches all tools.
	// Supports: exact match, pipe-separated list ("Write|Edit"),
	// and regex patterns ("^Bash.*").
	ToolPattern string `json:"tool_pattern"`
}

// ShellHookConfig holds all shell-based hooks loaded from configuration.
// Mirrors the hooks settings structure from the reference.
type ShellHookConfig struct {
	PreToolHooks  []ShellHook `json:"pre_tool_hooks"`
	PostToolHooks []ShellHook `json:"post_tool_hooks"`
}

// ShellHookResult captures the outcome of a shell hook execution.
// Mirrors the exit-code / stdout / stderr protocol from the reference.
type ShellHookResult struct {
	// ExitCode is the process exit code. 0 = success, 2 = blocking error.
	ExitCode int

	// Stdout is the captured standard output.
	Stdout string

	// Stderr is the captured standard error.
	Stderr string

	// TimedOut indicates whether the hook was killed due to timeout.
	TimedOut bool
}

// hooksJSON is the on-disk representation of .claude/hooks.json.
// It uses string durations for timeout (e.g., "30s", "5m").
type hooksJSON struct {
	PreToolUse  []hookEntryJSON `json:"PreToolUse"`
	PostToolUse []hookEntryJSON `json:"PostToolUse"`
}

type hookEntryJSON struct {
	Matcher string            `json:"matcher"`
	Hooks   []hookCommandJSON `json:"hooks"`
}

type hookCommandJSON struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout"` // seconds, 0 means default
}

// LoadShellHooks reads shell hook definitions from <configDir>/.claude/hooks.json.
// Returns nil config (no error) if the file does not exist.
func LoadShellHooks(configDir string) (*ShellHookConfig, error) {
	path := filepath.Join(configDir, ".claude", "hooks.json")

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &ShellHookConfig{}, nil
		}
		return nil, fmt.Errorf("read hooks config: %w", err)
	}

	var raw hooksJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse hooks config: %w", err)
	}

	cfg := &ShellHookConfig{}

	for _, entry := range raw.PreToolUse {
		for _, h := range entry.Hooks {
			timeout := DefaultShellHookTimeout
			if h.Timeout > 0 {
				timeout = time.Duration(h.Timeout) * time.Second
			}
			cfg.PreToolHooks = append(cfg.PreToolHooks, ShellHook{
				Command:     h.Command,
				Timeout:     timeout,
				Phase:       "pre",
				ToolPattern: entry.Matcher,
			})
		}
	}

	for _, entry := range raw.PostToolUse {
		for _, h := range entry.Hooks {
			timeout := DefaultShellHookTimeout
			if h.Timeout > 0 {
				timeout = time.Duration(h.Timeout) * time.Second
			}
			cfg.PostToolHooks = append(cfg.PostToolHooks, ShellHook{
				Command:     h.Command,
				Timeout:     timeout,
				Phase:       "post",
				ToolPattern: entry.Matcher,
			})
		}
	}

	return cfg, nil
}

// ExecuteShellHook runs a single shell hook command with the provided
// environment variables. It enforces the hook's timeout and captures output.
//
// The hook receives its input via environment variables (env map) and via
// stdin as a JSON-encoded blob of the env map for richer access.
//
// Mirrors execCommandHook from the reference implementation.
func ExecuteShellHook(ctx context.Context, hook *ShellHook, env map[string]string) (*ShellHookResult, error) {
	if hook == nil {
		return nil, fmt.Errorf("hook is nil")
	}
	if hook.Command == "" {
		return nil, fmt.Errorf("hook command is empty")
	}

	timeout := hook.Timeout
	if timeout <= 0 {
		timeout = DefaultShellHookTimeout
	}

	// Create a child context with the hook timeout.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", hook.Command)

	// Build environment: inherit current process env, then overlay hook env.
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}

	// Pass the env map as JSON on stdin (matches reference behavior of writing
	// jsonInput to stdin).
	stdinData, err := json.Marshal(env)
	if err != nil {
		return nil, fmt.Errorf("marshal hook stdin: %w", err)
	}
	cmd.Stdin = bytes.NewReader(append(stdinData, '\n'))

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()

	result := &ShellHookResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}

	if ctx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.ExitCode = -1
		return result, nil
	}

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		// Other errors (e.g., command not found) are returned as errors.
		return nil, fmt.Errorf("execute hook command: %w", err)
	}

	result.ExitCode = 0
	return result, nil
}

// RunPreToolHooks runs all pre-tool hooks that match the given tool name.
// Returns results from all matching hooks. If any hook exits with code 2,
// that indicates a blocking error (tool should not execute).
//
// Mirrors the PreToolUse hook execution from the reference.
func RunPreToolHooks(
	ctx context.Context,
	config *ShellHookConfig,
	toolName string,
	toolInput map[string]any,
) ([]*ShellHookResult, error) {
	if config == nil {
		return nil, nil
	}

	var results []*ShellHookResult

	for i := range config.PreToolHooks {
		hook := &config.PreToolHooks[i]
		if !matchToolPattern(hook.ToolPattern, toolName) {
			continue
		}

		env := buildHookEnv("PreToolUse", toolName, toolInput, "")
		result, err := ExecuteShellHook(ctx, hook, env)
		if err != nil {
			return results, fmt.Errorf("pre-tool hook %q: %w", hook.Command, err)
		}
		results = append(results, result)
	}

	return results, nil
}

// RunPostToolHooks runs all post-tool hooks that match the given tool name.
// Returns results from all matching hooks.
//
// Mirrors the PostToolUse hook execution from the reference.
func RunPostToolHooks(
	ctx context.Context,
	config *ShellHookConfig,
	toolName string,
	toolInput map[string]any,
	toolResult string,
) ([]*ShellHookResult, error) {
	if config == nil {
		return nil, nil
	}

	var results []*ShellHookResult

	for i := range config.PostToolHooks {
		hook := &config.PostToolHooks[i]
		if !matchToolPattern(hook.ToolPattern, toolName) {
			continue
		}

		env := buildHookEnv("PostToolUse", toolName, toolInput, toolResult)
		result, err := ExecuteShellHook(ctx, hook, env)
		if err != nil {
			return results, fmt.Errorf("post-tool hook %q: %w", hook.Command, err)
		}
		results = append(results, result)
	}

	return results, nil
}

// matchToolPattern checks whether toolName matches the given pattern.
//
// Pattern semantics (mirrors matchesPattern from the reference):
//   - Empty string or "*": matches everything.
//   - Simple alphanumeric string: exact match.
//   - Pipe-separated list (e.g. "Write|Edit"): matches if toolName is in list.
//   - Otherwise treated as a filepath glob pattern for simple cases, or
//     matched as a prefix/suffix glob.
func matchToolPattern(pattern, toolName string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}

	// Check if it's a simple string or pipe-separated list (no special glob/regex chars except |).
	if isSimplePattern(pattern) {
		if strings.Contains(pattern, "|") {
			parts := strings.Split(pattern, "|")
			for _, p := range parts {
				if strings.TrimSpace(p) == toolName {
					return true
				}
			}
			return false
		}
		// Simple exact match.
		return pattern == toolName
	}

	// Use filepath.Match for glob-style patterns.
	matched, err := filepath.Match(pattern, toolName)
	if err == nil && matched {
		return true
	}

	// Fallback: try prefix/suffix matching for patterns like "Bash*" or "*Edit".
	if strings.HasPrefix(pattern, "*") && strings.HasSuffix(toolName, pattern[1:]) {
		return true
	}
	if strings.HasSuffix(pattern, "*") && strings.HasPrefix(toolName, pattern[:len(pattern)-1]) {
		return true
	}

	return false
}

// isSimplePattern returns true if the pattern contains only alphanumeric
// characters, underscores, and pipes (no glob or regex metacharacters).
func isSimplePattern(pattern string) bool {
	for _, c := range pattern {
		if !isSimplePatternChar(c) {
			return false
		}
	}
	return true
}

func isSimplePatternChar(c rune) bool {
	return (c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') ||
		c == '_' || c == '|'
}

// buildHookEnv creates the environment variable map passed to shell hooks.
// Mirrors the env vars set in execCommandHook from the reference.
func buildHookEnv(hookEvent, toolName string, toolInput map[string]any, toolResult string) map[string]string {
	env := map[string]string{
		"HOOK_EVENT": hookEvent,
		"TOOL_NAME":  toolName,
	}

	if toolInput != nil {
		inputJSON, err := json.Marshal(toolInput)
		if err == nil {
			env["TOOL_INPUT"] = string(inputJSON)
		}
	}

	if toolResult != "" {
		env["TOOL_RESULT"] = toolResult
	}

	return env
}
