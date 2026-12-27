package model

import "strings"

func isOpenCodeGo(provider string) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	return p == "opencode-go" || p == "agenticopencodego"
}

// Curated tool-capable routes from https://opencode.ai/inference/go/v1/models.
// Keep this separate from modelTable: a substring match must not substitute a
// direct vendor's capabilities, limits, pricing or efforts for a Go account.
var openCodeGoModels = []struct {
	id, label       string
	context, output int
	images          bool
	efforts         []string
}{
	{"kimi-k3", "Kimi K3", 1048576, 1048576, true, []string{"max"}},
	{"kimi-k3.1-pro", "Kimi K3.1 Pro", 1048576, 1048576, true, []string{"low", "high", "max"}},
	{"kimi-k3.2-flash", "Kimi K3.2 Flash", 1048576, 1048576, true, []string{"low", "high", "max"}},
	{"deepseek-v4.1-flash", "DeepSeek V4.1 Flash", 1000000, 384000, true, []string{"low", "high", "max"}},
	{"deepseek-v4-pro", "DeepSeek V4 Pro", 1000000, 384000, false, []string{"high", "max"}},
	{"glm-5.3", "GLM 5.3", 1000000, 131072, false, []string{"low", "high", "max"}},
	{"glm-5.4", "GLM 5.4", 1000000, 131072, true, []string{"low", "high", "max"}},
	{"minimax-m4", "MiniMax M4", 1000000, 262144, true, []string{"low", "medium", "high", "xhigh", "max"}},
	{"qwen4-max", "Qwen4 Max", 1000000, 262144, true, []string{"low", "high", "xhigh"}},
}

// OpenCodeGoSelector qualifies a wire model for catalog lookups only.
func OpenCodeGoSelector(id string) string {
	id = strings.TrimSpace(id)
	if wire, ok := SplitOpenCodeGoSelector(id); ok {
		id = wire
	}
	return "opencode-go/" + id
}

// SplitOpenCodeGoSelector recognizes the native slash and YHC colon forms.
// Preserve the wire ID exactly, including any vendor namespace.
func SplitOpenCodeGoSelector(selector string) (string, bool) {
	for _, prefix := range []string{"opencode-go/", "opencode-go:", "agenticopencodego:"} {
		if len(selector) >= len(prefix) && strings.EqualFold(selector[:len(prefix)], prefix) {
			return strings.TrimSpace(selector[len(prefix):]), true
		}
	}
	return "", false
}

func openCodeGoCapabilities(id string) (*ModelCapabilities, []string) {
	for _, entry := range openCodeGoModels {
		if strings.EqualFold(entry.id, id) {
			return &ModelCapabilities{
				Name: "opencode-go/" + entry.id, ContextWindow: entry.context, MaxOutputTokens: entry.output,
				SupportsImages: entry.images, SupportsThinking: true, SupportsTools: true,
				SupportsStreaming: true, SupportsSystemPrompt: true,
			}, entry.efforts
		}
	}
	return nil, nil
}
