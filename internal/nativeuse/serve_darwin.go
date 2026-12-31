package nativeuse

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	yhcmcp "github.com/abietic/yhc/engine/mcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var windowToken = regexp.MustCompile(`^[1-9][0-9]{0,9}:[1-9][0-9]{0,12}:[1-9][0-9]{0,18}$`)

// Serve runs one host-approved native target for the lifetime of its MCP stdin.
func Serve(ctx context.Context, helper, window, document, dir string) error {
	if !filepath.IsAbs(helper) || !filepath.IsAbs(dir) {
		return errUnavailable
	}
	kind, flag, target := "computer", "--window", window
	if document != "" {
		if window != "" || !filepath.IsAbs(document) || filepath.Clean(document) != document || !strings.EqualFold(filepath.Ext(document), ".txt") || strings.ContainsAny(document, "\x00\r\n") {
			return errUnavailable
		}
		kind, flag, target = "textedit", "--document", document
	} else if !windowToken.MatchString(window) {
		return errUnavailable
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return errors.New("invalid private control directory")
	}
	socket := filepath.Join(dir, "browser-use.sock")
	if _, err := os.Lstat(socket); !os.IsNotExist(err) {
		return errors.New("control socket unavailable")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	child, err := startHelper(ctx, helper, flag, target, cancel)
	if err != nil {
		return err
	}
	defer child.stop()
	if _, err = child.call(ctx, "bind", nil, nil); err != nil {
		return errors.New("approved native target unavailable")
	}
	s := newSession(kind, child.call)
	defer s.close()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return errors.New("control socket unavailable")
	}
	if err = os.Chmod(socket, 0o600); err != nil {
		listener.Close()
		return errors.New("cannot protect control socket")
	}
	var handlers sync.WaitGroup
	handlers.Add(1)
	go func() { defer handlers.Done(); serveControl(ctx, listener, s, &handlers) }()
	defer func() { cancel(); listener.Close(); handlers.Wait() }()
	server := mcp.NewServer(&mcp.Implementation{Name: "yhc-" + kind, Version: "0.1.0"}, nil)
	registerTools(server, kind, s)
	return server.Run(ctx, &mcp.StdioTransport{})
}

func serveControl(ctx context.Context, listener *net.UnixListener, s *session, wg *sync.WaitGroup) {
	slots := make(chan struct{}, 8)
	for {
		c, err := listener.AcceptUnix()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots; c.Close() }()
			stop := context.AfterFunc(ctx, func() { c.Close() })
			defer stop()
			_ = c.SetDeadline(time.Now().Add(5 * time.Second))
			data, err := io.ReadAll(io.LimitReader(c, 513))
			if err != nil || len(data) > 512 {
				return
			}
			var q struct {
				Action  string         `json:"action"`
				Binding map[string]any `json:"binding"`
			}
			var result map[string]any
			if err = json.Unmarshal(data, &q); err == nil {
				result, err = s.control(ctx, q.Action, q.Binding)
			}
			if err != nil {
				result = map[string]any{"error": "request rejected"}
			}
			_ = json.NewEncoder(c).Encode(result)
		}()
	}
}

type nativeTool struct {
	name, description string
	keys              []string
}

func registerTools(server *mcp.Server, kind string, s *session) {
	tools := []nativeTool{
		{"observe_document", "Observe the approved TextEdit document.", nil},
		{"append_text", "Append text using a current document revision.", []string{"revision", "text"}},
	}
	if kind == "computer" {
		tools = []nativeTool{
			{"observe", "Read accessible text, controls and their current values in the shared window. For a readback, report the requested control’s observed value. Use its revision and ref for one action when a change is needed.", nil},
			{"press", "Press an element from the most recent observation.", []string{"revision", "ref"}},
			{"type_text", "Replace the value of an observed editable field. To confirm the edit, call observe again and read its current value in the elements array.", []string{"revision", "ref", "text"}},
			{"scroll", "Scroll an observed scrollable element.", []string{"revision", "ref", "direction"}},
			{"press_key", "Activate this control’s Enter or Escape action when the user asks to submit or cancel. This can change or close the window.", []string{"revision", "ref", "key"}},
			{"screenshot", "Capture pixels of the approved window for visual details. For text and field values, use observe. Reading screenshot pixels requires an image-capable model.", nil},
		}
	}
	for _, t := range tools {
		props := map[string]any{}
		for _, k := range t.keys {
			p := map[string]any{"type": "string"}
			switch k {
			case "key":
				p["enum"] = []string{"Enter", "Escape"}
			case "direction":
				p["enum"] = []string{"up", "down", "left", "right"}
			}
			props[k] = p
		}
		schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		tool := &mcp.Tool{Name: t.name, Description: t.description, InputSchema: schema}
		if len(t.keys) == 0 {
			tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
		} else {
			schema["required"] = t.keys
		}
		server.AddTool(tool, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args map[string]any
			if len(r.Params.Arguments) > 0 && json.Unmarshal(r.Params.Arguments, &args) != nil || len(args) != len(t.keys) {
				return rejected("Invalid native tool arguments."), nil
			}
			for _, k := range t.keys {
				if _, ok := args[k].(string); !ok {
					return rejected("Invalid native tool arguments."), nil
				}
			}
			value, err := s.tool(ctx, t.name, args)
			if err != nil {
				result := rejected(err.Error())
				if _, unknown := errors.AsType[unknownOutcomeError](err); unknown {
					result.Meta = mcp.Meta{yhcmcp.OutcomeUnknownMeta: true}
				}
				return result, nil
			}
			if t.name == "screenshot" {
				encoded, _ := value["jpeg"].(string)
				b, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil || len(b) == 0 {
					return rejected("Computer window is unavailable."), nil
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{MIMEType: "image/jpeg", Data: b}, &mcp.TextContent{Text: "For text, use the shared window’s observe result and read the control’s value in elements. Observe again after an edit. A matching field value verifies the edit. Keep window access within the shared window tools."}}}, nil
			}
			data, err := json.Marshal(value)
			if err != nil {
				return rejected("Native operation unavailable."), nil
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil
		})
	}
}

func rejected(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}}
}
