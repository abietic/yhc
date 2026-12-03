package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/compact"
	engineconfig "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

func childModelCallKey(agentID string, generation int64) string {
	return strings.TrimSpace(agentID) + ":" + fmt.Sprintf("%d", generation)
}

func (e *SubAgentExecutor) modelRoleAdmissionEnabled() bool {
	if e == nil || e.parentModelCallSnapshot == nil {
		return false
	}
	if _, ok := e.ModelResolver.(runtimeModelRoles); !ok {
		return false
	}
	return e.parentModelCallSnapshot() != nil
}

func (e *SubAgentExecutor) resolveNewChildModelCall(
	ctx context.Context,
	opts tools.AgentExecOptions,
	messages []*schema.Message,
) (roleModelCall, error) {
	role := modelRoleForAgentType(opts.SubagentType)
	var main *modelCallIdentity
	if e.parentModelCallSnapshot != nil {
		main = e.parentModelCallSnapshot()
	}
	var compatibilityModel model.BaseChatModel
	var compatibilitySelector string
	if (role == string(engineconfig.RoleExplore) ||
		role == string(engineconfig.RolePlan)) &&
		e.SubagentModel != nil {
		compatibilityModel = e.SubagentModel
		compatibilitySelector = e.SubagentModelSelector
	}
	return resolveRoleModelCall(
		ctx,
		e.ModelResolver,
		e.ChatModel,
		compatibilityModel,
		compatibilitySelector,
		main,
		role,
		provider.RoleRequirements{
			NeedReasoningHistory: messagesContainReasoning(messages),
			PromptTokens:         compact.EstimateTokenCount(messages),
		},
	)
}

func (e *SubAgentExecutor) resolveLegacyChildModelCall(
	opts tools.AgentExecOptions,
	messages []*schema.Message,
) (roleModelCall, error) {
	if e == nil || e.parentModelCallSnapshot == nil {
		return roleModelCall{}, fmt.Errorf(
			"legacy child has no admitted parent model binding",
		)
	}
	main := e.parentModelCallSnapshot()
	if main == nil {
		return roleModelCall{}, fmt.Errorf(
			"legacy child has no admitted parent model binding",
		)
	}
	role := modelRoleForAgentType(opts.SubagentType)
	identity := *main
	identity.Role = role
	identity.binding = main.binding.Clone()
	if role != string(engineconfig.RoleExplore) &&
		role != string(engineconfig.RolePlan) ||
		e.SubagentModel == nil {
		return roleModelCall{Model: e.ChatModel, Identity: &identity}, nil
	}
	selector := strings.TrimSpace(e.SubagentModelSelector)
	if selector == "" {
		return roleModelCall{}, fmt.Errorf(
			"trusted %s model injection requires a truthful model selector",
			role,
		)
	}
	roleResolver, ok := e.ModelResolver.(runtimeModelRoles)
	if !ok {
		return roleModelCall{}, fmt.Errorf(
			"trusted %s model injection has no role resolver",
			role,
		)
	}
	snapshot, err := roleResolver.ResolveRoleCall(
		provider.RoleResolutionInput{
			Role:         engineconfig.RoleMain,
			MainSelector: selector,
			Requirements: provider.RoleRequirements{
				NeedReasoningHistory: messagesContainReasoning(messages),
				PromptTokens:         compact.EstimateTokenCount(messages),
			},
		},
	)
	if err != nil {
		return roleModelCall{}, err
	}
	snapshot.Role = engineconfig.ModelRole(role)
	snapshot.Source = provider.RoleCallSourceCompatibility
	compatibilityIdentity, err := modelCallIdentityFromRoleSnapshot(snapshot)
	if err != nil {
		return roleModelCall{}, err
	}
	return roleModelCall{
		Model:    e.SubagentModel,
		Identity: compatibilityIdentity,
	}, nil
}

func messagesContainReasoning(messages []*schema.Message) bool {
	for _, message := range messages {
		if message != nil && strings.TrimSpace(message.ReasoningContent) != "" {
			return true
		}
	}
	return false
}

func (e *SubAgentExecutor) reAdmitPersistedChildModelCall(
	ctx context.Context,
	metadata *session.SessionMetadataFull,
) (roleModelCall, error) {
	if metadata == nil ||
		strings.TrimSpace(metadata.ModelRole) == "" ||
		metadata.ModelBinding == nil {
		return roleModelCall{}, fmt.Errorf(
			"subagent: persisted model role admission is incomplete",
		)
	}
	role := normalizeModelRole(metadata.ModelRole)
	if role == string(engineconfig.RoleMain) ||
		role != strings.ToLower(strings.TrimSpace(metadata.ModelRole)) {
		return roleModelCall{}, fmt.Errorf(
			"subagent: persisted model role %q is invalid",
			metadata.ModelRole,
		)
	}
	agentRole := strings.TrimSpace(metadata.AgentRole)
	if agentRole == "" {
		return roleModelCall{}, fmt.Errorf(
			"subagent: persisted model role %q has no original Agent role",
			metadata.ModelRole,
		)
	}
	if expected := modelRoleForAgentType(agentRole); expected != role {
		return roleModelCall{}, fmt.Errorf(
			"subagent: persisted model role %q does not match Agent role %q",
			metadata.ModelRole,
			metadata.AgentRole,
		)
	}
	checker := &QueryEngine{config: QueryEngineConfig{
		ModelResolver: e.ModelResolver,
	}}
	admission := checker.admitResumedModelBinding(
		ctx,
		metadata.ModelBinding,
		metadata.Model,
		0,
	)
	if admission.block != nil {
		return roleModelCall{}, fmt.Errorf(
			"subagent: persisted model binding rejected: %s",
			admission.block.Code,
		)
	}
	if admission.binding == nil {
		return roleModelCall{}, fmt.Errorf(
			"subagent: persisted model binding could not be re-admitted",
		)
	}
	identity := modelCallIdentityFromBinding(role, admission.binding)
	if identity == nil {
		return roleModelCall{}, fmt.Errorf(
			"subagent: persisted model binding is invalid",
		)
	}
	return roleModelCall{Model: e.ChatModel, Identity: identity}, nil
}

// A successful admission pins the definition and model for exactly one runner
// generation. Reloads can then affect later launches without changing this one.
type admittedChildExecution struct {
	role BuiltInAgentDef
	call roleModelCall
}

func (e *SubAgentExecutor) storeAdmittedChild(opts tools.AgentExecOptions, role BuiltInAgentDef, call roleModelCall) {
	if call.Identity != nil {
		identity := *call.Identity
		identity.binding = call.Identity.binding.Clone()
		call.Identity = &identity
	}
	e.admittedChildrenMu.Lock()
	defer e.admittedChildrenMu.Unlock()
	if e.admittedChildren == nil {
		e.admittedChildren = make(map[string]admittedChildExecution)
	}
	e.admittedChildren[childModelCallKey(opts.AgentID, opts.Generation)] = admittedChildExecution{role: role, call: call}
}

func (e *SubAgentExecutor) takeAdmittedChild(agentID string, generation int64) (admittedChildExecution, bool) {
	key := childModelCallKey(agentID, generation)
	e.admittedChildrenMu.Lock()
	defer e.admittedChildrenMu.Unlock()
	admitted, ok := e.admittedChildren[key]
	delete(e.admittedChildren, key)
	return admitted, ok
}

type admittedChildContextKey struct {
	executor   *SubAgentExecutor
	agentID    string
	generation int64
}

// BindAdmittedAgentContext transfers the reservation to this particular
// execution attempt. The runner can now drop it on any pre-dispatch failure.
func (e *SubAgentExecutor) BindAdmittedAgentContext(ctx context.Context, opts tools.AgentExecOptions) context.Context {
	admitted, ok := e.takeAdmittedChild(opts.AgentID, opts.Generation)
	if !ok {
		return ctx
	}
	return context.WithValue(ctx, admittedChildContextKey{e, opts.AgentID, opts.Generation}, admitted)
}
