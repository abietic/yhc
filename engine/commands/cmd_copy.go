package commands

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const maxCopyLookback = 20

func executeCopy(ctx *CommandContext, args string) (*CommandResult, error) {
	// Parse optional index argument (1 = latest, 2 = second latest, etc.)
	idx := 1
	if args != "" {
		n, err := strconv.Atoi(strings.TrimSpace(args))
		if err != nil || n < 1 {
			return &CommandResult{Output: "Usage: /copy [N] — where N is 1 (latest), 2 (second latest), etc."}, nil
		}
		idx = n
	}

	text := nthAssistantText(ctx.Messages, idx)
	if text == "" {
		if idx == 1 {
			return &CommandResult{Output: "No assistant message to copy."}, nil
		}
		return &CommandResult{Output: fmt.Sprintf("Only %d assistant message(s) available.", countAssistantTexts(ctx.Messages))}, nil
	}

	// Try clipboard
	clipErr := setClipboard(text)

	// Always write to temp file as backup
	tmpPath := writeCopyTempFile(text)

	lines := strings.Count(text, "\n") + 1
	chars := len(text)

	var sb strings.Builder
	if clipErr == nil {
		sb.WriteString(fmt.Sprintf("Copied to clipboard (%d chars, %d lines)", chars, lines))
	} else {
		sb.WriteString(fmt.Sprintf("Could not copy to clipboard: %v", clipErr))
	}
	if tmpPath != "" {
		sb.WriteString(fmt.Sprintf("\nWritten to %s", tmpPath))
	}

	return &CommandResult{Output: sb.String()}, nil
}

// nthAssistantText returns the Nth most recent assistant message text (1-indexed).
func nthAssistantText(messages []*schema.Message, n int) string {
	count := 0
	for i := len(messages) - 1; i >= 0 && count < maxCopyLookback; i-- {
		msg := messages[i]
		if msg.Role != schema.Assistant {
			continue
		}
		text := strings.TrimSpace(msg.Content)
		if text == "" {
			continue
		}
		count++
		if count == n {
			return text
		}
	}
	return ""
}

func countAssistantTexts(messages []*schema.Message) int {
	count := 0
	for i := len(messages) - 1; i >= 0 && count < maxCopyLookback; i-- {
		if messages[i].Role == schema.Assistant && strings.TrimSpace(messages[i].Content) != "" {
			count++
		}
	}
	return count
}

// setClipboard attempts to copy text to the system clipboard.
// Tries OSC 52 first (works over SSH/tmux), then platform commands.
func setClipboard(text string) error {
	// Try OSC 52 escape sequence
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	osc := fmt.Sprintf("\x1b]52;c;%s\x07", encoded)
	_, err := os.Stdout.WriteString(osc)
	if err == nil {
		return nil
	}

	// Fallback to platform clipboard commands
	for _, cmdName := range []string{"xclip", "xsel", "pbcopy"} {
		path, lookErr := exec.LookPath(cmdName)
		if lookErr != nil {
			continue
		}
		var cmd *exec.Cmd
		switch cmdName {
		case "xclip":
			cmd = exec.Command(path, "-selection", "clipboard")
		case "xsel":
			cmd = exec.Command(path, "--clipboard", "--input")
		case "pbcopy":
			cmd = exec.Command(path)
		}
		cmd.Stdin = strings.NewReader(text)
		if runErr := cmd.Run(); runErr == nil {
			return nil
		}
	}
	return fmt.Errorf("no clipboard tool available (tried OSC 52, xclip, xsel, pbcopy)")
}

func writeCopyTempFile(text string) string {
	dir := filepath.Join(os.TempDir(), "eino-agent")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	path := filepath.Join(dir, "response.md")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return ""
	}
	return path
}
