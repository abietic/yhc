package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/commands"
	modelcaps "github.com/abietic/yhc/engine/model"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/provider"
)

// CommandContext returns the live, detached command capability snapshot used
// by dispatch and entrypoint discovery.
func (e *QueryEngine) CommandContext() *commands.CommandContext {
	if e == nil {
		return &commands.CommandContext{}
	}
	return &commands.CommandContext{
		SessionID: e.SessionID(),
		CWD:       e.GetCWD(),
		Model:     e.GetModelName(),
		Messages:  e.GetMessages(),
		Engine:    e,
	}
}

// ModelResolver is the provider-owned, side-effect-free model resolution
// boundary used by execution controls. provider.Runtime satisfies it.
type ModelResolver interface {
	ResolveModel(modelSpec string) (provider.ResolvedConfig, error)
}

// ModelResolverFunc adapts deterministic fixtures and embedded runtimes to the
// provider resolution boundary without constructing a second router.
type ModelResolverFunc func(modelSpec string) (provider.ResolvedConfig, error)

func (f ModelResolverFunc) ResolveModel(modelSpec string) (provider.ResolvedConfig, error) {
	return f(modelSpec)
}

// ModelControlState is the effective provider/model capability returned after
// validation or mutation.
type ModelControlState struct {
	Requested               string
	Provider                provider.Provider
	Model                   string
	SupportsReasoningEffort bool
	ReasoningEffort         string
}

func (e *QueryEngine) resolveModelControl(
	ctx context.Context,
	modelSpec string,
) (ModelControlState, error) {
	if e == nil {
		return ModelControlState{}, fmt.Errorf("query engine is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ModelControlState{}, fmt.Errorf("model resolution canceled: %w", err)
	}
	requested := strings.TrimSpace(modelSpec)
	if requested == "" {
		requested = e.GetModelName()
	}
	if requested == "" {
		return ModelControlState{}, fmt.Errorf("model is required")
	}
	resolver := e.config.ModelResolver
	if resolver == nil {
		return ModelControlState{}, fmt.Errorf("provider model inventory is unavailable")
	}
	resolved, err := resolver.ResolveModel(requested)
	if err != nil {
		return ModelControlState{}, fmt.Errorf("resolve model %q: %w", requested, err)
	}
	if strings.TrimSpace(string(resolved.Provider)) == "" ||
		strings.TrimSpace(resolved.Model) == "" {
		return ModelControlState{}, fmt.Errorf(
			"provider model inventory returned an incomplete route for %q",
			requested,
		)
	}
	if err := ctx.Err(); err != nil {
		return ModelControlState{}, fmt.Errorf("model resolution canceled: %w", err)
	}
	capabilities := modelcaps.GetCapabilities(resolved.Model)
	return ModelControlState{
		Requested: requested,
		Provider:  resolved.Provider,
		Model:     resolved.Model,
		SupportsReasoningEffort: resolved.Provider == provider.ProviderAgenticClaude &&
			capabilities.SupportsThinking,
		ReasoningEffort: e.ReasoningEffort(),
	}, nil
}

// ChangeModel validates the provider route before one model mutation. The
// requested route spec is retained so provider-qualified custom models and
// configured aliases keep their routing identity.
func (e *QueryEngine) ChangeModel(
	ctx context.Context,
	modelSpec string,
) (ModelControlState, error) {
	return e.changeModel(ctx, modelSpec, "")
}

// SetModel preserves the pre-P16.5a source-compatible setter while reusing the
// validated execution-control boundary. Validation or active-turn failures are
// fail-closed because the legacy signature cannot return them.
//
// Deprecated: use ChangeModel and handle its returned state and error.
func (e *QueryEngine) SetModel(modelSpec string) {
	_, _ = e.ChangeModel(context.Background(), modelSpec)
}

func (e *QueryEngine) changeModelForCommandTurn(
	ctx context.Context,
	modelSpec string,
	turnID string,
) (ModelControlState, error) {
	return e.changeModel(ctx, modelSpec, strings.TrimSpace(turnID))
}

func (e *QueryEngine) changeModel(
	ctx context.Context,
	modelSpec string,
	ownerTurnID string,
) (ModelControlState, error) {
	state, err := e.resolveModelControl(ctx, modelSpec)
	if err != nil {
		return ModelControlState{}, err
	}
	if err := e.lockExecutionControlMutation(ownerTurnID); err != nil {
		return ModelControlState{}, err
	}
	e.mu.Lock()
	e.config.Model = state.Requested
	e.deprecationWarning = modelcaps.CheckDeprecation(state.Model)
	if !state.SupportsReasoningEffort {
		e.reasoningEffort = ""
	}
	if e.subagentExecutor != nil {
		e.subagentExecutor.ParentModelName = state.Requested
	}
	state.ReasoningEffort = e.reasoningEffort
	e.mu.Unlock()
	e.planMu.Unlock()
	_ = e.persistSessionCheckpoint("")
	return state, nil
}

// ReasoningEffortCapability returns the exact runtime capability used by
// command discovery and mutation admission.
func (e *QueryEngine) ReasoningEffortCapability(
	ctx context.Context,
) (bool, string, error) {
	state, err := e.resolveModelControl(ctx, e.GetModelName())
	if err != nil {
		return false, "", err
	}
	if !state.SupportsReasoningEffort {
		return false, fmt.Sprintf(
			"%s model %q does not expose compatible reasoning effort",
			state.Provider,
			state.Model,
		), nil
	}
	return true, "", nil
}

// ReasoningEffort returns the effective provider reasoning effort. Empty means
// provider default.
func (e *QueryEngine) ReasoningEffort() string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reasoningEffort
}

// ChangeReasoningEffort validates the current provider/model capability before
// changing the value supplied to subsequent model requests.
func (e *QueryEngine) ChangeReasoningEffort(
	ctx context.Context,
	level string,
) (string, error) {
	return e.changeReasoningEffort(ctx, level, "")
}

func (e *QueryEngine) changeReasoningEffortForCommandTurn(
	ctx context.Context,
	level string,
	turnID string,
) (string, error) {
	return e.changeReasoningEffort(ctx, level, strings.TrimSpace(turnID))
}

func (e *QueryEngine) changeReasoningEffort(
	ctx context.Context,
	level string,
	ownerTurnID string,
) (string, error) {
	level = strings.ToLower(strings.TrimSpace(level))
	switch level {
	case "default", "low", "medium", "high", "max":
	default:
		return "", fmt.Errorf("unsupported reasoning effort %q", level)
	}
	modelSpec := e.GetModelName()
	state, err := e.resolveModelControl(ctx, modelSpec)
	if err != nil {
		return "", err
	}
	if !state.SupportsReasoningEffort {
		return "", fmt.Errorf(
			"%s model %q does not support compatible reasoning effort",
			state.Provider,
			state.Model,
		)
	}
	if err := e.lockExecutionControlMutation(ownerTurnID); err != nil {
		return "", err
	}
	defer e.planMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.config.Model != modelSpec {
		return "", fmt.Errorf("model changed while reasoning effort was being applied")
	}
	if level == "default" {
		e.reasoningEffort = ""
		return "default", nil
	}
	e.reasoningEffort = level
	return e.reasoningEffort, nil
}

// lockExecutionControlMutation serializes external execution controls with
// turn admission. A command may mutate only from the exact turn that owns the
// boundary; ACP/TUI direct controls must wait until no turn is active.
func (e *QueryEngine) lockExecutionControlMutation(ownerTurnID string) error {
	if e == nil {
		return fmt.Errorf("query engine is nil")
	}
	e.planMu.Lock()
	activeTurnID := strings.TrimSpace(e.planActiveTurnID)
	if activeTurnID == "" ||
		(ownerTurnID != "" && ownerTurnID == activeTurnID) {
		return nil
	}
	e.planMu.Unlock()
	return fmt.Errorf(
		"execution control cannot change while turn %s owns the runtime boundary",
		activeTurnID,
	)
}

// ResolveModelControl exposes side-effect-free provider/model resolution to
// entrypoint projections such as ACP configuration options.
func (e *QueryEngine) ResolveModelControl(
	ctx context.Context,
	modelSpec string,
) (ModelControlState, error) {
	return e.resolveModelControl(ctx, modelSpec)
}

// SetPermissionModeConfirmed is the external execution-control adapter. Bypass
// mode is fail-closed unless the caller carries an explicit confirmation from
// its own interaction contract.
func (e *QueryEngine) SetPermissionModeConfirmed(
	mode permission.Mode,
	bypassConfirmed bool,
) error {
	if !userSelectablePermissionMode(mode) {
		return fmt.Errorf("unsupported permission mode %q", mode)
	}
	if mode == permission.ModeBypassPermissions && !bypassConfirmed {
		return fmt.Errorf("bypassPermissions requires explicit risk confirmation")
	}
	return e.setPermissionMode(mode)
}

func userSelectablePermissionMode(mode permission.Mode) bool {
	switch mode {
	case permission.ModeDefault,
		permission.ModePlan,
		permission.ModeAcceptEdits,
		permission.ModeBypassPermissions,
		permission.ModeDontAsk,
		permission.ModeAuto:
		return true
	default:
		return false
	}
}
