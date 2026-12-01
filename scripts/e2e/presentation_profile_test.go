package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstalledPresentationAcrossInteractiveCLIAndDesktopBootstrap(t *testing.T) {
	s, _, files := loadFixture(t, "permission-rejection")
	root, repo := scenarioRepo(t, files)
	binary := e2eBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
	defer cancel()
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Dir = repo
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(root, "home"),
			"XDG_CONFIG_HOME=" + filepath.Join(root, "cfg"), "XDG_CACHE_HOME=" + filepath.Join(root, "cache"),
			"TMPDIR=" + filepath.Join(root, "tmp"), "CLAUDE_TRANSCRIPT_DIR=" + filepath.Join(root, "transcripts"),
			"NO_PROXY=127.0.0.1,localhost",
		}
		return cmd
	}
	renderer := func() string {
		t.Helper()
		serverCtx, stop := context.WithCancel(ctx)
		defer stop()
		cmd := command(serverCtx, "serve", "app", "--web")
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { stop(); _ = cmd.Wait() }()
		line, err := bufio.NewReader(stdout).ReadBytes('\n')
		if err != nil {
			t.Fatalf("read Desktop bootstrap: %v", err)
		}
		var reply struct {
			Renderer string `json:"desktop_renderer"`
			Protocol int    `json:"protocol_version"`
		}
		if err := json.Unmarshal(line, &reply); err != nil || reply.Protocol != 2 {
			t.Fatalf("invalid Desktop bootstrap: %v", err)
		}
		return reply.Renderer
	}
	pkg, err := filepath.Abs(filepath.Join("..", "..", "examples", "plugins", "session-browser"))
	if err != nil {
		t.Fatal(err)
	}
	runPluginCommand(t, root, repo, binary, "install", pkg)
	runPluginCommand(t, root, repo, binary, "select", "tui", "package.session-browser.tui")
	if got := renderer(); got != "" {
		t.Fatalf("terminal selection changed default Desktop bootstrap: %q", got)
	}
	runPluginCommand(t, root, repo, binary, "select", "desktopRenderer", "package.session-browser.desktopRenderer")
	if got := renderer(); got != "sessions" {
		t.Fatalf("selected Desktop renderer = %q", got)
	}
	upstream := newProvider(t, providerScript{SchemaVersion: 1, Steps: []providerStep{{Kind: "final", Text: "saved"}}}, s.Tools)
	defer upstream.server.Close()
	saved, err := runInvocation(ctx, t, binary, root, repo, s, upstream.server.URL)
	if err != nil || saved.SessionID == "" {
		t.Fatalf("create headless fixture session: %v", err)
	}
	for _, args := range [][]string{nil, {"resume", saved.SessionID}} {
		cmd := command(ctx, append(args, "--provider", "openai", "--model", "gpt-4o", "--api-key", "fixture", "--base-url", upstream.server.URL)...)
		cmd.Stdin = strings.NewReader("/exit\n")
		out, err := cmd.Output()
		if err != nil || !strings.Contains(string(out), "Type a prompt or /exit") {
			t.Fatalf("selected terminal did not complete the plain workflow: %v", err)
		}
	}
	if calls := upstream.requestCount(); calls != 1 {
		t.Fatalf("opening or resuming the terminal dispatched extra model requests: %d", calls)
	}
	runPluginCommand(t, root, repo, binary, "select", "desktopRenderer", "yhc.workbench")
	if got := renderer(); got != "" {
		t.Fatalf("restored Desktop bootstrap contains an override: %q", got)
	}
}
