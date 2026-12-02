package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	renderer := func() string {
		t.Helper()
		bootstrap, stop := startPresentationServer(ctx, t, binary, root, repo)
		defer stop()
		return bootstrap.Renderer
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
		cmd := presentationCommand(ctx, binary, root, repo, append(args, "--provider", "openai", "--model", "gpt-4o", "--api-key", "fixture", "--base-url", upstream.server.URL)...)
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

func presentationCommand(ctx context.Context, binary, root, repo string, args ...string) *exec.Cmd {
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

type presentationBootstrap struct {
	Protocol int    `json:"protocol_version"`
	Renderer string `json:"desktop_renderer"`
	URL      string `json:"url"`
	Token    string `json:"token"`
	WebURL   string `json:"web_url"`
}

func startPresentationServer(ctx context.Context, t *testing.T, binary, root, repo string, flags ...string) (presentationBootstrap, func()) {
	t.Helper()
	serverCtx, cancel := context.WithCancel(ctx)
	args := append([]string{"serve", "app", "--web", "--exit-on-stdin-close"}, flags...)
	cmd := presentationCommand(serverCtx, binary, root, repo, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		cancel()
		t.Fatal(err)
	}
	stop := func() {
		_ = stdin.Close()
		err := cmd.Wait()
		cancel()
		if err != nil {
			t.Errorf("app-server shutdown: %v", err)
		}
	}
	line, err := bufio.NewReader(stdout).ReadBytes('\n')
	var reply presentationBootstrap
	if err != nil || json.Unmarshal(line, &reply) != nil || reply.Protocol != 2 || reply.Token == "" || reply.URL == "" {
		stop()
		t.Fatal("invalid app-server bootstrap")
	}
	return reply, stop
}

func TestWorkbenchPanelsFollowInstalledPackageLifecycle(t *testing.T) {
	_, _, files := loadFixture(t, "permission-rejection")
	root, repo := scenarioRepo(t, files)
	binary := e2eBinary(t)
	pkg := t.TempDir()
	valid, err := os.ReadFile(filepath.Join("..", "..", "examples", "plugins", "session-facts", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeManifest := func(contents []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(pkg, "plugin.json"), contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(valid)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	host, stop := startPresentationServer(ctx, t, binary, root, repo)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host.URL+"/v1/workbench/panels", nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func() *http.Response {
		t.Helper()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	unauthorized := get()
	_ = unauthorized.Body.Close()
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated catalog status = %d", unauthorized.StatusCode)
	}
	req.Header.Set("Authorization", "Bearer "+host.Token)
	expect := func(title string, stale bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var reply struct {
				LiveUpdates bool `json:"live_updates"`
				Stale       bool
				Panels      []struct {
					Owner, ID, Title string
					Fields           []string
				}
			}
			res := get()
			err := json.NewDecoder(res.Body).Decode(&reply)
			_ = res.Body.Close()
			if err != nil || res.StatusCode != http.StatusOK || !reply.LiveUpdates || reply.Panels == nil {
				t.Fatalf("invalid live catalog response: status=%d live=%v err=%v", res.StatusCode, reply.LiveUpdates, err)
			}
			if reply.Stale == stale {
				if title == "" && len(reply.Panels) == 0 {
					return
				}
				if title != "" && len(reply.Panels) == 1 {
					p := reply.Panels[0]
					if p.Owner == "package.session-facts" && p.ID == "overview" && p.Title == title && slices.Equal(p.Fields, []string{"workspace", "session_id", "status", "model"}) {
						return
					}
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("expected title %q stale=%v, got %+v", title, stale, reply)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	expect("", false)
	runPluginCommand(t, root, repo, binary, "install", pkg)
	expect("Session facts", false)
	writeManifest([]byte("{"))
	expect("Session facts", true)
	writeManifest([]byte(strings.Replace(string(valid), "Session facts", "Updated facts", 1)))
	expect("Updated facts", false)
	runPluginCommand(t, root, repo, binary, "disable", "session-facts")
	expect("", false)
	runPluginCommand(t, root, repo, binary, "enable", "session-facts")
	expect("Updated facts", false)
	runPluginCommand(t, root, repo, binary, "uninstall", "session-facts")
	expect("", false)
}
