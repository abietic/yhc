package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInstalledCatalogPluginMCPToolIsPublishedAndRemovedForNewSessions(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("catalog example requires node")
	}

	s, _, files := loadFixture(t, "permission-rejection")
	s.PermissionMode = "bypass"
	// Selecting the qualified MCP name keeps the provider contract focused on
	// the plugin surface rather than the host's default built-in tools.
	s.Tools = []string{"mcp__catalog-ref__lookup"}
	root, repo := scenarioRepo(t, files)
	binary := e2eBinary(t)
	example := filepath.Join(root, "catalog")
	prepare := filepath.Join("..", "..", "examples", "plugins", "catalog", "prepare.mjs")
	if err := exec.CommandContext(t.Context(), "node", prepare, example).Run(); err != nil {
		t.Fatalf("prepare catalog package: %v", err)
	}

	runCatalogPluginCommand(t, root, repo, binary, "install", example)
	published := newProvider(t, providerScript{SchemaVersion: 1, Steps: []providerStep{
		{Kind: "tool_call", CallID: "lookup", Tool: "mcp__catalog-ref__lookup", Arguments: []byte(`{"key":"Cordis"}`)},
		{Kind: "final", Text: "cataloged", ExpectPrior: []priorToolResult{{CallID: "lookup", Contains: "catalog:Cordis"}}},
	}}, s.Tools)
	defer published.server.Close()
	first, err := runInvocation(t.Context(), t, binary, root, repo, s, published.server.URL)
	if err != nil || first.Status != "completed" || first.Output != "cataloged" {
		t.Fatalf("catalog plugin invocation: %+v, %v", first, err)
	}

	runCatalogPluginCommand(t, root, repo, binary, "uninstall", "catalog")
	removed := newProvider(t, providerScript{SchemaVersion: 1, Steps: []providerStep{{Kind: "final", Text: "removed"}}}, nil)
	defer removed.server.Close()
	s.Prompt = "after uninstall"
	second, err := runInvocation(t.Context(), t, binary, root, repo, s, removed.server.URL)
	if err != nil || second.Status != "completed" || second.Output != "removed" {
		t.Fatalf("catalog plugin after uninstall: %+v, %v", second, err)
	}
}

func runCatalogPluginCommand(t *testing.T, root, repo, binary string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary, append([]string{"plugins"}, args...)...)
	cmd.Dir = repo
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + filepath.Join(root, "home"),
		"XDG_CONFIG_HOME=" + filepath.Join(root, "cfg"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"),
		"TMPDIR=" + filepath.Join(root, "tmp"),
		"CLAUDE_TRANSCRIPT_DIR=" + filepath.Join(root, "transcripts"),
		"NO_PROXY=127.0.0.1,localhost",
		"GOTOOLCHAIN=local",
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plugins %v: %v, output bytes=%d", args, err, len(output))
	}
}
