package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/permission"
)

func (a *App) ensureTaskEntry(id string) *taskEntry {
	entry, ok := a.activeTasks[id]
	if !ok {
		entry = &taskEntry{taskID: id}
		a.activeTasks[id] = entry
	}
	return entry
}

func (a *App) projectTaskProgress(event *engine.TaskProgressEvent) {
	if a.engine != nil {
		return
	}
	if event != nil {
		if event.Subtype == "done" || event.Type == "done" {
			// Task completed — remove from active tree
			delete(a.activeTasks, event.TaskID)
		} else {
			entry := a.ensureTaskEntry(event.TaskID)
			if event.Description != "" {
				entry.description = event.Description
			}
			if event.ToolUseID != "" {
				entry.toolUseID = event.ToolUseID
			}
			if event.LastToolName != "" {
				entry.lastTool = event.LastToolName
			}
			if event.Summary != "" {
				entry.summary = event.Summary
			}
			entry.toolUses = event.Usage.ToolUses
			entry.totalTokens = event.Usage.TotalTokens
			entry.durationMS = event.Usage.DurationMS
		}
	}
	a.updateLayout()
}

func (a *App) projectTaskLifecycle(event *engine.TaskLifecycleEvent) {
	if a.engine != nil {
		return
	}
	if event != nil {
		if event.TaskID == "" {
			return
		}
		entry := a.ensureTaskEntry(event.TaskID)
		entry.local = true
		entry.description = event.Subject
		entry.activeForm = event.ActiveForm
		entry.status = event.Status
		entry.phase = event.Phase
		entry.owner = event.Owner
	}
	a.updateLayout()
}

func (a *App) projectHookResponse(event *engine.HookResponseEvent) {
	if event == nil {
		return
	}

	label := strings.TrimSpace(event.StatusMessage)
	if label == "" {
		label = "Background hook"
	}
	if event.Phase == "running" {
		if event.StatusMessage != "" {
			a.setAsyncHookStatus(event.HookID, event.StatusMessage, true)
		}
		return
	}
	a.setAsyncHookStatus(event.HookID, "", false)
	switch event.Outcome {
	case "failed", "timed_out", "cancelled":
		a.showNotification(fmt.Sprintf("%s %s (exit %d)", label, strings.ReplaceAll(event.Outcome, "_", " "), event.ExitCode), NotifyWarning)
	default:
		if event.StatusMessage != "" {
			a.showToast(label + " completed")
		}
	}
}

func (a *App) projectPermissionReview(event *engine.PermissionReviewEvent) {
	if event == nil {
		return
	}

	tool := permissionReviewDisplayToken(event.CanonicalTool, "tool")
	switch event.Phase {
	case engine.PermissionReviewChecking:
		a.permissionReview = tool
	case engine.PermissionReviewCompleted:
		a.permissionReview = ""
		decision := permissionReviewDisplayToken(event.Decision, "unknown")
		reason := permissionReviewDisplayToken(event.ReasonCode, "unknown")
		a.showToast(fmt.Sprintf(
			"Advisory permission review completed for %s: %s (%s)",
			tool,
			decision,
			reason,
		))
	case engine.PermissionReviewUnavailable:
		a.permissionReview = ""
		reason := permissionReviewDisplayToken(event.ReasonCode, "unavailable")
		a.showNotification(fmt.Sprintf(
			"Advisory permission review unavailable for %s: %s",
			tool,
			reason,
		), NotifyWarning)
	}
}

func (a *App) projectPermissionRequest(evt engine.QueryEvent) tea.Cmd {
	req := evt.PermissionRequest
	if req == nil {
		return nil
	}

	// Structured PermissionPromptFn owns presentation. The matching
	// coordinator event still updates runtime state and transcripts, but
	// must not enqueue a second dialog for the same request.
	if req.Source == "coordinator" {
		return nil
	}
	inputJSON, _ := json.Marshal(req.Input)
	kind := threadAttentionPermission
	switch req.Kind {
	case engine.PermissionInteractionKindRepeatedTool:
		kind = threadAttentionRepeatedTool
	case engine.PermissionInteractionKindQuestion:
		kind = threadAttentionQuestion
	case engine.PermissionInteractionKindPlanApproval:
		kind = threadAttentionPlan
	}
	var responseCh chan PermissionResponse
	source := req.Source
	if source == "" {
		source = "prompter"
	}
	if source != "callback" {
		responseCh = make(chan PermissionResponse, 1)
		go func(request engine.PermissionPromptRequest) {
			resp := <-responseCh
			if a.engine != nil {
				if source == "project_graph" {
					responseData := a.takeThreadAttentionResponse(
						request.ToolUseID,
					)
					a.engine.ResolvePermissionInteraction(
						request.ToolUseID,
						permissionInteractionResult(
							request,
							resp,
							responseData,
						),
					)
					return
				}
				decision := permission.DecisionDeny
				if resp == PermissionAllow ||
					resp == PermissionAllowSession ||
					resp == PermissionAllowAlways {
					decision = permission.DecisionAllow
				}
				a.engine.ResolvePermission(
					request.ToolUseID,
					decision,
					"",
				)
			}
		}(engine.PermissionPromptRequest{
			Kind:               req.Kind,
			Attempt:            req.Attempt,
			Source:             req.Source,
			ToolName:           req.ToolName,
			CanonicalToolName:  req.CanonicalToolName,
			ToolUseID:          req.ToolUseID,
			Input:              req.Input,
			Message:            req.Message,
			SessionScope:       req.Message,
			SessionID:          evt.SessionID,
			ThreadID:           evt.ThreadID,
			AgentID:            evt.AgentID,
			PlanApproval:       req.PlanApproval,
			Presentation:       req.Presentation,
			DecisionConstraint: req.DecisionConstraint,
		})
	}
	return a.enqueueThreadAttention(threadAttentionRequest{
		ID: req.ToolUseID, ThreadID: evt.ThreadID, AgentID: evt.AgentID,
		Kind: kind, Tool: req.ToolName, Input: string(inputJSON), SessionScope: req.Message, Attempt: req.Attempt,
		SessionID: evt.SessionID, Source: source,
		PlanApproval: req.PlanApproval, responseCh: responseCh,
		decisionConstraint: req.DecisionConstraint,
	})
}
