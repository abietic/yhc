package cmd

import (
	"testing"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/provider"
)

func TestResolveProviderInputPreservesSourceLayers(t *testing.T) {
	flags := runtimeFlags{
		provider: "openai",
		model:    "gpt-4o",
		apiKey:   "flag-key",
		baseURL:  "https://flag.example/v1",
	}
	input := resolveProviderInput(&config.Config{
		Provider:   "anthropic",
		Model:      "claude-sonnet-4-6",
		APIBaseURL: "https://config.example",
		ModelAliases: map[string]string{
			"fast": "openai:gpt-4o-mini",
		},
	}, flags)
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
	appConfig := &config.Config{FallbackModel: "config-fallback"}
	flags := runtimeFlags{fallbackModel: "flag-fallback"}

	t.Setenv("PROV_FALLBACK_MODEL", "env-fallback")
	if got := resolveFallbackModel(appConfig, flags); got != "flag-fallback" {
		t.Fatalf("flag fallback = %q", got)
	}
	flags.fallbackModel = ""
	if got := resolveFallbackModel(appConfig, flags); got != "env-fallback" {
		t.Fatalf("environment fallback = %q", got)
	}
	t.Setenv("PROV_FALLBACK_MODEL", "")
	if got := resolveFallbackModel(appConfig, flags); got != "config-fallback" {
		t.Fatalf("config fallback = %q", got)
	}
}
