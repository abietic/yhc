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
		bootstrap, stop := startPresentationServer(t, ctx, binary, root, repo)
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
}

func startPresentationServer(t *testing.T, ctx context.Context, binary, root, repo string) (presentationBootstrap, func()) {
	t.Helper()
	serverCtx, cancel := context.WithCancel(ctx)
	cmd := presentationCommand(serverCtx, binary, root, repo, "serve", "app", "--web")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	stop := func() {
		cancel()
		_ = cmd.Wait()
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
	pkg, err := filepath.Abs(filepath.Join("..", "..", "examples", "plugins", "session-facts"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	read := func(host presentationBootstrap, enabled bool) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, host.URL+"/v1/workbench/panels", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+host.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("catalog returned HTTP %d", res.StatusCode)
		}
		var response struct {
			Panels []struct {
				Owner, ID, Title string
				Fields           []string
			}
		}
		if err := json.NewDecoder(res.Body).Decode(&response); err != nil || response.Panels == nil {
			t.Fatalf("invalid panel catalog: %v", err)
		}
		if !enabled {
			if len(response.Panels) != 0 {
				t.Fatal("inactive package contributed a panel")
			}
			return
		}
		if len(response.Panels) != 1 {
			t.Fatalf("panel count = %d", len(response.Panels))
		}
		p := response.Panels[0]
		if p.Owner != "package.session-facts" || p.ID != "overview" || p.Title != "Session facts" || !slices.Equal(p.Fields, []string{"workspace", "session_id", "status", "model"}) {
			t.Fatalf("wrong installed panel: %+v", p)
		}
	}
	checkNew := func(enabled bool) {
		t.Helper()
		host, stop := startPresentationServer(t, ctx, binary, root, repo)
		defer stop()
		read(host, enabled)
	}
	checkNew(false)
	runPluginCommand(t, root, repo, binary, "install", pkg)
	active, stop := startPresentationServer(t, ctx, binary, root, repo)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, active.URL+"/v1/workbench/panels", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated catalog status = %d", res.StatusCode)
	}
	read(active, true)
	runPluginCommand(t, root, repo, binary, "disable", "session-facts")
	checkNew(false)
	read(active, true)
	runPluginCommand(t, root, repo, binary, "enable", "session-facts")
	checkNew(true)
	runPluginCommand(t, root, repo, binary, "uninstall", "session-facts")
	checkNew(false)
}
