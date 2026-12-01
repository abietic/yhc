package e2e

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Exercise configuration binding in a fresh CLI process, then resume its JSONL
// in another process after removing the profile overrides.
func TestInstalledCoreModulesAcrossCLIExecAndResume(t *testing.T) {
	s, script, files := loadFixture(t, "permission-rejection")
	root, repo := scenarioRepo(t, files)
	s.PermissionMode = "bypass"
	s.Tools = []string{"ToolSearch", "Write"}
	denial := []priorToolResult{{CallID: "w", Contains: "package review denied Write"}}
	script.Steps[1].ExpectPrior = denial
	script.Steps[0].ExpectPrior = []priorToolResult{{CallID: "s", Contains: "No tools found"}}
	script.Steps = append([]providerStep{{Kind: "tool_call", CallID: "s", Tool: "ToolSearch", Arguments: []byte(`{"query":"Write"}`)}}, script.Steps...)
	script.Steps = append(script.Steps, providerStep{Kind: "assert_prior_tool_result", Text: "resumed", ExpectPrior: denial})
	provider := newProvider(t, script, []string{"ToolSearch"})
	defer provider.server.Close()

	pkg := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkg, "plugin.json"), []byte(`{"name":"review","coreProviders":{"maxGraphSteps":32,"denyTools":["Write"],"hideTools":["Write"],"transcript":"sync","context":"budget-only","compaction":"partial"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "home", ".claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "plugin-profile.json")
	settings := fmt.Sprintf(`{"plugin_profile":{"version":1,"packages":{"review":{"path":%q,"enabled":true}},"core":{"query":"package.review.query","permission":"package.review.permission","persistence":"package.review.persistence","context":"package.review.context","compaction":"package.review.compaction","toolVisibility":"package.review.toolVisibility"}}}`, pkg)
	if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := e2eBinary(t)
	first, err := runInvocation(t.Context(), t, binary, root, repo, s, provider.server.URL)
	if err != nil || first.Status != "completed" || first.Output != "denied" {
		t.Fatalf("configured exec: %+v, %v", first, err)
	}
	if _, err = os.Stat(filepath.Join(repo, "no.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("denied write left a file: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// The resumed process must advertise the original surface on the wire.
	provider.mu.Lock()
	provider.wantTools = s.Tools
	provider.mu.Unlock()
	s.Prompt = "resume"
	second, err := runInvocation(t.Context(), t, binary, root, repo, s, provider.server.URL, "--resume", first.SessionID)
	if err != nil || second.SessionID != first.SessionID || second.Output != "resumed" {
		t.Fatalf("default profile resume: %+v, %v", second, err)
	}
}
