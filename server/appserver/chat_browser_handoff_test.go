package appserver

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
)

func writeChromeHandoffPeer(t *testing.T, project string) string {
	t.Helper()
	peer := filepath.Join(project, "chrome.cjs")
	const fixture = `
const lines = require('node:readline').createInterface({input:process.stdin});
lines.on('line', line=>{
  const q=JSON.parse(line); if (q.id===undefined) return;
  let result={};
  if (q.method==='initialize') result={protocolVersion:q.params.protocolVersion,capabilities:{tools:{}},serverInfo:{name:'handoff',version:'1'}};
  if (q.method==='tools/list') result={tools:['browser_tabs','browser_snapshot','browser_click'].map(name=>({name,inputSchema:{type:'object'}}))};
  if (q.method==='tools/call') result={content:[{type:'text',text:q.params.name}]};
  process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:q.id,result})+'\n');
});
`
	if err := os.WriteFile(peer, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	return peer
}

func TestChatBrowserChromeHandoff(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires a Node stdio fixture")
	}
	project := t.TempDir()
	manager, err := tools.InitMCPManager(t.Context(), project, tools.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.DisconnectAll() })
	peer := writeChromeHandoffPeer(t, project)
	e := &browserTestEngine{fakeSessionEngine: newFakeSessionEngine(EngineOptions{}, false), manager: manager}
	server, host := newTaskExplorerServer(t, e)
	endpoint := host.URL + "/v1/sessions/owned-session/chat-browser"
	server.desktopBrowser = DesktopBrowserLaunch{Node: node, Npx: peer, FloatingPreview: true, ChromePreview: peer}
	server.sessions["owned-session"].rootCtx = t.Context()
	request := func(method string, body any, code int) chatBrowserBinding {
		t.Helper()
		resp := doJSON(t, endpoint, "task-explorer-token", method, body)
		if resp.StatusCode != code {
			t.Fatalf("%s returned %d: %s", method, resp.StatusCode, readBody(t, resp))
		}
		var v chatBrowserBinding
		decodeResponse(t, resp, &v)
		return v
	}
	start := request("POST", chatBrowserRequest{Kind: "chrome", Profile: filepath.Join(project, "Default")}, 202)
	defer request("DELETE", chatBrowserRequest{ID: start.ID}, 200)
	var selected atomic.Value
	const original = "a2875065-17e6-46b5-b221-5fd86136ba1c"
	selected.Store(original)
	if runtime.GOOS == "darwin" {
		listener, err := net.Listen("unix", filepath.Join(start.Directory, "browser-use.sock"))
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				var req struct {
					Action string `json:"action"`
				}
				if json.NewDecoder(io.LimitReader(conn, 512)).Decode(&req) == nil && req.Action == "current-page" {
					_ = json.NewEncoder(conn).Encode(map[string]any{"page": selected.Load(), "origin": "https://example.test", "path": "/second"})
				}
				_ = conn.Close()
			}
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := request("GET", nil, 200)
		if status.State == "ready" && status.Session == start.ID && status.Epoch != nil && *status.Epoch == 0 {
			break
		}
		if status.State != "connecting" || time.Now().After(deadline) {
			t.Fatalf("unexpected status %s", status.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	zero := uint64(0)
	request("PATCH", chatBrowserRequest{ID: "stale", Action: "pause", Epoch: &zero}, 409)
	request("PATCH", chatBrowserRequest{ID: start.ID, Action: "pause"}, 409)
	paused := request("PATCH", chatBrowserRequest{ID: start.ID, Action: "pause", Epoch: &zero}, 200)
	if paused.State != "paused" || paused.Epoch == nil || *paused.Epoch != 1 {
		t.Fatal("did not give operator control")
	}
	if _, err := manager.CallServerTool(t.Context(), chatBrowserServer, "browser_snapshot", nil); err == nil {
		t.Fatal("agent read the page during manual control")
	}
	request("PATCH", chatBrowserRequest{ID: start.ID, Action: "resume", Epoch: &zero}, 409)
	if runtime.GOOS == "darwin" {
		if paused.ResumeOrigin+paused.ResumePage != "https://example.test/second" {
			t.Fatal("operator needs the location captured when control changed")
		}
		selected.Store("ae175cb4-5bba-4558-85e8-19ee743a787d")
		mismatch := doJSON(t, endpoint, "task-explorer-token", "PATCH", chatBrowserRequest{ID: start.ID, Action: "resume", Epoch: paused.Epoch})
		if mismatch.StatusCode != 409 || !strings.Contains(readBody(t, mismatch), "chrome_target_changed") {
			t.Fatal("a replacement tab with the same location must report the target mismatch")
		}
		selected.Store(original)
	}
	ready := request("PATCH", chatBrowserRequest{ID: start.ID, Action: "resume", Epoch: paused.Epoch}, 200)
	if ready.ResumePage != "" || ready.ResumeOrigin != "" {
		t.Fatal("handback retained a stale recovery hint")
	}
	if ready.State != "ready" || ready.Epoch == nil || *ready.Epoch != 2 {
		t.Fatal("did not return control")
	}
	if _, err := manager.CallServerTool(t.Context(), chatBrowserServer, "browser_click", nil); err == nil {
		t.Fatal("click before observing the handoff was admitted")
	}
	for _, name := range []string{"browser_snapshot", "browser_click"} {
		if _, err := manager.CallServerTool(t.Context(), chatBrowserServer, name, nil); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "darwin" {
		selected.Store("")
		stale := request("PATCH", chatBrowserRequest{ID: start.ID, Action: "pause", Epoch: ready.Epoch}, 200)
		if stale.State != "unavailable" {
			t.Fatalf("unidentified page state = %s", stale.State)
		}
		if _, err := manager.CallServerTool(t.Context(), chatBrowserServer, "browser_snapshot", nil); err == nil {
			t.Fatal("agent ran while the handoff target was unavailable")
		}
	}
}
