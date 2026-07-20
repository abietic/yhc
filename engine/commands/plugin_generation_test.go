package commands

import (
	"context"
	"strings"
	"testing"
)

func TestReplacePluginGenerationCommitsMetadataWithCommands(t *testing.T) {
	registry := NewRegistry()
	RegisterDefaults(registry)
	candidate := PluginGenerationCandidate{
		Digest: "digest-v1",
		Commands: []*Command{{
			Name:        "plugin:inspect",
			Aliases:     []string{"plugin:i"},
			Description: "Inspect plugin",
			Usage:       "/plugin:inspect",
			legacyExecute: func(
				_ *CommandContext,
				_ string,
			) (*CommandResult, error) {
				return &CommandResult{Output: "generation-v1"}, nil
			},
		}},
		Sources: []PluginSourceSnapshot{{
			Name:      "plugin",
			Version:   "1.0.0",
			Directory: "/plugins/plugin",
			Commands:  1,
			Health:    "healthy",
		}},
	}

	generation, err := registry.ReplacePluginGeneration(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if generation.Revision != 1 ||
		generation.Digest != "digest-v1" ||
		generation.Commands != 1 {
		t.Fatalf("generation = %#v", generation)
	}
	result, err := registry.Dispatch(
		context.Background(),
		EntrypointPlain,
		&CommandContext{},
		"/plugin:i",
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Output != "generation-v1" {
		t.Fatalf("dispatch output = %q", result.Output)
	}

	generation.Sources[0].Name = "mutated"
	again := registry.PluginGeneration()
	if again.Sources[0].Name != "plugin" {
		t.Fatalf("live generation mutated through snapshot: %#v", again)
	}
}

func TestReplacePluginGenerationRejectsCollisionsAndRetainsPriorGeneration(t *testing.T) {
	registry := NewRegistry()
	RegisterDefaults(registry)
	_, err := registry.ReplacePluginGeneration(PluginGenerationCandidate{
		Digest: "stable",
		Commands: []*Command{{
			Name: "plugin:stable",
			legacyExecute: func(
				_ *CommandContext,
				_ string,
			) (*CommandResult, error) {
				return &CommandResult{Output: "stable"}, nil
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = registry.ReplacePluginGeneration(PluginGenerationCandidate{
		Digest: "conflict",
		Commands: []*Command{{
			Name: "help",
			legacyExecute: func(
				_ *CommandContext,
				_ string,
			) (*CommandResult, error) {
				return &CommandResult{}, nil
			},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("built-in collision error = %v", err)
	}
	if generation := registry.PluginGeneration(); generation.Revision != 1 ||
		generation.Digest != "stable" {
		t.Fatalf("failed replacement changed generation: %#v", generation)
	}
	if registry.Get("plugin:stable") == nil {
		t.Fatal("failed replacement removed prior command")
	}

	_, err = registry.ReplacePluginGeneration(PluginGenerationCandidate{
		Commands: []*Command{
			{
				Name:    "plugin:one",
				Aliases: []string{"plugin:shared"},
				legacyExecute: func(
					_ *CommandContext,
					_ string,
				) (*CommandResult, error) {
					return &CommandResult{}, nil
				},
			},
			{
				Name:    "plugin:two",
				Aliases: []string{"plugin:shared"},
				legacyExecute: func(
					_ *CommandContext,
					_ string,
				) (*CommandResult, error) {
					return &CommandResult{}, nil
				},
			},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("alias collision error = %v", err)
	}
	if generation := registry.PluginGeneration(); generation.Revision != 1 {
		t.Fatalf("alias collision changed generation: %#v", generation)
	}
}
