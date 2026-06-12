package commands

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// Version can be set at build time via -ldflags.
var Version = "0.1.0"

// executeVersion shows detailed version information including build metadata.
// Mirrors reference commands/version/index.ts.
func executeVersion(ctx *CommandContext, args string) (*CommandResult, error) {
	var sb strings.Builder

	sb.WriteString("eino-agent version information\n")
	sb.WriteString("==============================\n\n")

	// Core version
	sb.WriteString(fmt.Sprintf("  Version:    v%s\n", Version))

	// Build info from debug.ReadBuildInfo
	commit := "unknown"
	commitTime := "unknown"
	dirty := false
	goVersion := runtime.Version()

	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				commit = s.Value
				if len(commit) > 12 {
					commit = commit[:12]
				}
			case "vcs.time":
				commitTime = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
	}

	sb.WriteString(fmt.Sprintf("  Commit:     %s", commit))
	if dirty {
		sb.WriteString(" (dirty)")
	}
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf("  Built:      %s\n", commitTime))
	sb.WriteString(fmt.Sprintf("  Go:         %s\n", goVersion))
	sb.WriteString(fmt.Sprintf("  Platform:   %s/%s\n", runtime.GOOS, runtime.GOARCH))

	// Key dependencies
	if bi, ok := debug.ReadBuildInfo(); ok {
		sb.WriteString("\n  Key dependencies:\n")
		deps := []string{
			"github.com/cloudwego/eino",
			"github.com/charmbracelet/bubbletea",
			"github.com/spf13/cobra",
		}
		for _, dep := range deps {
			for _, mod := range bi.Deps {
				if mod.Path == dep {
					sb.WriteString(fmt.Sprintf("    %-40s %s\n", mod.Path, mod.Version))
					break
				}
			}
		}
	}

	return &CommandResult{Output: sb.String()}, nil
}
