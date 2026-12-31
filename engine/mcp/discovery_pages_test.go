package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPDiscoveryReadsAllPages(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "pages", Version: "1"}, &sdkmcp.ServerOptions{PageSize: 1})
	read := func(context.Context, *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
		t.Error("listing must not read resources")
		return nil, errors.New("unexpected read")
	}
	for _, name := range []string{"alpha", "beta"} {
		server.AddResource(&sdkmcp.Resource{Name: name, URI: "data://local/" + name}, read)
		server.AddResourceTemplate(&sdkmcp.ResourceTemplate{Name: name, URITemplate: "data://local/" + name + "/{id}"}, read)
		server.AddPrompt(&sdkmcp.Prompt{Name: name}, func(context.Context, *sdkmcp.GetPromptRequest) (*sdkmcp.GetPromptResult, error) {
			t.Error("listing must not run prompts")
			return nil, errors.New("unexpected prompt")
		})
	}
	ct, st := sdkmcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ss.Close() }()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "reader", Version: "1"}, nil)
	var loop bool
	var pages int
	client.AddSendingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			if method == "resources/list" && loop {
				pages++
				if pages > 2 {
					return nil, errors.New("unexpected third page")
				}
				return &sdkmcp.ListResourcesResult{NextCursor: "same"}, nil
			}
			return next(ctx, method, req)
		}
	})
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	c := NewMCPClient(ServerConfig{Name: "pages"})
	c.session, c.connected = session, true
	resources, err := c.ListResources(ctx)
	if err != nil || len(resources) != 2 || resources[0].Name != "alpha" || resources[1].URI != "data://local/beta" || resources[1].ServerName != "pages" {
		t.Errorf("resources: %+v %v", resources, err)
	}
	templates, err := c.ListResourceTemplates(ctx)
	if err != nil || len(templates) != 2 || templates[0].Name != "alpha" || templates[1].URITemplate != "data://local/beta/{id}" || templates[1].ServerName != "pages" {
		t.Errorf("templates: %+v %v", templates, err)
	}
	prompts, err := c.ListPrompts(ctx)
	if err != nil || len(prompts) != 2 || prompts[0].Name != "alpha" || prompts[1].Name != "beta" || prompts[1].ServerName != "pages" {
		t.Errorf("prompts: %+v %v", prompts, err)
	}
	loop = true
	if items, err := c.ListResources(ctx); err == nil || pages != 2 || items != nil {
		t.Fatalf("cyclic cursor: pages=%d items=%+v err=%v", pages, items, err)
	}
	cancel()
	if items, err := c.ListResources(ctx); !errors.Is(err, context.Canceled) || len(items) != 0 {
		t.Fatalf("canceled discovery: %+v %v", items, err)
	}
}

func TestListToolsCatalog(t *testing.T) {
	for _, tc := range []struct {
		name string
		next []string
	}{
		{"complete", []string{"a", ""}},
		{"replace-session", []string{"a", ""}},
		{"repeat", []string{"a", "a"}},
		{"cycle", []string{"a", "b", "a"}},
		{"cancel-last", []string{"a", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "pages", Version: "1"}, nil)
			ct, st := sdkmcp.NewInMemoryTransports()
			ss, err := server.Connect(ctx, st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ss.Close() }()
			client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "reader", Version: "1"}, nil)
			c := NewMCPClient(ServerConfig{Name: "pages", Timeout: time.Second})
			var replacement *sdkmcp.ClientSession
			if tc.name == "replace-session" {
				replacement = newGenerationTestSession(t, "replacement")
			}
			var pages int
			var deadline time.Time
			client.AddSendingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
				return func(pageCtx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
					if method != "tools/list" {
						return next(pageCtx, method, req)
					}
					i := pages
					pages++
					if i >= len(tc.next) {
						return nil, errors.New("unexpected extra page")
					}
					cursor := req.GetParams().(*sdkmcp.ListToolsParams).Cursor
					if i == 0 && cursor != "" || i > 0 && cursor != tc.next[i-1] {
						t.Errorf("page %d: unexpected cursor %q", i, cursor)
					}
					d, ok := pageCtx.Deadline()
					if !ok || i > 0 && d != deadline {
						t.Errorf("page %d: missing or reset discovery deadline", i)
					}
					deadline = d
					if replacement != nil && i == 0 {
						// Publish another session while the first page is in flight.
						if !c.mu.TryLock() {
							return nil, errors.New("client lock held during SDK request")
						}
						c.session = replacement
						c.connectionGeneration++
						c.mu.Unlock()
					}
					if tc.name == "cancel-last" && i == 1 {
						cancel()
					}
					return &sdkmcp.ListToolsResult{
						Tools:      []*sdkmcp.Tool{{Name: []string{"one", "two", "three"}[i]}},
						NextCursor: tc.next[i],
					}, nil
				}
			})
			session, err := client.Connect(ctx, ct, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close() }()
			c.session, c.connected = session, true
			tools, err := c.ListTools(ctx)
			if pages != len(tc.next) {
				t.Fatalf("requests = %d, want %d", pages, len(tc.next))
			}
			if tc.name == "complete" || tc.name == "replace-session" {
				if err != nil || len(tools) != 2 || tools[0].Name != "one" || tools[1].Name != "two" || tools[1].ServerName != "pages" {
					t.Fatalf("complete list: %+v %v", tools, err)
				}
			} else if tools != nil || err == nil || tc.name == "cancel-last" && !errors.Is(err, context.Canceled) {
				t.Fatalf("failed discovery: %+v %v", tools, err)
			}
		})
	}
}
