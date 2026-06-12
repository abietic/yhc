package commands

import (
	"fmt"
	"os/exec"
	"strings"
)

const maxDiffLines = 200

func executeDiff(ctx *CommandContext, args string) (*CommandResult, error) {
	// Check if we're in a git repository
	if err := runGitCheck(ctx.CWD); err != nil {
		return &CommandResult{Output: "Not a git repository."}, nil
	}

	mode := strings.TrimSpace(strings.ToLower(args))

	switch mode {
	case "staged", "cached":
		return diffStaged(ctx.CWD)
	case "full":
		return diffFull(ctx.CWD)
	default:
		return diffSummary(ctx.CWD)
	}
}

// diffSummary shows the numstat summary of uncommitted changes.
func diffSummary(cwd string) (*CommandResult, error) {
	// Get numstat summary (always)
	numstat := runGit(cwd, "diff", "HEAD", "--numstat")
	if strings.TrimSpace(numstat) == "" {
		// Also check for untracked files
		untracked := runGit(cwd, "ls-files", "--others", "--exclude-standard")
		if strings.TrimSpace(untracked) == "" {
			return &CommandResult{Output: "No uncommitted changes."}, nil
		}
		// Show untracked files
		var sb strings.Builder
		sb.WriteString("Untracked files:\n")
		for _, f := range strings.Split(strings.TrimSpace(untracked), "\n") {
			if f != "" {
				sb.WriteString(fmt.Sprintf("  %s\n", f))
			}
		}
		return &CommandResult{Output: sb.String()}, nil
	}

	var sb strings.Builder

	// Parse and display numstat
	lines := strings.Split(strings.TrimSpace(numstat), "\n")
	totalAdd, totalDel := 0, 0
	sb.WriteString("Uncommitted changes (git diff HEAD):\n\n")
	for _, line := range lines {
		parts := strings.Fields(line)
		if len(parts) < 3 {
			continue
		}
		added, deleted, file := parts[0], parts[1], parts[2]
		if added == "-" {
			added = "bin"
		}
		if deleted == "-" {
			deleted = "bin"
		}
		sb.WriteString(fmt.Sprintf("  %-50s +%-6s -%s\n", file, added, deleted))
		if a := parseInt(added); a >= 0 {
			totalAdd += a
		}
		if d := parseInt(deleted); d >= 0 {
			totalDel += d
		}
	}
	sb.WriteString(fmt.Sprintf("\n%d file(s) changed, +%d -%d\n", len(lines), totalAdd, totalDel))
	sb.WriteString("\nUse /diff full to see the complete diff.")
	sb.WriteString("\nUse /diff staged to see only staged changes.")

	return &CommandResult{Output: sb.String()}, nil
}

// diffFull shows the full patch diff (truncated).
func diffFull(cwd string) (*CommandResult, error) {
	patch := runGit(cwd, "diff", "HEAD")
	if strings.TrimSpace(patch) == "" {
		return &CommandResult{Output: "No uncommitted changes."}, nil
	}

	var sb strings.Builder
	sb.WriteString("Full diff (git diff HEAD):\n\n")

	patchLines := strings.Split(patch, "\n")
	if len(patchLines) > maxDiffLines {
		sb.WriteString(strings.Join(patchLines[:maxDiffLines], "\n"))
		sb.WriteString(fmt.Sprintf("\n\n... truncated (%d more lines)", len(patchLines)-maxDiffLines))
	} else {
		sb.WriteString(patch)
	}

	return &CommandResult{Output: sb.String()}, nil
}

// diffStaged shows only the staged changes.
func diffStaged(cwd string) (*CommandResult, error) {
	numstat := runGit(cwd, "diff", "--cached", "--numstat")
	if strings.TrimSpace(numstat) == "" {
		return &CommandResult{Output: "No staged changes."}, nil
	}

	var sb strings.Builder
	lines := strings.Split(strings.TrimSpace(numstat), "\n")
	totalAdd, totalDel := 0, 0
	sb.WriteString("Staged changes (git diff --cached):\n\n")
	for _, line := range lines {
		parts := strings.Fields(line)
		if len(parts) < 3 {
			continue
		}
		added, deleted, file := parts[0], parts[1], parts[2]
		if added == "-" {
			added = "bin"
		}
		if deleted == "-" {
			deleted = "bin"
		}
		sb.WriteString(fmt.Sprintf("  %-50s +%-6s -%s\n", file, added, deleted))
		if a := parseInt(added); a >= 0 {
			totalAdd += a
		}
		if d := parseInt(deleted); d >= 0 {
			totalDel += d
		}
	}
	sb.WriteString(fmt.Sprintf("\n%d file(s) staged, +%d -%d\n", len(lines), totalAdd, totalDel))

	return &CommandResult{Output: sb.String()}, nil
}

func runGitCheck(cwd string) error {
	cmd := exec.Command("git", "rev-parse", "--git-dir")
	cmd.Dir = cwd
	return cmd.Run()
}

func runGit(cwd string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	out, _ := cmd.Output()
	return string(out)
}

func parseInt(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}
