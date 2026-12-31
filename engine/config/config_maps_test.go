package config

import "testing"

func TestMergeConfigsPortfolioOwnershipAndMapOverrides(t *testing.T) {
	user := &Config{
		ModelAliases:     map[string]string{"legacy": "keep", "chat": "user"},
		MCPServers:       map[string]MCPServerConfig{"a": {Command: "keep"}, "b": {Command: "user"}},
		ModelRoles:       map[string]string{"main": "user"},
		ProviderAccounts: map[string]ProviderAccountConfig{},
		ModelProfiles:    map[string]ModelProfileConfig{"user": {}},
		FailoverPolicies: map[string]FailoverPolicyConfig{"fallback": {}},
	}
	project := &Config{
		ModelAliases: map[string]string{"chat": "project"},
		MCPServers:   map[string]MCPServerConfig{"b": {Command: "project"}},
		ModelRoles:   map[string]string{"main": "project"},
	}
	got := MergeConfigs(user, project)
	if got.ModelAliases["legacy"] != "keep" || got.ModelAliases["chat"] != "project" ||
		got.MCPServers["a"].Command != "keep" || got.MCPServers["b"].Command != "project" {
		t.Fatal("map overrides must retain unrelated user entries")
	}
	if got.ModelRoles["main"] != "user" || got.ProviderAccounts == nil || len(got.ProviderAccounts) != 0 ||
		len(got.ModelProfiles) != 1 || len(got.FailoverPolicies) != 1 {
		t.Fatal("project changed user-owned portfolio definitions")
	}
	got.ModelRoles["main"] = "changed"
	got.ProviderAccounts["added"] = ProviderAccountConfig{}
	delete(got.ModelProfiles, "user")
	delete(got.FailoverPolicies, "fallback")
	delete(got.ModelAliases, "chat")
	delete(got.MCPServers, "b")
	if user.ModelRoles["main"] != "user" || len(user.ProviderAccounts) != 0 ||
		len(user.ModelProfiles) != 1 || len(user.FailoverPolicies) != 1 ||
		user.ModelAliases["chat"] != "user" || user.MCPServers["b"].Command != "user" ||
		project.ModelAliases["chat"] != "project" || project.MCPServers["b"].Command != "project" {
		t.Fatal("merged maps share entries with their inputs")
	}
}
