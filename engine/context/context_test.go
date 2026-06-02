package promptctx

import (
	"strings"
	"testing"
	"time"
)

func TestComposeSystemPromptIncludesContexts(t *testing.T) {
	user := BuildUserContext("/tmp/project", time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC))
	system := map[string]string{"gitStatus": "clean"}
	prompt := ComposeSystemPrompt("Base prompt.", "Appendix.", user, system)

	for _, want := range []string{"Base prompt.", "User context:", "System context:", "currentDate", "gitStatus", "Appendix."} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected prompt to contain %q, got %q", want, prompt)
		}
	}
}
