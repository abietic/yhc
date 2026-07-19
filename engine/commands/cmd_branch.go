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

// branchEngine is the interface for engine methods used by branch and fork commands.
type branchEngine interface {
	SessionID() string
	GetTranscriptDir() string
	GetCWD() string
	GetTranscript() *transcript.Recorder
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

// executeUndo reports the deliberately unavailable reversible-history contract.
// Truncating the live message slice is not an undo operation: it cannot restore
// transcript rows or other turn side effects, so it must not mutate state.
//
// Usage:
//
//	/undo             → report that durable undo is unavailable
//	/undo 3           → report that durable undo is unavailable
func executeUndo(ctx *CommandContext, args string) (*CommandResult, error) {
	return &CommandResult{
		Output: "Undo is unavailable: durable reversible turn history is not implemented, so no messages were changed.",
		Action: ActionNone,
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
