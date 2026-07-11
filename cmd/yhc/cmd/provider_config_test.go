package cmd

import (
	"testing"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/provider"
)

func TestResolveProviderInputPreservesSourceLayers(t *testing.T) {
	previousProvider := providerFlag
	previousModel := modelFlag
	previousAPIKey := apiKeyFlag
	previousBaseURL := baseURLFlag
	t.Cleanup(func() {
		providerFlag = previousProvider
		modelFlag = previousModel
		apiKeyFlag = previousAPIKey
		baseURLFlag = previousBaseURL
	})

	providerFlag = "openai"
	modelFlag = "gpt-4o"
	apiKeyFlag = "flag-key"
	baseURLFlag = "https://flag.example/v1"
	input := resolveProviderInput(&config.Config{
		Provider:   "anthropic",
		Model:      "claude-sonnet-4-6",
		APIBaseURL: "https://config.example",
		ModelAliases: map[string]string{
			"fast": "openai:gpt-4o-mini",
		},
	})
	input.Getenv = func(name string) string {
		values := map[string]string{"PROV": "deepseek", "PROV_API_KEY": "env-key"}
		return values[name]
	}
	input.CredentialLookup = func(string) (string, bool, error) { return "", false, nil }

	resolved, err := provider.ResolveConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Provider != provider.ProviderAgenticOpenAI || resolved.Model != "gpt-4o" {
		t.Fatalf("resolved provider = %s:%s", resolved.Provider, resolved.Model)
	}
	if resolved.APIKey != "flag-key" || resolved.BaseURL != "https://flag.example/v1" {
		t.Fatalf("resolved credentials = key %q, base %q", resolved.APIKey, resolved.BaseURL)
	}
	if resolved.ModelAliases["fast"] != "openai:gpt-4o-mini" {
		t.Fatalf("model aliases = %#v", resolved.ModelAliases)
	}
}

func TestResolveFallbackModelPriority(t *testing.T) {
	previous := fallbackModelFlag
	t.Cleanup(func() { fallbackModelFlag = previous })
	appConfig := &config.Config{FallbackModel: "config-fallback"}

	t.Setenv("PROV_FALLBACK_MODEL", "env-fallback")
	fallbackModelFlag = "flag-fallback"
	if got := resolveFallbackModel(appConfig); got != "flag-fallback" {
		t.Fatalf("flag fallback = %q", got)
	}
	fallbackModelFlag = ""
	if got := resolveFallbackModel(appConfig); got != "env-fallback" {
		t.Fatalf("environment fallback = %q", got)
	}
	t.Setenv("PROV_FALLBACK_MODEL", "")
	if got := resolveFallbackModel(appConfig); got != "config-fallback" {
		t.Fatalf("config fallback = %q", got)
	}
}
