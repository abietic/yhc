package buildinfo

import (
	"encoding/json"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/abietic/yhc/internal/identity"
)

func TestCurrentPrefersExplicitReleaseSourceIdentity(t *testing.T) {
	setBuildVariables(t, "v1.2.3", "release-commit", "2026-08-20T00:00:00Z", "false")
	info := current(&debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "runtime-commit"},
		{Key: "vcs.time", Value: "2026-08-19T00:00:00Z"},
		{Key: "vcs.modified", Value: "true"},
	}}, true)

	if info.Version != "1.2.3" || info.Commit != "release-commit" ||
		info.BuildTime != "2026-08-20T00:00:00Z" || info.Modified {
		t.Fatalf("explicit build identity = %#v", info)
	}
}

func TestCurrentFallsBackToRuntimeVCSForDevelopmentBuild(t *testing.T) {
	setBuildVariables(t, "0.1.0", "unknown", "", "")
	info := current(&debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "runtime-commit"},
		{Key: "vcs.time", Value: "2026-08-19T00:00:00Z"},
		{Key: "vcs.modified", Value: "true"},
	}}, true)

	if info.Commit != "runtime-commit" || info.BuildTime != "2026-08-19T00:00:00Z" || !info.Modified {
		t.Fatalf("runtime build identity = %#v", info)
	}
}

func TestCurrentDependencyVersionsRespectReplacements(t *testing.T) {
	info := current(&debug.BuildInfo{Deps: []*debug.Module{
		{
			Path:    "github.com/cloudwego/eino",
			Version: "v0.9.12",
			Replace: &debug.Module{Path: "github.com/cloudwego/eino-fork", Version: "v0.9.13"},
		},
		{
			Path:    "charm.land/bubbletea/v2",
			Version: "v2.0.0",
			Replace: &debug.Module{Path: "/private/local/bubbletea"},
		},
		{
			Path:    "github.com/spf13/cobra",
			Version: "v1.8.1",
		},
	}}, true)

	want := []Dependency{
		{Path: "github.com/cloudwego/eino", Version: "v0.9.13"},
		{Path: "charm.land/bubbletea/v2", Version: "(local replacement)"},
		{Path: "github.com/spf13/cobra", Version: "v1.8.1"},
	}
	if len(info.Dependencies) != len(want) {
		t.Fatalf("dependencies = %#v, want %#v", info.Dependencies, want)
	}
	for index := range want {
		if info.Dependencies[index] != want[index] {
			t.Fatalf("dependency %d = %#v, want %#v", index, info.Dependencies[index], want[index])
		}
	}
}

func TestCurrentCGOEnabledEncodesRuntimeSetting(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantValue bool
		wantJSON  string
	}{
		{name: "exact zero is false", value: "0", wantValue: false, wantJSON: `"cgo_enabled":false`},
		{name: "exact one is true", value: "1", wantValue: true, wantJSON: `"cgo_enabled":true`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := current(&debug.BuildInfo{Settings: []debug.BuildSetting{
				{Key: "CGO_ENABLED", Value: tt.value},
			}}, true)

			if info.CGOEnabled == nil {
				t.Fatalf("CGOEnabled = nil, want %v", tt.wantValue)
			}
			if *info.CGOEnabled != tt.wantValue {
				t.Fatalf("CGOEnabled = %v, want %v", *info.CGOEnabled, tt.wantValue)
			}

			data, err := json.Marshal(info)
			if err != nil {
				t.Fatalf("json.Marshal(%#v) error: %v", info, err)
			}
			if !strings.Contains(string(data), tt.wantJSON) {
				t.Fatalf("json.Marshal(%#v) = %s, want to contain %q", info, data, tt.wantJSON)
			}
		})
	}
}

func TestCurrentCGOEnabledOmittedWhenMissingOrMalformed(t *testing.T) {
	tests := []struct {
		name     string
		settings []debug.BuildSetting
	}{
		{name: "missing setting", settings: nil},
		{name: "empty value", settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: ""}}},
		{name: "boolean value", settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "true"}}},
		{name: "unexpected number", settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "2"}}},
		{name: "padded zero", settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "0 "}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := current(&debug.BuildInfo{Settings: tt.settings}, true)

			if info.CGOEnabled != nil {
				t.Fatalf("CGOEnabled = %#v, want nil", info.CGOEnabled)
			}

			data, err := json.Marshal(info)
			if err != nil {
				t.Fatalf("json.Marshal(%#v) error: %v", info, err)
			}
			if strings.Contains(string(data), "cgo_enabled") {
				t.Fatalf("json.Marshal(%#v) = %s, want cgo_enabled omitted", info, data)
			}
		})
	}
}

func setBuildVariables(t *testing.T, version, commit, buildTime, modified string) {
	t.Helper()
	oldVersion, oldCommit, oldBuildTime, oldModified := Version, Commit, BuildTime, Modified
	Version, Commit, BuildTime, Modified = version, commit, buildTime, modified
	t.Cleanup(func() {
		Version, Commit, BuildTime, Modified = oldVersion, oldCommit, oldBuildTime, oldModified
	})
}

func TestBuildInfoTextProjectionsShareYHCIdentity(t *testing.T) {
	info := Info{
		SchemaVersion: SchemaVersion,
		Version:       "1.2.3",
		Commit:        "0123456789abcdef",
		BuildTime:     "2026-07-22T00:00:00Z",
		Modified:      true,
		GoVersion:     "go1.25.0",
		OS:            "darwin",
		Arch:          "arm64",
		Dependencies: []Dependency{
			{Path: "github.com/cloudwego/eino", Version: "v0.9.12"},
		},
	}

	short := ShortText(info)
	if !strings.HasPrefix(short, identity.CommandName+" v1.2.3") ||
		strings.Contains(strings.ToLower(short), identity.LegacyCommandName) {
		t.Fatalf("short build info projects a noncanonical identity: %q", short)
	}
	for _, value := range []string{"v1.2.3", "0123456789ab+dirty", "darwin/arm64", "go1.25.0"} {
		if !strings.Contains(short, value) {
			t.Fatalf("short build info %q missing %q", short, value)
		}
	}

	detailed := DetailedText(info)
	if !strings.Contains(detailed, identity.ProductName+" version information") ||
		strings.Contains(strings.ToLower(detailed), identity.LegacyCommandName) {
		t.Fatalf("detailed build info projects a noncanonical identity: %q", detailed)
	}
	for _, value := range []string{"Version:    v1.2.3", "Commit:     0123456789ab (dirty)", "Built:      2026-07-22T00:00:00Z", "github.com/cloudwego/eino"} {
		if !strings.Contains(detailed, value) {
			t.Fatalf("detailed build info %q missing %q", detailed, value)
		}
	}
}

func TestDetailedTextCGOEnabledLine(t *testing.T) {
	enabled := true
	disabled := false
	platformLine := "  Platform:   linux/arm64\n"

	tests := []struct {
		name     string
		cgo      *bool
		wantLine string
	}{
		{name: "enabled", cgo: &enabled, wantLine: "  CGO:        enabled\n"},
		{name: "disabled", cgo: &disabled, wantLine: "  CGO:        disabled\n"},
		{name: "unknown", cgo: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := Info{
				SchemaVersion: SchemaVersion,
				Version:       "1.2.3",
				Commit:        "0123456789abcdef",
				BuildTime:     "2026-07-22T00:00:00Z",
				GoVersion:     "go1.25.0",
				OS:            "linux",
				Arch:          "arm64",
				CGOEnabled:    tt.cgo,
			}

			got := DetailedText(info)
			if !strings.Contains(got, platformLine) {
				t.Fatalf("DetailedText(%#v) = %q, want to contain %q", info, got, platformLine)
			}
			if tt.wantLine == "" {
				if strings.Contains(got, "CGO:") {
					t.Fatalf("DetailedText(%#v) = %q, want no CGO line", info, got)
				}
				return
			}
			if !strings.Contains(got, platformLine+tt.wantLine) {
				t.Fatalf("DetailedText(%#v) = %q, want %q immediately after platform line", info, got, tt.wantLine)
			}
		})
	}
}

func TestCGOEnabledDoesNotChangeShortText(t *testing.T) {
	base := Info{
		SchemaVersion: SchemaVersion,
		Version:       "1.2.3",
		Commit:        "0123456789abcdef",
		BuildTime:     "2026-07-22T00:00:00Z",
		GoVersion:     "go1.25.0",
		OS:            "linux",
		Arch:          "arm64",
	}
	want := ShortText(base)

	enabled := true
	disabled := false
	tests := []struct {
		name string
		cgo  *bool
	}{
		{name: "enabled", cgo: &enabled},
		{name: "disabled", cgo: &disabled},
		{name: "unknown", cgo: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := base
			info.CGOEnabled = tt.cgo

			got := ShortText(info)
			if got != want {
				t.Fatalf("ShortText with CGOEnabled=%#v = %q, want unchanged %q", tt.cgo, got, want)
			}
			if strings.Contains(got, "CGO") {
				t.Fatalf("ShortText with CGOEnabled=%#v = %q, want no CGO content", tt.cgo, got)
			}
		})
	}
}
