package engine

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

// PlanPhase is the QueryEngine-owned Plan lifecycle phase.
type PlanPhase string

const (
	PlanPhaseInactive         PlanPhase = "inactive"
	PlanPhaseActive           PlanPhase = "active"
	PlanPhaseAwaitingApproval PlanPhase = "awaiting_approval"
)

// PlanState is the authoritative in-memory Plan snapshot for one QueryEngine.
// P17.0 uses Inactive and Active. AwaitingApproval and ApprovalRequestID are
// reserved for P17.1; durable persistence and cold normalization remain P17.2.
type PlanState struct {
	Phase             PlanPhase
	PlanFileIdentity  string
	ReturnMode        permission.Mode
	ApprovalRequestID string
	Revision          uint64
}

// ErrPlanTransitionInFlight reports an external mode change that lost the
// serialized safe-boundary race to an active turn.
var ErrPlanTransitionInFlight = errors.New(
	"cannot change Plan state while a turn is active",
)

type planTransitionSource string

const (
	planTransitionTool     planTransitionSource = "tool"
	planTransitionExternal planTransitionSource = "external"
)

type planTurnSnapshot struct {
	State PlanState
	Mode  permission.Mode
}

type planTransitionRequest struct {
	Source    planTransitionSource
	TurnID    string
	RequestID string
	Mode      permission.Mode
}

func initialPlanState(config QueryEngineConfig) PlanState {
	state := PlanState{
		Phase: PlanPhaseInactive,
		PlanFileIdentity: tools.GetPlanFilePath(
			config.SessionID,
			config.AgentID,
		),
		ReturnMode: permission.ModeDefault,
	}
	if config.PermissionMode == permission.ModePlan {
		state.Phase = PlanPhaseActive
		state.Revision = 1
	}
	return state
}

// PlanState returns a defensive snapshot of the engine-owned Plan state.
func (e *QueryEngine) PlanState() PlanState {
	if e == nil {
		return PlanState{Phase: PlanPhaseInactive}
	}
	e.planMu.Lock()
	defer e.planMu.Unlock()
	return e.planState
}

func (e *QueryEngine) beginPlanTurn(turnID string) (planTurnSnapshot, error) {
	turnID = strings.TrimSpace(turnID)
	if turnID == "" {
		return planTurnSnapshot{}, fmt.Errorf("plan turn requires an identity")
	}
	e.planMu.Lock()
	defer e.planMu.Unlock()
	if e.planActiveTurnID != "" {
		return planTurnSnapshot{}, fmt.Errorf(
			"%w: turn %s owns the boundary",
			ErrPlanTransitionInFlight,
			e.planActiveTurnID,
		)
	}
	e.planActiveTurnID = turnID
	e.mu.Lock()
	mode := e.config.PermissionMode
	e.mu.Unlock()
	if mode == "" {
		mode = permission.ModeDefault
	}
	if e.planState.Phase == PlanPhaseActive {
		mode = permission.ModePlan
	}
	return planTurnSnapshot{State: e.planState, Mode: mode}, nil
}

func (e *QueryEngine) endPlanTurn(turnID string) {
	if e == nil {
		return
	}
	e.planMu.Lock()
	if e.planActiveTurnID == strings.TrimSpace(turnID) {
		e.planActiveTurnID = ""
	}
	e.planMu.Unlock()
}

func (e *QueryEngine) applyPlanTransition(
	request planTransitionRequest,
) (*PlanStateTransitionEvent, bool, error) {
	if e == nil {
		return nil, false, fmt.Errorf("nil QueryEngine")
	}
	request.TurnID = strings.TrimSpace(request.TurnID)
	request.RequestID = strings.TrimSpace(request.RequestID)
	if request.RequestID == "" {
		return nil, false, fmt.Errorf(
			"plan transition requires a request identity",
		)
	}
	if !knownPermissionMode(request.Mode) {
		return nil, false, fmt.Errorf(
			"unknown permission mode %q",
			request.Mode,
		)
	}

	e.planMu.Lock()
	defer e.planMu.Unlock()
	switch request.Source {
	case planTransitionTool:
		if request.TurnID == "" ||
			request.TurnID != e.planActiveTurnID {
			return nil, false, fmt.Errorf(
				"%w: tool turn %q does not own boundary %q",
				ErrPlanTransitionInFlight,
				request.TurnID,
				e.planActiveTurnID,
			)
		}
	case planTransitionExternal:
		if e.planActiveTurnID != "" {
			return nil, false, fmt.Errorf(
				"%w: turn %s owns the boundary",
				ErrPlanTransitionInFlight,
				e.planActiveTurnID,
			)
		}
		if e.sessionState != nil &&
			e.sessionState.GetState() != session.StateIdle {
			return nil, false, fmt.Errorf(
				"%w: session is %s",
				ErrPlanTransitionInFlight,
				e.sessionState.GetState(),
			)
		}
	default:
		return nil, false, fmt.Errorf(
			"unknown Plan transition source %q",
			request.Source,
		)
	}

	e.mu.Lock()
	currentMode := e.config.PermissionMode
	if currentMode == "" {
		currentMode = permission.ModeDefault
	}
	fromPhase := e.planState.Phase
	targetPhase := PlanPhaseInactive
	if request.Mode == permission.ModePlan {
		targetPhase = PlanPhaseActive
	}

	if request.Source == planTransitionTool {
		if request.Mode == permission.ModePlan {
			if fromPhase != PlanPhaseInactive {
				e.mu.Unlock()
				return nil, false, fmt.Errorf(
					"EnterPlanMode requires inactive phase, got %s",
					fromPhase,
				)
			}
		} else {
			if request.Mode != permission.ModeDefault {
				e.mu.Unlock()
				return nil, false, fmt.Errorf(
					"tool Plan exit cannot target permission mode %q",
					request.Mode,
				)
			}
			if fromPhase != PlanPhaseActive {
				e.mu.Unlock()
				return nil, false, fmt.Errorf(
					"ExitPlanMode requires active phase, got %s",
					fromPhase,
				)
			}
		}
	} else if currentMode == request.Mode && fromPhase == targetPhase {
		e.mu.Unlock()
		return nil, false, nil
	}

	next := e.planState
	if targetPhase == PlanPhaseActive && fromPhase != PlanPhaseActive {
		if currentMode != permission.ModePlan {
			next.ReturnMode = currentMode
		}
	}
	next.Phase = targetPhase
	next.ApprovalRequestID = ""
	next.Revision++
	e.planState = next
	e.config.PermissionMode = request.Mode
	if e.subagentExecutor != nil {
		e.subagentExecutor.PermissionMode = request.Mode
	}
	e.mu.Unlock()

	event := &PlanStateTransitionEvent{
		FromPhase:         fromPhase,
		Phase:             next.Phase,
		PermissionMode:    request.Mode,
		PlanFileIdentity:  next.PlanFileIdentity,
		ReturnMode:        next.ReturnMode,
		ApprovalRequestID: next.ApprovalRequestID,
		RequestID:         request.RequestID,
		Revision:          next.Revision,
		Source:            string(request.Source),
	}
	return event, true, nil
}

func (e *QueryEngine) transitionPermissionModeForTurn(
	turnID string,
	emit func(QueryEvent) bool,
	toolCtx *ToolUseContext,
	mode permission.Mode,
	requestID string,
) (*ToolUseContext, func(), error) {
	transition, changed, err := e.applyPlanTransition(
		planTransitionRequest{
			Source:    planTransitionTool,
			TurnID:    turnID,
			RequestID: requestID,
			Mode:      mode,
		},
	)
	if err != nil {
		return toolCtx, nil, err
	}
	applyPermissionModeToToolContext(toolCtx, mode)
	if !changed || transition == nil {
		return toolCtx, nil, nil
	}

	event := QueryEvent{
		Type:                EventPlanStateTransition,
		PlanStateTransition: transition,
	}
	event.CausationID = transition.RequestID
	var once sync.Once
	publish := func() {
		once.Do(func() {
			if emit != nil {
				emit(event)
			}
			if e.sessionState != nil {
				e.sessionState.NotifyPermissionModeChanged(
					string(transition.PermissionMode),
				)
			}
			_ = e.persistSessionCheckpoint("")
		})
	}
	return toolCtx, publish, nil
}

// SetPermissionMode serializes external mode changes with Plan tool
// transitions. An active turn wins the boundary and external callers must
// retry after it settles.
func (e *QueryEngine) SetPermissionMode(mode permission.Mode) error {
	requestID := generateUUID()
	transition, changed, err := e.applyPlanTransition(
		planTransitionRequest{
			Source:    planTransitionExternal,
			RequestID: requestID,
			Mode:      mode,
		},
	)
	if err != nil || !changed || transition == nil {
		return err
	}
	event := QueryEvent{
		Type:                EventPlanStateTransition,
		PlanStateTransition: transition,
	}
	event.CausationID = transition.RequestID
	e.decorateRuntimeEvent("external-plan-"+requestID, event)
	if e.sessionState != nil {
		e.sessionState.NotifyPermissionModeChanged(
			string(transition.PermissionMode),
		)
	}
	_ = e.persistSessionCheckpoint("")
	return nil
}

func knownPermissionMode(mode permission.Mode) bool {
	switch mode {
	case permission.ModeDefault,
		permission.ModePlan,
		permission.ModeAcceptEdits,
		permission.ModeBypassPermissions,
		permission.ModeDontAsk,
		permission.ModeAuto,
		permission.ModeBubble:
		return true
	default:
		return false
	}
}
