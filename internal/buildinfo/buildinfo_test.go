package buildinfo

import (
	"strings"
	"testing"
)

func TestBuildInfoTextProjectionsShareIdentity(t *testing.T) {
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
	for _, value := range []string{"v1.2.3", "0123456789ab+dirty", "darwin/arm64", "go1.25.0"} {
		if !strings.Contains(short, value) {
			t.Fatalf("short build info %q missing %q", short, value)
		}
	}

	detailed := DetailedText(info)
	for _, value := range []string{"Version:    v1.2.3", "Commit:     0123456789ab (dirty)", "Built:      2026-07-22T00:00:00Z", "github.com/cloudwego/eino"} {
		if !strings.Contains(detailed, value) {
			t.Fatalf("detailed build info %q missing %q", detailed, value)
		}
	}
}
