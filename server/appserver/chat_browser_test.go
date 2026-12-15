package appserver

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
)

func TestChatBrowserLaunchUsesFixedHostDrivers(t *testing.T) {
	dir := t.TempDir()
	host := DesktopBrowserLaunch{Node: filepath.Join(dir, "node"), Npx: filepath.Join(dir, "npx-cli.js"), Preview: filepath.Join(dir, "cli.cjs"), TextEdit: filepath.Join(dir, "textedit"), NativeDriver: filepath.Join(dir, "yhc"), ChromePreview: filepath.Join(dir, "chrome-preview.cjs")}
	cfg, err := host.config(chatBrowserRequest{Kind: "preview", Port: 4173}, dir)
	if runtime.GOOS == "windows" {
		if err == nil {
			t.Fatal("Windows requires a different local control transport")
		}
	} else if err != nil || cfg.Command != host.NativeDriver || cfg.CWD != dir || !slices.Equal(cfg.Args, []string{"serve", "browser-preview", "--node", host.Node, "--driver", host.Preview, "--origin", "http://127.0.0.1:4173", "--control-dir", dir, "--open-home"}) {
		t.Fatalf("bad preview config: %+v, %v", cfg, err)
	}
	if runtime.GOOS != "windows" && (cfg.Env["TMPDIR"] != dir || cfg.Env["XDG_RUNTIME_DIR"] != dir) {
		t.Fatal("preview sockets escaped private runtime directory")
	}
	if slices.Contains(cfg.Args, "--floating-preview") {
		t.Fatal("legacy host received a windowless browser without a viewer")
	}
	host.FloatingPreview = true
	if runtime.GOOS != "windows" {
		cfg, err = host.config(chatBrowserRequest{Kind: "preview", Port: 4173}, dir)
		if err != nil || slices.Contains(cfg.Args, "--floating-preview") != (runtime.GOOS == "darwin") {
			t.Fatalf("unexpected viewer capability: %v, %v", cfg.Args, err)
		}
	}
	document := filepath.Join(dir, "approved.txt")
	nativeHost := host
	nativeHost.Node = ""
	cfg, err = nativeHost.config(chatBrowserRequest{Kind: "textedit", Document: document}, dir)
	if runtime.GOOS == "darwin" {
		expected := []string{"serve", "native-use", "--helper", host.TextEdit, "--document", document, "--control-dir", dir}
		if err != nil || cfg.Command != host.NativeDriver || !slices.Equal(cfg.Args, expected) || !host.floating("textedit") {
			t.Fatalf("bad TextEdit config: %+v, %v", cfg, err)
		}
	} else if err == nil {
		t.Fatal("TextEdit requires macOS")
	}
	profile := filepath.Join(dir, "Chrome Data", "Profile 2")
	host.FloatingPreview = false
	cfg, err = host.config(chatBrowserRequest{Kind: "chrome", Profile: profile}, dir)
	if err != nil || len(cfg.Args) < 5 || cfg.Args[0] != host.Npx || cfg.Args[3] != "--extension" || cfg.Args[4] != "--background" || cfg.Env["PLAYWRIGHT_MCP_EXTENSION_TOKEN"] != "" || cfg.Env["PLAYWRIGHT_MCP_INIT_PAGE"] != "" || cfg.Env["PLAYWRIGHT_MCP_INIT_SCRIPT"] != "" || cfg.Env["YHC_CHROME_PREVIEW_DIR"] != "" {
		t.Fatalf("bad Chrome config: %+v, %v", cfg, err)
	}
	host.FloatingPreview = true
	cfg, err = host.config(chatBrowserRequest{Kind: "chrome", Profile: profile}, dir)
	if runtime.GOOS == "darwin" {
		expected := []string{host.Npx, "--yes", "@playwright/mcp@0.0.86", "--extension", "--background", "--browser", "chrome", "--user-data-dir", filepath.Dir(profile), "--profile-dir-name", filepath.Base(profile), "--session-name", "YHC", "--init-page", host.ChromePreview}
		if err != nil || !slices.Equal(cfg.Args, expected) || cfg.Env["YHC_CHROME_PREVIEW_DIR"] != dir || !host.floating("chrome") {
			t.Fatalf("bad Chrome preview config: %+v, %v", cfg, err)
		}
	} else if err != nil || slices.Contains(cfg.Args, "--init-page") || cfg.Env["YHC_CHROME_PREVIEW_DIR"] != "" || host.floating("chrome") {
		t.Fatalf("unexpected Chrome preview config: %+v, %v", cfg, err)
	}
	host.ChromePreview = "relative-preview.cjs"
	cfg, err = host.config(chatBrowserRequest{Kind: "chrome", Profile: profile}, dir)
	if err != nil || slices.Contains(cfg.Args, "--init-page") || cfg.Env["YHC_CHROME_PREVIEW_DIR"] != "" || host.floating("chrome") {
		t.Fatalf("relative Chrome preview must not be enabled: %+v, %v", cfg, err)
	}
	for _, request := range []chatBrowserRequest{{Kind: "preview", Port: 65536}, {Kind: "preview", Port: 80}, {Kind: "preview", Port: 42, Profile: profile}, {Kind: "preview", Port: 42, Document: document}, {Kind: "chrome", Profile: "-flag"}, {Kind: "chrome", Profile: profile, Port: 123}, {Kind: "chrome", Profile: profile, Document: document}, {Kind: "textedit", Document: filepath.Join(dir, "not-text.md")}, {Kind: "textedit", Document: "relative.txt"}, {Kind: "textedit", Document: document, Port: 42}, {Kind: "other"}} {
		if _, err := host.config(request, dir); err == nil {
			t.Fatalf("accepted %+v", request)
		}
	}
}

type browserTestEngine struct {
	*fakeSessionEngine
	manager *tools.MCPToolManager
}

func (e *browserTestEngine) GetMCPManager() *tools.MCPToolManager { return e.manager }

func TestChatBrowserConnectAndRevokeInOwningSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("preview requires a Unix control socket")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the synthetic stdio peer")
	}
	project := t.TempDir()
	registry := tools.NewRegistry()
	manager, err := tools.InitMCPManager(t.Context(), project, registry)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.DisconnectAll() })
	peer := filepath.Join(project, "test-peer.cjs")
	const fixture = `
const readline = require('node:readline').createInterface({input:process.stdin});
readline.on('line', line => {
  const q = JSON.parse(line);
  if (q.id === undefined) return;
  let result = {};
  if (q.method === 'initialize') result = {protocolVersion:q.params.protocolVersion, capabilities:{tools:{}}, serverInfo:{name:'fixture',version:'1'}};
  if (q.method === 'tools/list') result = {tools:[{name:'watch',inputSchema:{type:'object'}}]};
  process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:q.id,result})+'\n');
});
`
	if err := os.WriteFile(peer, []byte("#!"+node+"\n"+fixture), 0o700); err != nil {
		t.Fatal(err)
	}
	e := &browserTestEngine{fakeSessionEngine: newFakeSessionEngine(EngineOptions{}, false), manager: manager}
	server, httpServer := newTaskExplorerServer(t, e)
	s := server.sessions["owned-session"]
	s.rootCtx = t.Context()
	server.desktopBrowser = DesktopBrowserLaunch{Node: node, Preview: peer, NativeDriver: peer}
	endpoint := httpServer.URL + "/v1/sessions/owned-session/chat-browser"
	call := func(method string, body any, expected int) chatBrowserBinding {
		t.Helper()
		resp := doJSON(t, endpoint, "task-explorer-token", method, body)
		if resp.StatusCode != expected {
			t.Fatalf("%s: got %d: %s", method, resp.StatusCode, readBody(t, resp))
		}
		var result chatBrowserBinding
		decodeResponse(t, resp, &result)
		return result
	}
	start := call("POST", chatBrowserRequest{Kind: "preview", Port: 4173}, 202)
	if start.State != "connecting" || start.ID == "" {
		t.Fatal("missing pending binding")
	}
	call("POST", chatBrowserRequest{Kind: "preview", Port: 4173}, 409)
	call("DELETE", chatBrowserRequest{ID: "stale"}, 409)
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := call("GET", nil, 200)
		if status.State == "active" {
			break
		}
		if status.State != "connecting" || time.Now().After(deadline) {
			t.Fatalf("unexpected state: %s", status.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(manager.ServerTools(chatBrowserServer)) != 1 {
		t.Fatal("browser tool missing")
	}
	call("DELETE", chatBrowserRequest{ID: start.ID}, 200)
	if _, err := os.Stat(start.Directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("private directory retained")
	}
	if call("GET", nil, 200).State != "none" || len(manager.ServerTools(chatBrowserServer)) != 0 {
		t.Fatal("disconnected tools remained visible")
	}
	// A pending helper must also be cancellable without waiting for its handshake.
	if err := os.WriteFile(peer, []byte("process.stdin.resume();"), 0o600); err != nil {
		t.Fatal(err)
	}
	start = call("POST", chatBrowserRequest{Kind: "preview", Port: 4173}, 202)
	call("DELETE", chatBrowserRequest{ID: start.ID}, 200)
	// browser_tabs is part of the Chrome handshake. Keep it pending until the
	// request cancellation below proves that the exact private directory is
	// reclaimed without waiting for a peer response.
	tabsPeer := filepath.Join(project, "tabs-peer.cjs")
	marker := filepath.Join(project, "browser-tabs-started")
	t.Setenv("YHC_BROWSER_TABS_MARKER", marker)
	const tabsFixture = `
const fs = require('node:fs');
const readline = require('node:readline').createInterface({input:process.stdin});
readline.on('line', line => {
  const q = JSON.parse(line); if (q.id === undefined) return;
  fs.appendFileSync(process.env.YHC_BROWSER_TABS_MARKER, q.method+'\n');
  if (q.method === 'tools/call' && q.params.name === 'browser_tabs') { fs.writeFileSync(process.env.YHC_BROWSER_TABS_MARKER, 'started'); return; }
  let result = {};
  if (q.method === 'initialize') result = {protocolVersion:q.params.protocolVersion, capabilities:{tools:{}}, serverInfo:{name:'fixture',version:'1'}};
  if (q.method === 'tools/list') result = {tools:[{name:'browser_tabs',inputSchema:{type:'object'}}]};
  process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:q.id,result})+'\n');
});
`
	if err := os.WriteFile(tabsPeer, []byte(tabsFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(project, "Chrome", "Default")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	server.desktopBrowser.Npx = tabsPeer
	start = call("POST", chatBrowserRequest{Kind: "chrome", Profile: profile}, 202)
	deadline = time.Now().Add(10 * time.Second)
	for {
		if data, err := os.ReadFile(marker); err == nil && strings.Contains(string(data), "started") {
			break
		}
		if time.Now().After(deadline) {
			data, _ := os.ReadFile(marker)
			t.Fatalf("browser_tabs handshake never reached the peer: %q", data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	call("DELETE", chatBrowserRequest{ID: start.ID}, 200)
	if _, err := os.Stat(start.Directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled handshake retained private directory")
	}
}

func TestChatBrowserPeerExitReleasesPrivateDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("preview requires a Unix control socket")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the synthetic stdio peer")
	}
	project := t.TempDir()
	manager, err := tools.InitMCPManager(t.Context(), project, tools.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.DisconnectAll() })
	peer := filepath.Join(project, "exit-peer.cjs")
	const fixture = `
const readline = require('node:readline').createInterface({input:process.stdin});
readline.on('line', line => {
  const q = JSON.parse(line); if (q.id === undefined) return;
  let result = {};
  if (q.method === 'initialize') result = {protocolVersion:q.params.protocolVersion, capabilities:{tools:{}}, serverInfo:{name:'fixture',version:'1'}};
  if (q.method === 'tools/list') { result = {tools:[{name:'watch',inputSchema:{type:'object'}}]}; setTimeout(() => process.exit(0), 300); }
  process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:q.id,result})+'\n');
});
`
	if err := os.WriteFile(peer, []byte("#!"+node+"\n"+fixture), 0o700); err != nil {
		t.Fatal(err)
	}
	e := &browserTestEngine{fakeSessionEngine: newFakeSessionEngine(EngineOptions{}, false), manager: manager}
	server, httpServer := newTaskExplorerServer(t, e)
	server.sessions["owned-session"].rootCtx = t.Context()
	server.desktopBrowser = DesktopBrowserLaunch{Node: node, Preview: peer, NativeDriver: peer}
	endpoint := httpServer.URL + "/v1/sessions/owned-session/chat-browser"
	resp := doJSON(t, endpoint, "task-explorer-token", http.MethodPost, chatBrowserRequest{Kind: "preview", Port: 4173})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("start: %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var binding chatBrowserBinding
	decodeResponse(t, resp, &binding)
	if binding.Directory == "" {
		t.Fatal("missing private directory")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp = doJSON(t, endpoint, "task-explorer-token", http.MethodGet, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status: %d: %s", resp.StatusCode, readBody(t, resp))
		}
		var status chatBrowserBinding
		decodeResponse(t, resp, &status)
		if status.State == "active" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer never reached active state: %q", status.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(binding.Directory); err != nil {
		t.Fatalf("connected peer lost private directory: %v", err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for {
		resp = doJSON(t, endpoint, "task-explorer-token", http.MethodGet, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status: %d: %s", resp.StatusCode, readBody(t, resp))
		}
		var status chatBrowserBinding
		decodeResponse(t, resp, &status)
		if status.State == "unavailable" {
			if status.ID != binding.ID {
				t.Fatal("peer exit replaced the browser binding")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer exit left binding in state %q", status.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(binding.Directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("peer exit retained private directory: %v", err)
	}
}

func TestChatBrowserStartFailureReleasesPrivateDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("preview requires a Unix control socket")
	}
	project := t.TempDir()
	manager, err := tools.InitMCPManager(t.Context(), project, tools.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.DisconnectAll() })
	e := &browserTestEngine{fakeSessionEngine: newFakeSessionEngine(EngineOptions{}, false), manager: manager}
	server, httpServer := newTaskExplorerServer(t, e)
	server.sessions["owned-session"].rootCtx = t.Context()
	server.desktopBrowser = DesktopBrowserLaunch{Node: filepath.Join(project, "missing-node"), NativeDriver: filepath.Join(project, "missing-yhc"), Preview: filepath.Join(project, "peer.cjs")}
	endpoint := httpServer.URL + "/v1/sessions/owned-session/chat-browser"
	resp := doJSON(t, endpoint, "task-explorer-token", http.MethodPost, chatBrowserRequest{Kind: "preview", Port: 4173})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("start: %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var binding chatBrowserBinding
	decodeResponse(t, resp, &binding)
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp = doJSON(t, endpoint, "task-explorer-token", http.MethodGet, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status: %d: %s", resp.StatusCode, readBody(t, resp))
		}
		var status chatBrowserBinding
		decodeResponse(t, resp, &status)
		if status.State == "unavailable" {
			if status.ID != binding.ID {
				t.Fatal("start failure replaced the browser binding")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("start failure left binding in state %q", status.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(binding.Directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("start failure retained private directory: %v", err)
	}
}

func TestInitialChromePageProjectsOnlyTheSelectedLocation(t *testing.T) {
	origin, page := initialChromePage("### Open tabs\n- 0: [other](https://example.org/other)\n- 1: (current) [private title](https://example.com/a?secret=1#fragment)")
	if origin != "https://example.com" || page != "/a" {
		t.Fatalf("unexpected page: %q %q", origin, page)
	}
	for _, value := range []string{"- 0: (current) [site](https://me@example.com/private)", "- 0: (current) [local](file:///secret)", "- 0: (current) [a](https://a.test/)\n- 1: (current) [b](https://b.test/)"} {
		if o, p := initialChromePage(value); o != "" || p != "" {
			t.Fatal("ambiguous or private URL retained")
		}
	}
}
