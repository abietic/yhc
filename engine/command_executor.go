package engine

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

type commandExecution struct {
	result     *CommandResultEvent
	attachment *QueryEvent
}

// executeCommand is the sole engine/service boundary that dispatches and
// applies runtime or session command actions. Entrypoints may classify
// presentation ownership, but they must not interpret engine-owned actions.
func (e *QueryEngine) executeCommand(
	ctx context.Context,
	input string,
	turnID string,
	emit func(QueryEvent) bool,
) commandExecution {
	name, _ := commands.ParseCommandInput(input)
	registry := e.GetCommandRegistry()
	cmd := registry.Get(name)
	canonicalName := name
	if cmd != nil {
		canonicalName = cmd.Name
	}
	outcome := &CommandResultEvent{
		Command: canonicalName,
		Status:  CommandResultSucceeded,
	}

	cmdCtx := &commands.CommandContext{
		SessionID: e.SessionID(),
		CWD:       e.GetCWD(),
		Model:     e.GetModelName(),
		Messages:  e.GetMessages(),
		Engine:    e,
	}
	if cmd != nil &&
		cmd.Entrypoints.Supports(e.config.CommandEntrypoint) &&
		cmd.ExecutionOwner != commands.ExecutionOwnerEngine {
		outcome.Status = CommandResultUnsupported
		outcome.Output = fmt.Sprintf(
			"/%s is owned by the %s entrypoint and cannot run through the engine command executor.",
			canonicalName,
			e.config.CommandEntrypoint,
		)
		return commandExecution{result: outcome}
	}
	result, dispatchErr := registry.Dispatch(
		ctx,
		e.config.CommandEntrypoint,
		cmdCtx,
		input,
	)
	if dispatchErr != nil {
		outcome.Status = CommandResultFailed
		if cmd == nil ||
			!cmd.Entrypoints.Supports(e.config.CommandEntrypoint) ||
			cmd.Availability == commands.AvailabilityDisabled ||
			cmd.Availability == commands.AvailabilityUnavailable {
			outcome.Status = CommandResultUnsupported
		}
		outcome.Error = dispatchErr.Error()
		outcome.Output = dispatchErr.Error()
		return commandExecution{result: outcome}
	}
	if cmd != nil &&
		(cmd.Availability == commands.AvailabilityDisabled ||
			cmd.Availability == commands.AvailabilityUnavailable) {
		outcome.Status = CommandResultUnsupported
		if result != nil {
			outcome.Output = result.Output
		}
		return commandExecution{result: outcome}
	}
	if result == nil {
		outcome.Status = CommandResultFailed
		outcome.Error = "command returned no result"
		outcome.Output = outcome.Error
		return commandExecution{result: outcome}
	}

	outcome.Action = result.Action
	if err := ctx.Err(); err != nil {
		outcome.Status = CommandResultFailed
		outcome.Error = fmt.Sprintf("command canceled before action apply: %v", err)
		outcome.Output = outcome.Error
		return commandExecution{result: outcome}
	}
	attachment, followUpPrompt, applyErr := e.applyCommandAction(
		ctx,
		result,
		turnID,
		emit,
	)
	if applyErr != nil {
		outcome.Status = CommandResultFailed
		outcome.Error = applyErr.Error()
		outcome.Output = fmt.Sprintf("%s failed: %v", canonicalName, applyErr)
		return commandExecution{result: outcome}
	}
	outcome.Output = result.Output
	outcome.FollowUpPrompt = followUpPrompt
	return commandExecution{result: outcome, attachment: attachment}
}

func (e *QueryEngine) commandAdmissionFailure(
	input string,
	err error,
) *CommandResultEvent {
	name, _ := commands.ParseCommandInput(input)
	if cmd := e.GetCommandRegistry().Get(name); cmd != nil {
		name = cmd.Name
	}
	message := "command turn was not admitted"
	if err != nil {
		message = err.Error()
	}
	return &CommandResultEvent{
		Command: name,
		Status:  CommandResultFailed,
		Output:  message,
		Error:   message,
	}
}

func (e *QueryEngine) applyCommandAction(
	ctx context.Context,
	result *commands.CommandResult,
	turnID string,
	emit func(QueryEvent) bool,
) (*QueryEvent, string, error) {
	switch result.Action {
	case commands.ActionNone:
		// Read-only engine-owned commands need no action application.
		return nil, "", nil
	case commands.ActionNew:
		started, err := e.startNewSessionForCommandTurn(ctx, turnID)
		if err != nil {
			return nil, "", fmt.Errorf("start new session: %w", err)
		}
		result.Output = fmt.Sprintf("Started new session %s.", started.SessionID)
		return startedSessionAttachment(started), "", nil
	case commands.ActionClear:
		if err := ctx.Err(); err != nil {
			return nil, "", fmt.Errorf("clear canceled before persistence: %w", err)
		}
		e.mu.Lock()
		recorder := e.transcript
		e.mu.Unlock()
		if recorder == nil {
			return nil, "", fmt.Errorf("clear requires a transcript recorder")
		}
		if err := recorder.RecordLifecycleBoundary(
			transcript.LifecycleReset,
			nil,
			nil,
			nil,
		); err != nil {
			if transcript.IsDurabilityUncertain(err) {
				e.mu.Lock()
				e.transcriptCheckpointRequired = true
				e.mu.Unlock()
			}
			return nil, "", fmt.Errorf("persist reset boundary: %w", err)
		}
		e.mu.Lock()
		e.messages = make([]*schema.Message, 0)
		e.transcriptCheckpointRequired = false
		e.contentReplacementState = NewContentReplacementState()
		e.fileStateCache = NewFileStateCache()
		if e.subagentExecutor != nil {
			e.subagentExecutor.ParentFileState = e.fileStateCache
		}
		e.mu.Unlock()
		return nil, "", nil
	case commands.ActionCompact:
		customInstructions, err := result.OptionalString("custom_instructions")
		if err != nil {
			return nil, "", err
		}
		e.mu.Lock()
		messages := append([]*schema.Message(nil), e.messages...)
		e.mu.Unlock()
		if len(messages) == 0 {
			result.Output = "Nothing to compact."
			return nil, "", nil
		}
		preTokens := compact.EstimateTokenCount(messages)
		compactedResult, err := compact.BuildLLMAutoCompact(ctx, messages, preTokens, compact.LLMCompactOptions{
			ChatModel:                 e.config.ChatModel,
			ModelName:                 e.config.Model,
			CustomInstructions:        customInstructions,
			SuppressFollowUpQuestions: true,
		})
		if err != nil {
			return nil, "", fmt.Errorf("compact conversation: %w", err)
		}
		if compactedResult == nil {
			return nil, "", fmt.Errorf("compact conversation returned no result")
		}
		compacted := compact.BuildPostCompactMessages(compactedResult)
		if err := ctx.Err(); err != nil {
			return nil, "", fmt.Errorf("compact canceled before persistence: %w", err)
		}
		e.mu.Lock()
		recorder := e.transcript
		fileStateCache := e.fileStateCache
		e.mu.Unlock()
		if recorder == nil {
			return nil, "", fmt.Errorf("compact requires a transcript recorder")
		}
		if err := recorder.RecordLifecycleBoundary(
			transcript.LifecycleCompact,
			compacted,
			e.replacementRecords(),
			snapshotFileStateCache(fileStateCache),
		); err != nil {
			if transcript.IsDurabilityUncertain(err) {
				e.mu.Lock()
				e.transcriptCheckpointRequired = true
				e.mu.Unlock()
			}
			return nil, "", fmt.Errorf("persist compact boundary: %w", err)
		}
		e.mu.Lock()
		e.messages = compacted
		e.transcriptCheckpointRequired = false
		e.mu.Unlock()
		summary := compactedResult.Summary
		if len(summary) > 2000 {
			summary = summary[:2000] + "..."
		}
		result.Output = fmt.Sprintf(
			"Conversation compacted (~%d → ~%d tokens).\n\nSummary:\n%s",
			compactedResult.PreCompactTokenCount,
			compactedResult.PostCompactTokenCount,
			summary,
		)
		return nil, "", nil
	case commands.ActionSessions:
		operation, err := result.RequiredString("operation")
		if err != nil {
			return nil, "", err
		}
		if operation != "list" {
			return nil, "", fmt.Errorf("unsupported sessions operation %q", operation)
		}
		search, err := result.OptionalString("search")
		if err != nil {
			return nil, "", err
		}
		limitText, err := result.RequiredString("limit")
		if err != nil {
			return nil, "", err
		}
		limit, err := strconv.Atoi(limitText)
		if err != nil || limit <= 0 {
			return nil, "", fmt.Errorf("session limit must be a positive integer")
		}
		page, err := e.SessionService().Query(ctx, session.SessionQuery{
			Scope: session.SessionScopeCWD,
			Limit: limit,
			Filter: session.ListFilter{
				Search: search,
			},
		})
		if err != nil {
			return nil, "", fmt.Errorf("list sessions: %w", err)
		}
		result.Output = formatSessionPage(page, e.SessionID(), search)
		return nil, "", nil
	case commands.ActionResume:
		sessionID, err := result.OptionalString("session_id")
		if err != nil {
			return nil, "", err
		}
		resumed, err := e.SessionService().resumeForTurn(ctx, sessionID, turnID)
		if err != nil {
			return nil, "", fmt.Errorf("resume session: %w", err)
		}
		result.Output = fmt.Sprintf(
			"Resumed session %s (%d messages, ~%d tokens)",
			resumed.SessionID,
			len(resumed.Messages),
			resumed.TokenEstimate,
		)
		return resumedSessionAttachment(resumed), "", nil
	case commands.ActionExport:
		sessionID, err := result.OptionalString("session_id")
		if err != nil {
			return nil, "", err
		}
		filename, err := result.OptionalString("filename")
		if err != nil {
			return nil, "", err
		}
		exported, err := e.SessionService().Export(ctx, sessionID, filename)
		if err != nil {
			return nil, "", err
		}
		result.Output = fmt.Sprintf(
			"Exported session %s (%d messages) to %s",
			exported.SessionID,
			exported.MessageCount,
			exported.Path,
		)
		return nil, "", nil
	case commands.ActionChangeModel:
		modelID, err := result.RequiredString("model")
		if err != nil {
			return nil, "", err
		}
		e.SetModel(modelID)
		return nil, "", nil
	case commands.ActionChangeMode:
		mode, err := result.RequiredString("mode")
		if err != nil {
			return nil, "", err
		}
		if err := e.transitionPermissionModeForCommandTurn(
			turnID,
			emit,
			permission.Mode(mode),
			"command-mode-"+turnID,
		); err != nil {
			return nil, "", err
		}
		return nil, "", nil
	case commands.ActionPlanMode:
		enable, err := result.RequiredBool("enable")
		if err != nil {
			return nil, "", err
		}
		mode := permission.ModeDefault
		if enable {
			mode = permission.ModePlan
		}
		if err := e.transitionPermissionModeForCommandTurn(
			turnID,
			emit,
			mode,
			"command-plan-"+turnID,
		); err != nil {
			return nil, "", err
		}
		description, err := result.OptionalString("description")
		if err != nil {
			return nil, "", err
		}
		return nil, description, nil
	case commands.ActionSetEffort:
		level, err := result.RequiredString("level")
		if err != nil {
			return nil, "", err
		}
		if tokenBudget := e.GetTokenBudget(); tokenBudget != nil {
			tokenBudget.SetBudgetLevel(level)
		}
		return nil, "", nil
	case commands.ActionAddDir:
		path, err := result.RequiredString("path")
		if err != nil {
			return nil, "", err
		}
		e.AddWorkingDirectory(path)
		return nil, "", nil
	case commands.ActionFork:
		branchName, err := result.OptionalString("branch_name")
		if err != nil {
			return nil, "", err
		}
		sourceSessionID := e.SessionID()
		transcriptDir := e.GetTranscriptDir()
		e.mu.Lock()
		messageCount := len(e.messages)
		e.mu.Unlock()
		switch {
		case strings.TrimSpace(sourceSessionID) == "":
			return nil, "", fmt.Errorf("cannot fork without an active session")
		case strings.TrimSpace(transcriptDir) == "":
			return nil, "", fmt.Errorf("cannot fork without a transcript directory")
		case messageCount == 0:
			return nil, "", fmt.Errorf("cannot fork an empty conversation")
		}
		if branchName == "" {
			branches, listErr := session.ListBranches(sourceSessionID, transcriptDir)
			if listErr != nil {
				return nil, "", fmt.Errorf("list existing branches: %w", listErr)
			}
			branchName = fmt.Sprintf("branch-%d", len(branches)+1)
		}
		if err := ctx.Err(); err != nil {
			return nil, "", fmt.Errorf("fork canceled before creation: %w", err)
		}
		forked, err := session.BranchSession(session.BranchOptions{
			SourceSessionID: sourceSessionID,
			MessageIndex:    messageCount,
			Dir:             transcriptDir,
		})
		if err != nil {
			return nil, "", fmt.Errorf("create fork: %w", err)
		}
		recorder := transcript.NewRecorder(forked.NewSessionID, transcriptDir)
		if err := recorder.RecordMetadata("branch_name", branchName); err != nil {
			return nil, "", fmt.Errorf("record fork branch name: %w", err)
		}
		if err := recorder.RecordMetadata("branch_source_turn", strconv.Itoa(messageCount)); err != nil {
			return nil, "", fmt.Errorf("record fork source turn: %w", err)
		}
		if err := recorder.RecordMetadata("forked", "true"); err != nil {
			return nil, "", fmt.Errorf("record fork marker: %w", err)
		}
		if err := recorder.Flush(); err != nil {
			return nil, "", fmt.Errorf("flush fork metadata: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, "", fmt.Errorf("fork canceled before child activation: %w", err)
		}
		resumed, err := e.resumeSessionForCommandTurn(
			ctx,
			forked.NewSessionID,
			turnID,
		)
		if err != nil {
			return nil, "", fmt.Errorf("resume forked session: %w", err)
		}
		result.Output = fmt.Sprintf(
			"Forked from turn %d. Now on branch: %s",
			messageCount,
			branchName,
		)
		return resumedSessionAttachment(resumed), "", nil
	case commands.ActionRename:
		name, err := result.RequiredString("name")
		if err != nil {
			return nil, "", err
		}
		sessionID, err := result.OptionalString("session_id")
		if err != nil {
			return nil, "", err
		}
		renamed, err := e.SessionService().Rename(ctx, sessionID, name)
		if err != nil {
			return nil, "", err
		}
		result.Output = fmt.Sprintf("Session %s renamed to: %s", renamed.SessionID, renamed.Name)
		return nil, "", nil
	case commands.ActionPermissions:
		operation, err := result.RequiredString("operation")
		if err != nil {
			return nil, "", err
		}
		ruleActionText, err := result.RequiredString("rule_action")
		if err != nil {
			return nil, "", err
		}
		rule, err := result.RequiredString("rule")
		if err != nil {
			return nil, "", err
		}
		destinationText, err := result.RequiredString("destination")
		if err != nil {
			return nil, "", err
		}
		ruleAction := permission.PermissionAction(ruleActionText)
		switch ruleAction {
		case permission.ActionAllow, permission.ActionDeny, permission.ActionAsk:
		default:
			return nil, "", fmt.Errorf("unsupported permission action %q", ruleActionText)
		}
		destination := permission.SettingsDestination(destinationText)
		switch destination {
		case permission.DestLocalSettings,
			permission.DestProjectSettings,
			permission.DestUserSettings:
		default:
			return nil, "", fmt.Errorf("unsupported permission destination %q", destinationText)
		}
		switch operation {
		case "add":
			if err := permission.PersistPermissionRules(
				e.GetCWD(),
				[]string{rule},
				ruleAction,
				destination,
			); err != nil {
				return nil, "", fmt.Errorf("add permission rule: %w", err)
			}
		case "remove":
			if err := permission.RemovePermissionRules(
				e.GetCWD(),
				[]string{rule},
				ruleAction,
				destination,
			); err != nil {
				return nil, "", fmt.Errorf("remove permission rule: %w", err)
			}
		default:
			return nil, "", fmt.Errorf("unsupported permission operation %q", operation)
		}
		return nil, "", nil
	case commands.ActionReload:
		reloaded, err := e.ReloadPluginCommands()
		if err != nil {
			return nil, "", fmt.Errorf("reload plugins: %w", err)
		}
		result.Output = fmt.Sprintf(
			"Reloaded: %d plugins, %d commands",
			reloaded.EnabledPlugins,
			reloaded.Commands,
		)
		return nil, "", nil
	default:
		return nil, "", fmt.Errorf("engine does not own action %q", result.Action)
	}
}

func formatSessionPage(page *session.SessionPage, currentID, search string) string {
	if page == nil || len(page.Sessions) == 0 {
		if strings.TrimSpace(search) != "" {
			return fmt.Sprintf("No saved sessions matched %q.", search)
		}
		return "No saved sessions found."
	}
	var builder strings.Builder
	if strings.TrimSpace(search) != "" {
		fmt.Fprintf(&builder, "Sessions matching %q (%d shown):\n", search, len(page.Sessions))
	} else {
		fmt.Fprintf(&builder, "Sessions (%d shown):\n", len(page.Sessions))
	}
	for _, info := range page.Sessions {
		marker := " "
		if info.SessionID == currentID {
			marker = ">"
		}
		title := strings.TrimSpace(info.CustomTitle)
		if title == "" {
			title = strings.TrimSpace(info.Summary)
		}
		if title == "" {
			title = strings.TrimSpace(info.FirstPrompt)
		}
		if title == "" {
			title = "(untitled)"
		}
		title = strings.Join(strings.Fields(title), " ")
		titleRunes := []rune(title)
		if len(titleRunes) > 72 {
			title = string(titleRunes[:69]) + "..."
		}
		modified := "unknown"
		if !info.LastModified.IsZero() {
			modified = info.LastModified.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(&builder, "%s %s  %s  %s\n", marker, info.SessionID, modified, title)
	}
	if page.HasMore {
		builder.WriteString("More sessions are available; narrow the search or increase the limit.\n")
	}
	builder.WriteString("Use /sessions resume <session-id> to resume.")
	return strings.TrimRight(builder.String(), "\n")
}

func resumedSessionAttachment(resumed *session.ResumedSession) *QueryEvent {
	if resumed == nil {
		return nil
	}
	return &QueryEvent{
		Type: EventAttachment,
		AttachmentMessage: &schema.Message{
			Role:    schema.User,
			Content: fmt.Sprintf("Resumed session %s (%d messages, ~%d tokens)", resumed.SessionID, len(resumed.Messages), resumed.TokenEstimate),
			Extra:   map[string]any{"is_meta": true, "attachment_kind": "session_resumed"},
		},
	}
}

func startedSessionAttachment(started *session.ResumedSession) *QueryEvent {
	if started == nil {
		return nil
	}
	return &QueryEvent{
		Type: EventAttachment,
		AttachmentMessage: &schema.Message{
			Role:    schema.User,
			Content: fmt.Sprintf("Started new session %s", started.SessionID),
			Extra:   map[string]any{"is_meta": true, "attachment_kind": "session_started"},
		},
	}
}
