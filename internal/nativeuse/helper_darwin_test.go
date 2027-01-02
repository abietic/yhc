package nativeuse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func fixtureHelper(t *testing.T, script string) (*swiftHelper, context.Context) {
	t.Helper()
	// Exercise the real subprocess and pipes without charging the protocol
	// deadline for macOS to admit a newly created executable on each case.
	ctx, cancel := context.WithCancel(context.Background())
	child, err := startHelper(ctx, "/bin/sh", "-c", script, cancel)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { child.stop(); cancel() })
	return child, ctx
}

func TestHelperRetiresInvalidOrUnsolicitedReplies(t *testing.T) {
	for _, reply := range []string{`{"id":2,"ok":true}`, `{"id":1}`, "bad"} {
		child, ctx := fixtureHelper(t, "read -r line\nprintf '%s\\n' '"+reply+"'\nread -r line\n")
		if _, err := child.call(ctx, "bind", nil, nil); !errors.Is(err, errUnavailable) {
			t.Fatalf("bad reply accepted: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("protocol failure did not retire session")
		}
	}
	child, ctx := fixtureHelper(t, "printf '%s\\n' '{\"id\":1,\"ok\":true}'\nread -r line\n")
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("unsolicited reply did not retire idle session")
	}
	if _, err := child.call(ctx, "observe", nil, nil); err == nil {
		t.Fatal("retired channel accepted observe")
	}
}

func TestServeRejectsUntrustedControlDirectoryBeforeStartingHelper(t *testing.T) {
	private := t.TempDir()
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{link, private} {
		if dir == private {
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := Serve(context.Background(), "/unused", "1:2:3", "", dir); err == nil || err.Error() != "invalid private control directory" {
			t.Fatalf("bad control directory: %v", err)
		}
	}
}

func TestHelperEOFOverlongReplyAndTimeoutTerminateProcess(t *testing.T) {
	cases := map[string]string{
		"eof":          "read -r line\nexit 0\n",
		"oversize":     "read -r line\n/usr/bin/head -c 2097153 /dev/zero\nread -r line\n",
		"unresponsive": "read -r line\nread -r line\n",
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, ctx := fixtureHelper(t, script)
			dispatched := 0
			if _, err := h.call(ctx, "append", nil, func() { dispatched++ }); !errors.Is(err, errUnavailable) || dispatched != 1 {
				t.Fatalf("dispatch=%d err=%v", dispatched, err)
			}
			select {
			case <-h.exited:
			case <-time.After(time.Second):
				t.Fatal("helper not reaped")
			}
		})
	}
}

func TestNativeWriteMissingReplySurvivesMCP(t *testing.T) {
	// One helper process, one applied action, then a lost reply. Control
	// failures before dispatch still arrive as ordinary tool errors.
	dir := t.TempDir()
	journal := filepath.Join(dir, "effects")
	script := `read -r line
printf '%s\n' '{"id":1,"ok":true,"value":{"revision":"helper","elements":[{"ref":"button","role":"button","actions":["press"]}]}}'
read -r line
printf '%s\n' '{"id":2,"ok":false,"code":"stale"}'
read -r line
printf '%s\n' '{"id":3,"ok":true,"value":{"revision":"new","elements":[{"ref":"button","role":"button","actions":["press"]}]}}'
read -r line
printf x >> '` + strings.ReplaceAll(journal, "'", "'\\''") + `'
exit 1`
	child, _ := fixtureHelper(t, script)
	s := newSession("computer", child.call)
	client, ctx := nativeTestClient(t, s)
	observation, err := s.tool(ctx, "observe", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"local rejection", "helper rejection", "lost"} {
		if stage == "lost" {
			observation, err = s.tool(ctx, "observe", nil)
			if err != nil {
				t.Fatal(err)
			}
		}
		revision := observation["revision"].(string)
		if stage == "local rejection" {
			revision = "stale"
		}
		res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "press", Arguments: map[string]any{"ref": "button", "revision": revision}})
		if err != nil || !res.IsError || (res.Meta["io.github.abietic.yhc/outcomeUnknown"] == true) != (stage == "lost") {
			t.Errorf("%s: result=%+v err=%v", stage, res, err)
		}
	}
	if got, err := os.ReadFile(journal); err != nil || string(got) != "x" {
		t.Fatalf("effects=%q: %v", got, err)
	}
}

func nativeTestClient(t *testing.T, s *session) (*mcp.ClientSession, context.Context) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "native", Version: "1"}, nil)
	registerTools(server, s.kind, s)
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	go func() { _ = server.Run(ctx, st) }()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, ctx
}

func TestNativeTextEditLostAppendConsumesObservation(t *testing.T) {
	var writes int
	s := newSession("textedit", func(_ context.Context, action string, _ map[string]any, sent func()) (map[string]any, error) {
		switch action {
		case "observe":
			return map[string]any{"revision": strings.Repeat("a", 64), "text": ""}, nil
		case "append":
			sent()
			writes++
			return nil, errUnavailable
		}
		return nil, errors.New("unexpected call")
	})
	client, ctx := nativeTestClient(t, s)
	obs, err := s.tool(ctx, "observe_document", nil)
	if err != nil {
		t.Fatal(err)
	}
	req := &mcp.CallToolParams{Name: "append_text", Arguments: map[string]any{"revision": obs["revision"], "text": "once"}}
	for _, unknown := range []bool{true, false} {
		res, err := client.CallTool(ctx, req)
		if err != nil || !res.IsError || (res.Meta["io.github.abietic.yhc/outcomeUnknown"] == true) != unknown {
			t.Fatalf("unknown=%t: result=%+v err=%v", unknown, res, err)
		}
	}
	if writes != 1 {
		t.Fatalf("append writes=%d, want 1", writes)
	}
}
