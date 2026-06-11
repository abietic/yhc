package commands

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

// ActionBranch signals the TUI to perform a branch operation.
const ActionBranch CommandAction = "branch"

// ActionFork signals the TUI to perform a fork operation (branch + continue on new branch).
const ActionFork CommandAction = "fork"

// ActionUndo signals the TUI to undo/rewind N conversation turns.
const ActionUndo CommandAction = "undo"

// branchEngine is the interface for engine methods used by branch/fork/undo commands.
type branchEngine interface {
	SessionID() string
	GetTranscriptDir() string
	GetCWD() string
	GetTranscript() *transcript.Recorder
	TruncateToMessage(messageIndex int) error
}

// executeBranch implements /branch [name] — creates a named branch point at the current
// conversation state. The branch is a new session that copies the current conversation
// history and can be resumed independently.
//
// Usage:
//
//	/branch           → create branch with auto-generated name (branch-1, branch-2, ...)
//	/branch <name>    → create branch with custom name
func executeBranch(ctx *CommandContext, args string) (*CommandResult, error) {
	eng, ok := ctx.Engine.(branchEngine)
	if !ok || eng == nil {
		return &CommandResult{Output: "Branch not available: engine does not support branching."}, nil
	}

	sessionID := eng.SessionID()
	if sessionID == "" {
		return &CommandResult{Output: "Cannot branch: no active session."}, nil
	}

	transcriptDir := eng.GetTranscriptDir()
	if transcriptDir == "" {
		return &CommandResult{Output: "Cannot branch: transcript directory not configured."}, nil
	}

	// Determine message count from current conversation.
	msgCount := 0
	if ctx.Messages != nil {
		msgCount = len(ctx.Messages)
	}
	if msgCount == 0 {
		return &CommandResult{Output: "Cannot branch: conversation is empty."}, nil
	}

	// Determine branch name for the new session ID suffix or metadata.
	branchName := strings.TrimSpace(args)
	if branchName == "" {
		branchName = generateBranchName(sessionID, transcriptDir)
	}

	// Create the branch using the session package API.
	result, err := session.BranchSession(session.BranchOptions{
		SourceSessionID: sessionID,
		MessageIndex:    msgCount,
		Dir:             transcriptDir,
	})
	if err != nil {
		return &CommandResult{
			Output: fmt.Sprintf("Branch failed: %v", err),
		}, nil
	}

	// Record branch name as metadata in the new session.
	newRec := transcript.NewRecorder(result.NewSessionID, transcriptDir)
	_ = newRec.RecordMetadata("branch_name", branchName)
	_ = newRec.RecordMetadata("branch_source_turn", strconv.Itoa(msgCount))
	_ = newRec.Flush()

	return &CommandResult{
		Output: fmt.Sprintf("Branch created: %s (from turn %d, session %s)",
			branchName, msgCount, shortID(result.NewSessionID)),
		Action: ActionBranch,
		Data: map[string]any{
			"branch_name":    branchName,
			"new_session_id": result.NewSessionID,
			"source_session": sessionID,
			"message_count":  msgCount,
		},
	}, nil
}

// executeFork implements /fork — creates a branch from the current point and immediately
// switches to the new branch session. This is like /branch + /resume <new-branch>.
//
// Usage:
//
//	/fork             → fork and continue on the new branch
//	/fork <name>      → fork with a custom name
func executeFork(ctx *CommandContext, args string) (*CommandResult, error) {
	eng, ok := ctx.Engine.(branchEngine)
	if !ok || eng == nil {
		return &CommandResult{Output: "Fork not available: engine does not support branching."}, nil
	}

	sessionID := eng.SessionID()
	if sessionID == "" {
		return &CommandResult{Output: "Cannot fork: no active session."}, nil
	}

	transcriptDir := eng.GetTranscriptDir()
	if transcriptDir == "" {
		return &CommandResult{Output: "Cannot fork: transcript directory not configured."}, nil
	}

	msgCount := 0
	if ctx.Messages != nil {
		msgCount = len(ctx.Messages)
	}
	if msgCount == 0 {
		return &CommandResult{Output: "Cannot fork: conversation is empty."}, nil
	}

	branchName := strings.TrimSpace(args)
	if branchName == "" {
		branchName = generateBranchName(sessionID, transcriptDir)
	}

	// Create the branch.
	result, err := session.BranchSession(session.BranchOptions{
		SourceSessionID: sessionID,
		MessageIndex:    msgCount,
		Dir:             transcriptDir,
	})
	if err != nil {
		return &CommandResult{
			Output: fmt.Sprintf("Fork failed: %v", err),
		}, nil
	}

	// Record metadata.
	newRec := transcript.NewRecorder(result.NewSessionID, transcriptDir)
	_ = newRec.RecordMetadata("branch_name", branchName)
	_ = newRec.RecordMetadata("branch_source_turn", strconv.Itoa(msgCount))
	_ = newRec.RecordMetadata("forked", "true")
	_ = newRec.Flush()

	return &CommandResult{
		Output: fmt.Sprintf("Forked from turn %d. Now on branch: %s",
			msgCount, branchName),
		Action: ActionFork,
		Data: map[string]any{
			"branch_name":    branchName,
			"new_session_id": result.NewSessionID,
			"source_session": sessionID,
			"message_count":  msgCount,
		},
	}, nil
}

// executeUndo implements /undo [N] — rewinds conversation by N turns (default 1).
// A "turn" here is a user-assistant exchange (2 messages). This truncates the
// conversation history in-place using the engine's TruncateToMessage API.
//
// Usage:
//
//	/undo             → undo last turn (rewind 1 turn)
//	/undo 3           → undo last 3 turns
func executeUndo(ctx *CommandContext, args string) (*CommandResult, error) {
	eng, ok := ctx.Engine.(branchEngine)
	if !ok || eng == nil {
		return &CommandResult{Output: "Undo not available: engine does not support message truncation."}, nil
	}

	msgCount := 0
	if ctx.Messages != nil {
		msgCount = len(ctx.Messages)
	}
	if msgCount == 0 {
		return &CommandResult{Output: "Nothing to undo: conversation is empty."}, nil
	}

	// Parse N (number of turns to rewind). Default is 1.
	turnsToRewind := 1
	arg := strings.TrimSpace(args)
	if arg != "" {
		n, err := strconv.Atoi(arg)
		if err != nil || n <= 0 {
			return &CommandResult{
				Output: fmt.Sprintf("Invalid argument: %q. Usage: /undo [N] where N is a positive number of turns.", arg),
			}, nil
		}
		turnsToRewind = n
	}

	// Calculate target message index.
	// Each "turn" is typically 2 messages (user + assistant), but we count
	// backwards from the end, skipping message pairs.
	messagesToRemove := turnsToRewind * 2
	if messagesToRemove > msgCount {
		messagesToRemove = msgCount
	}
	targetIndex := msgCount - messagesToRemove
	if targetIndex < 0 {
		targetIndex = 0
	}

	// Perform the truncation.
	if err := eng.TruncateToMessage(targetIndex); err != nil {
		return &CommandResult{
			Output: fmt.Sprintf("Undo failed: %v", err),
		}, nil
	}

	remainingTurns := targetIndex / 2
	return &CommandResult{
		Output: fmt.Sprintf("Rewound %d turn(s) (now at turn %d)", turnsToRewind, remainingTurns),
		Action: ActionUndo,
		Data: map[string]any{
			"turns_rewound":    turnsToRewind,
			"messages_removed": messagesToRemove,
			"remaining_index":  targetIndex,
		},
	}, nil
}

// generateBranchName generates an auto-incremented branch name by counting
// existing branches for the given session.
func generateBranchName(sessionID, dir string) string {
	branches, _ := session.ListBranches(sessionID, dir)
	n := len(branches) + 1
	return fmt.Sprintf("branch-%d", n)
}

// shortID returns the first 8 characters of a session ID for display.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
