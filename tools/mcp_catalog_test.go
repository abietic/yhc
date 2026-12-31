package tools

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/abietic/yhc/engine/mcp"
)

// Keep the SDK handshake and list_changed delivery real. Only tools/list is
// scripted, so a broken server can return cyclic cursors or stall mid-list.
func serveToolCatalog(t *testing.T, name string, list func(context.Context, string) *sdkmcp.ListToolsResult) (*mcp.ServerConfig, func()) {
	t.Helper()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: name, Version: "1"}, &sdkmcp.ServerOptions{
		Capabilities: &sdkmcp.ServerCapabilities{Tools: &sdkmcp.ToolCapabilities{ListChanged: true}},
	})
	server.AddReceivingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			switch method {
			case "tools/list":
				return list(ctx, req.GetParams().(*sdkmcp.ListToolsParams).Cursor), nil
			case "tools/call":
				t.Error("unexpected tool invocation during discovery")
				return nil, errors.New("unexpected tool invocation")
			}
			return next(ctx, method, req)
		}
	})
	srv := httptest.NewServer(sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return server }, nil))
	t.Cleanup(srv.Close)
	notify := func() {
		server.AddTool(&sdkmcp.Tool{Name: "trigger", InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
				return nil, errors.New("unexpected tool invocation")
			})
	}
	return &mcp.ServerConfig{Name: name, Type: "http", URL: srv.URL, Timeout: 2 * time.Second}, notify
}

func toolPage(name, next string) *sdkmcp.ListToolsResult {
	return &sdkmcp.ListToolsResult{
		Tools:      []*sdkmcp.Tool{{Name: name, InputSchema: map[string]any{"type": "object"}}},
		NextCursor: next,
	}
}

func TestMCPToolCatalogRejectsPartialDiscovery(t *testing.T) {
	var requests atomic.Int32
	var healthy atomic.Bool
	config, notify := serveToolCatalog(t, "demo", func(_ context.Context, cursor string) *sdkmcp.ListToolsResult {
		if requests.Add(1) > 2 {
			return toolPage("late", "")
		}
		if !healthy.Load() {
			return toolPage("partial", "same")
		}
		if cursor == "" {
			return &sdkmcp.ListToolsResult{Tools: []*sdkmcp.Tool{}, NextCursor: "next"}
		}
		if cursor != "next" {
			t.Errorf("second cursor = %q", cursor)
		}
		return toolPage("old", "")
	})
	other, _ := serveToolCatalog(t, "other", func(context.Context, string) *sdkmcp.ListToolsResult {
		return toolPage("old", "")
	})
	registry := NewRegistry()
	registry.Register(ToolImpl{Info: &schema.ToolInfo{Name: "builtin"}})
	manager := NewMCPToolManager()
	manager.RegisterToolsInRegistry(registry)
	defer func() { _ = manager.DisconnectAll() }()
	if err := manager.ConnectServer(t.Context(), "other", other); err != nil {
		t.Fatal(err)
	}
	checkFailure := func(want string) {
		t.Helper()
		snapshot := manager.InventorySnapshot()
		if requests.Load() != 2 || len(snapshot.Servers) != 2 || snapshot.Servers[0].Name != "demo" ||
			snapshot.Servers[0].Diagnostic != want || len(snapshot.Servers[0].Tools) != 0 || manager.ServerToolCount("other") != 1 {
			t.Fatalf("requests=%d inventory=%+v", requests.Load(), snapshot)
		}
		for _, name := range []string{"old", "partial", "late"} {
			if registry.Resolve("mcp__demo__" + name).Registered {
				t.Errorf("published demo tool %q after %s", name, want)
			}
		}
		if !registry.Resolve("builtin").Registered || !registry.Resolve("mcp__other__old").Registered {
			t.Fatal("unrelated registration removed")
		}
	}
	connect := func() error { return manager.ConnectServer(t.Context(), "demo", config) }
	if err := connect(); err == nil {
		t.Fatal("initial discovery accepted repeated cursor")
	}
	checkFailure("tool_discovery_failed")
	requests.Store(0)
	healthy.Store(true)
	if err := connect(); err != nil {
		t.Fatal(err)
	}
	if !registry.Resolve("mcp__demo__old").Registered || manager.ServerToolCount("demo") != 1 {
		t.Fatal("empty first page lost the second page")
	}
	removed := make(chan struct{}, 1)
	registry.OnUnregister(func(name string, _ ToolImpl) {
		if name == "mcp__demo__old" {
			removed <- struct{}{}
		}
	})
	requests.Store(0)
	healthy.Store(false)
	notify()
	select {
	case <-removed:
	case <-time.After(5 * time.Second):
		t.Fatal("no refresh after tools/list_changed")
	}
	checkFailure("tool_refresh_failed")
	requests.Store(0)
	if err := manager.ReconnectServer(t.Context(), "demo"); err == nil {
		t.Fatal("reconnect accepted repeated cursor")
	}
	checkFailure("tool_discovery_failed")
}

func TestMCPToolCatalogSlowRefresh(t *testing.T) {
	for _, action := range []string{"reconnect", "disconnect", "disconnect-all"} {
		t.Run(action, func(t *testing.T) {
			stalled, release := make(chan struct{}), make(chan struct{})
			var requests atomic.Int32
			config, notify := serveToolCatalog(t, "demo", func(ctx context.Context, cursor string) *sdkmcp.ListToolsResult {
				switch requests.Add(1) {
				case 1:
					return toolPage("old", "")
				case 2:
					return toolPage("partial", "slow")
				case 3:
					if cursor != "slow" {
						t.Errorf("cursor = %q", cursor)
					}
					close(stalled)
					select {
					case <-ctx.Done():
					case <-release:
					}
					return toolPage("late", "")
				default:
					return toolPage("replacement", "")
				}
			})
			config.Timeout = 500 * time.Millisecond
			manager := NewMCPToolManager()
			registry := NewRegistry()
			manager.RegisterToolsInRegistry(registry)
			defer func() { _ = manager.DisconnectAll() }()
			defer close(release)
			if err := manager.ConnectServer(t.Context(), "demo", config); err != nil {
				t.Fatal(err)
			}
			notify()
			select {
			case <-stalled:
			case <-time.After(5 * time.Second):
				t.Fatal("refresh did not reach the slow page")
			}
			done := make(chan error, 1)
			go func() {
				switch action {
				case "reconnect":
					done <- manager.ReconnectServer(t.Context(), "demo")
				case "disconnect":
					done <- manager.DisconnectServer("demo")
				case "disconnect-all":
					done <- manager.DisconnectAll()
				}
			}()
			select {
			case err := <-done:
				// Failed refresh already removed this generation before unlocking.
				if action == "disconnect" {
					if err == nil || !strings.Contains(err.Error(), "not found") {
						t.Fatalf("disconnect of retired server: %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("slow discovery blocked manager lifecycle")
			}
			want := 0
			if action == "reconnect" {
				want = 1
			}
			if manager.ServerToolCount("demo") != want || registry.Resolve("mcp__demo__replacement").Registered != (want == 1) ||
				registry.Resolve("mcp__demo__old").Registered || registry.Resolve("mcp__demo__partial").Registered || registry.Resolve("mcp__demo__late").Registered {
				t.Fatalf("unexpected catalog after %s: %+v", action, manager.InventorySnapshot())
			}
		})
	}
}
