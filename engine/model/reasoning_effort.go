package model

import (
	"fmt"
	"strings"
)

// ReasoningDialect identifies the provider wire contract used to lower one
// model-neutral reasoning effort. It deliberately does not expose SDK option
// types to configuration, session, or failover code.
type ReasoningDialect string

const (
	ReasoningDialectClaudeOutputConfig ReasoningDialect = "claude-output-config"
	ReasoningDialectOpenAIResponses    ReasoningDialect = "openai-responses"
	ReasoningDialectArkResponses       ReasoningDialect = "ark-responses"
	ReasoningDialectGeminiThinking     ReasoningDialect = "gemini-thinking"
	ReasoningDialectDeepSeek           ReasoningDialect = "deepseek"
	ReasoningDialectGLM                ReasoningDialect = "glm"
	ReasoningDialectKimi               ReasoningDialect = "kimi-responses"
)

// ResolvedReasoningEffort is the adapter-owned lowering of one canonical
// request value. CanonicalEffort remains stable across failover; WireEffort is
// recomputed for every candidate adapter.
type ResolvedReasoningEffort struct {
	CanonicalEffort string
	WireEffort      string
	Dialect         ReasoningDialect
}

type reasoningAdapterPolicy struct {
	provider string
	aliases  []string
	dialect  ReasoningDialect
	efforts  []string
}

var reasoningAdapterPolicies = []reasoningAdapterPolicy{
	{
		provider: "agenticopencodego",
		aliases:  []string{"opencode-go"},
		dialect:  ReasoningDialectOpenAIResponses,
		efforts:  []string{"low", "medium", "high", "xhigh", "max"},
	},
	{
		provider: "agenticclaude",
		aliases:  []string{"anthropic", "claude"},
		dialect:  ReasoningDialectClaudeOutputConfig,
		efforts:  []string{"low", "medium", "high", "xhigh", "max"},
	},
	{
		provider: "agenticopenai",
		aliases:  []string{"openai"},
		dialect:  ReasoningDialectOpenAIResponses,
		efforts:  []string{"none", "minimal", "low", "medium", "high", "xhigh"},
	},
	{
		provider: "agenticark",
		aliases:  []string{"ark", "volcengine"},
		dialect:  ReasoningDialectArkResponses,
		efforts:  []string{"minimal", "low", "medium", "high"},
	},
	{
		provider: "agenticgemini",
		aliases:  []string{"google", "gemini"},
		dialect:  ReasoningDialectGeminiThinking,
		efforts:  []string{"low", "high"},
	},
	{
		provider: "agenticdeepseek",
		aliases:  []string{"deepseek"},
		dialect:  ReasoningDialectDeepSeek,
		efforts:  []string{"none", "low", "high", "max"},
	},
	{
		provider: "agenticglm",
		aliases:  []string{"glm", "zhipu", "zai"},
		dialect:  ReasoningDialectGLM,
		efforts:  []string{"low", "high", "max"},
	},
	{provider: "agentickimi", aliases: []string{"kimi", "moonshot"}, dialect: ReasoningDialectKimi, efforts: []string{"low", "high", "max"}},
	{
		provider: "agenticqwen",
		aliases:  []string{"qwen", "dashscope"},
	},
}

// ResolveAdapterReasoningEffort validates one canonical effort against the
// selected adapter and returns its provider wire representation. Empty effort
// means provider default and intentionally produces no wire option.
func ResolveAdapterReasoningEffort(
	provider string,
	effort string,
) (ResolvedReasoningEffort, error) {
	policy, ok := reasoningPolicy(provider)
	if !ok {
		return ResolvedReasoningEffort{}, fmt.Errorf(
			"provider %q has no reasoning-effort adapter policy",
			strings.TrimSpace(provider),
		)
	}

	normalized, err := ValidateReasoningEffort(effort)
	if err != nil {
		return ResolvedReasoningEffort{}, err
	}
	if normalized == "" {
		return ResolvedReasoningEffort{Dialect: policy.dialect}, nil
	}
	if !containsReasoningEffort(policy.efforts, normalized) {
		return ResolvedReasoningEffort{}, fmt.Errorf(
			"provider %q cannot lower reasoning effort %q",
			policy.provider,
			normalized,
		)
	}

	resolved := ResolvedReasoningEffort{
		CanonicalEffort: normalized,
		WireEffort:      normalized,
		Dialect:         policy.dialect,
	}
	return resolved, nil
}

// SupportsAdapterReasoningEffort reports whether one provider adapter can
// lower an explicit effort value. It remains a small compatibility wrapper for
// callers that only need a predicate; new wire code should use the resolver.
func SupportsAdapterReasoningEffort(provider, effort string) bool {
	_, err := ResolveAdapterReasoningEffort(provider, effort)
	return err == nil
}

// AdapterReasoningEfforts returns the adapter's ordered canonical vocabulary.
// The returned slice is detached from the policy table.
func AdapterReasoningEfforts(provider string) []string {
	policy, ok := reasoningPolicy(provider)
	if !ok || len(policy.efforts) == 0 {
		return nil
	}
	return append([]string(nil), policy.efforts...)
}

// DefaultReasoningEfforts returns exact-model request capability metadata when
// both the built-in model catalog and its matching provider adapter establish
// the fact. Unknown or cross-provider model IDs deliberately remain unknown.
func DefaultReasoningEfforts(provider, modelID string) ([]string, bool) {
	if isOpenCodeGo(provider) {
		id := strings.TrimSpace(modelID)
		if wire, ok := SplitOpenCodeGoSelector(id); ok {
			id = wire
		}
		_, efforts := openCodeGoCapabilities(id)
		return append([]string(nil), efforts...), len(efforts) > 0
	}
	capabilities, ok := knownExactPortfolioCapabilities(modelID)
	if !ok || !capabilities.SupportsThinking {
		return nil, false
	}
	policy, ok := reasoningPolicy(provider)
	if !ok || len(policy.efforts) == 0 {
		return nil, false
	}
	modelPolicy, ok := reasoningPolicy(string(DetectProvider(capabilities.Name)))
	if !ok || modelPolicy.provider != policy.provider {
		return nil, false
	}
	if policy.dialect == ReasoningDialectDeepSeek {
		switch strings.ToLower(capabilities.Name) {
		case "deepseek-flash", "deepseek-v4-pro", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp":
		default:
			return nil, false
		}
	}
	if policy.dialect == ReasoningDialectGLM {
		switch strings.ToLower(capabilities.Name) {
		case "glm-5.3", "glm-5.3-flash", "glm-5.3-flashx":
		default:
			return nil, false
		}
	}
	if policy.dialect == ReasoningDialectKimi && capabilities.Name != "kimi-k3" {
		return nil, false
	}
	return append([]string(nil), policy.efforts...), true
}

func reasoningPolicy(provider string) (reasoningAdapterPolicy, bool) {
	normalized := strings.ToLower(strings.TrimSpace(provider))
	for _, policy := range reasoningAdapterPolicies {
		if normalized == policy.provider || containsReasoningEffort(policy.aliases, normalized) {
			return policy, true
		}
	}
	return reasoningAdapterPolicy{}, false
}

func containsReasoningEffort(values []string, effort string) bool {
	for _, value := range values {
		if value == effort {
			return true
		}
	}
	return false
}
