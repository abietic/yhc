package appserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
)

type capabilityHost struct {
	t       *testing.T
	base    string
	server  *Server
	manager *tools.MCPToolManager
}

func newCapabilityHost(t *testing.T) *capabilityHost {
	t.Helper()
	newEngine := func() *browserTestEngine {
		manager, err := tools.InitMCPManager(t.Context(), t.TempDir(), tools.NewRegistry())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = manager.DisconnectAll() })
		return &browserTestEngine{newFakeSessionEngine(EngineOptions{}, false), manager}
	}
	e := newEngine()
	s, host := newTaskExplorerServer(t, e)
	s.sessions["owned-session"].rootCtx = t.Context()
	s.sessions["other"] = &session{id: "other", engine: newEngine(), rootCtx: t.Context()}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires Node for stdio MCP")
	}
	s.desktopBrowser.Node = node
	return &capabilityHost{t, host.URL + "/v1/sessions/", s, e.manager}
}

func (h *capabilityHost) call(session, capability, method string, body any, expected int) chatBrowserBinding {
	h.t.Helper()
	res := doJSON(h.t, h.base+session+"/capabilities/"+capability, "task-explorer-token", method, body)
	if res.StatusCode != expected {
		h.t.Fatalf("%s %s: %d %s", method, capability, res.StatusCode, readBody(h.t, res))
	}
	var reply chatBrowserBinding
	decodeResponse(h.t, res, &reply)
	return reply
}

func (h *capabilityHost) wait(capability, state string) {
	h.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		binding := h.call("owned-session", capability, "GET", nil, 200)
		if binding.State == state {
			return
		}
		if binding.State != "connecting" || time.Now().After(deadline) {
			h.t.Fatalf("want %s, got %s", state, binding.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPendingCapabilityBlocksTurnToolSnapshot(t *testing.T) {
	for _, cap := range []string{"browser", "computer"} {
		s := &session{}
		pending := &capabilityMount{done: make(chan struct{})}
		if cap == "browser" {
			s.browserUse = pending
		} else {
			s.computerUse = pending
		}
		if _, err := s.startTurn(StartTurnRequest{Prompt: "read the target"}); !errors.Is(err, errSessionBusy) {
			t.Fatalf("%s: %v", cap, err)
		}
	}
}

func TestSessionCapabilityAuthorization(t *testing.T) {
	h := newCapabilityHost(t)
	h.call("owned-session", "unknown", "GET", nil, 404)
	h.call("owned-session", "computer-use", "POST", chatBrowserRequest{Kind: "preview", Port: 4173}, 400)
	h.call("owned-session", "browser-use", "POST", chatBrowserRequest{Kind: "computer", Window: "10:20:30"}, 400)
	h.call("owned-session", "browser-use", "POST", chatBrowserRequest{Kind: "preview", Port: 4173, Window: "10:20:30"}, 400)
	pair, _, err := h.server.browserAuth.newPairing()
	if err != nil {
		t.Fatal(err)
	}
	token, browser, err := h.server.browserAuth.exchange(pair)
	if err != nil {
		t.Fatal(err)
	}
	for _, cap := range []string{"browser-use", "computer-use"} {
		r := httptest.NewRequest(http.MethodPost, "/v1/sessions/owned-session/capabilities/"+cap, strings.NewReader("{}"))
		r.Host = h.server.authority
		r.AddCookie(&http.Cookie{Name: browserSessionCookieName, Value: token})
		r.Header.Set("Origin", requestOrigin(r))
		r.Header.Set("X-YHC-CSRF", browser.csrfToken)
		w := httptest.NewRecorder()
		h.server.routes().ServeHTTP(w, r)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "bearer_required") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestSessionCapabilitiesMountIndependently(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native mount requires Darwin")
	}
	h := newCapabilityHost(t)
	peer := filepath.Join(t.TempDir(), "peer.cjs")
	const js = `
require('node:readline').createInterface({input:process.stdin}).on('line', line => {
  const q = JSON.parse(line);
  if (q.id === undefined) return;
  let result = {};
  if (q.method === 'initialize') result = {protocolVersion:q.params.protocolVersion, capabilities:{tools:{}}, serverInfo:{name:'fixture',version:'1'}};
  if (q.method === 'tools/list') result = {tools:[{name:'observe',inputSchema:{type:'object'}}]};
  if (q.method === 'tools/call') result = {content:[{type:'text',text:'observed'}]};
  process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:q.id,result})+'\n');
});`
	if err := os.WriteFile(peer, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	h.server.desktopBrowser.Preview = peer
	h.server.desktopBrowser.ComputerDriver = peer
	h.server.desktopBrowser.Computer = peer
	b := h.call("owned-session", "browser-use", "POST", chatBrowserRequest{Kind: "preview", Port: 4173}, 202)
	c := h.call("owned-session", "computer-use", "POST", chatBrowserRequest{Kind: "computer", Window: "10:20:30"}, 202)
	h.wait("browser-use", "active")
	h.wait("computer-use", "ready")
	if b.ID == c.ID || b.Directory == c.Directory {
		t.Fatal("capabilities share binding")
	}
	for _, cap := range []string{"browser-use", "computer-use"} {
		if h.call("other", cap, "GET", nil, 200).State != "none" {
			t.Fatal("mount leaked across chats")
		}
		h.call("other", cap, "DELETE", chatBrowserRequest{ID: c.ID}, 409)
	}
	h.call("owned-session", "browser-use", "DELETE", chatBrowserRequest{ID: c.ID}, 409)
	ctx := context.Background()
	call := func(name string) error {
		_, err := h.manager.CallServerTool(ctx, name, "observe", map[string]any{})
		return err
	}
	checkBrowser := func() {
		t.Helper()
		if err := call(chatBrowserServer); err != nil {
			t.Fatal(err)
		}
	}
	if err := call(chatComputerServer); err != nil {
		t.Fatal(err)
	}
	epoch := uint64(0)
	h.call("owned-session", "computer-use", "PATCH", chatBrowserRequest{Action: "pause", ID: c.ID, Epoch: &epoch}, 200)
	if err := call(chatComputerServer); err == nil {
		t.Fatal("paused tool admitted")
	}
	checkBrowser()
	h.call("owned-session", "computer-use", "DELETE", chatBrowserRequest{ID: c.ID}, 200)
	if err := call(chatComputerServer); err == nil {
		t.Fatal("revoked tool callable")
	}
	checkBrowser()
	next := h.call("owned-session", "computer-use", "POST", chatBrowserRequest{Kind: "computer", Window: "10:20:30"}, 202)
	h.call("owned-session", "computer-use", "DELETE", chatBrowserRequest{ID: c.ID}, 409)
	h.call("owned-session", "browser-use", "DELETE", chatBrowserRequest{ID: b.ID}, 200)
	h.wait("computer-use", "ready")
	if err := call(chatComputerServer); err != nil {
		t.Fatal(err)
	}
	h.call("owned-session", "computer-use", "DELETE", chatBrowserRequest{ID: next.ID}, 200)
	for _, dir := range []string{b.Directory, c.Directory, next.Directory} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("private directory remained", err)
		}
	}
}

// Run with the packaged or source cli.cjs and an installed Chromium executable.
func TestLiveSessionBrowserCapability(t *testing.T) {
	driver := os.Getenv("YHC_ACCEPT_BROWSER_DRIVER")
	if driver == "" {
		t.Skip("opt-in browser acceptance")
	}
	h := newCapabilityHost(t)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<button onclick="document.querySelector('output').textContent='received'">Confirm</button><output></output>`)
	}))
	defer page.Close()
	port, err := strconv.Atoi(strings.Split(page.URL, ":")[2])
	if err != nil {
		t.Fatal(err)
	}
	h.server.desktopBrowser.Preview = driver
	h.server.desktopBrowser.Chromium = os.Getenv("YHC_ACCEPT_CHROMIUM")
	h.server.desktopBrowser.FloatingPreview = true
	b := h.call("owned-session", "browser-use", "POST", chatBrowserRequest{Kind: "preview", Port: port}, 202)
	defer func() {
		h.call("owned-session", "browser-use", "DELETE", chatBrowserRequest{ID: b.ID}, 200)
		if _, err := os.Stat(b.Directory); !os.IsNotExist(err) {
			t.Error("directory retained", err)
		}
	}()
	h.wait("browser-use", "active")
	observe := func() string {
		out, err := h.manager.CallServerTool(t.Context(), chatBrowserServer, "observe", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	var snapshot struct {
		Session  string
		Version  int
		Elements []struct{ Ref, Text string }
	}
	if err := json.Unmarshal([]byte(observe()), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Elements) != 1 || snapshot.Elements[0].Text != "Confirm" {
		t.Fatalf("missing fixture button: %+v", snapshot.Elements)
	}
	_, err = h.manager.CallServerTool(t.Context(), chatBrowserServer, "click", map[string]any{"session": snapshot.Session, "version": snapshot.Version, "ref": snapshot.Elements[0].Ref})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(observe(), "received") {
		t.Fatal("button receipt absent")
	}
}
