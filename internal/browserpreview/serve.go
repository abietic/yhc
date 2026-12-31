// Package browserpreview serves a fixed, host-approved local browser surface.
package browserpreview

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	yhcmcp "github.com/abietic/yhc/engine/mcp"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxLineBytes = 7 * 1024 * 1024

type request struct {
	ID     int64          `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}
type response struct {
	ID             int64          `json:"id"`
	Value          map[string]any `json:"value"`
	Error          string         `json:"error"`
	OutcomeUnknown bool           `json:"outcomeUnknown"`
	Fatal          bool           `json:"fatal"`
}

type unknownOutcomeError string

func (e unknownOutcomeError) Error() string { return string(e) }

type bridge struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Scanner
	stop   context.CancelFunc
	done   chan struct{}
	gate   chan struct{}
	mu     sync.Mutex
	nextID int64
	closed bool
}

// closeAfterWriteTransport delays shutdown until the successful close tool
// result has been written to the MCP peer. Cancelling from the handler itself
// races the SDK's response write and can lose the acknowledgement.
type closeAfterWriteTransport struct {
	base    mcp.Transport
	cancel  context.CancelFunc
	mu      sync.Mutex
	pending bool
}

func (t *closeAfterWriteTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	connection, err := t.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &closeAfterWriteConnection{Connection: connection, transport: t}, nil
}

func (t *closeAfterWriteTransport) arm() {
	t.mu.Lock()
	t.pending = true
	t.mu.Unlock()
}

func (t *closeAfterWriteTransport) consumeCloseResult(message jsonrpc.Message) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.pending {
		return false
	}
	response, ok := message.(*jsonrpc.Response)
	if !ok {
		return false
	}
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(response.Result, &result) != nil {
		return false
	}
	for _, content := range result.Content {
		if content.Type == "text" && content.Text == `{"closed":true}` {
			t.pending = false
			return true
		}
	}
	return false
}

type closeAfterWriteConnection struct {
	mcp.Connection
	transport *closeAfterWriteTransport
}

func (c *closeAfterWriteConnection) Write(ctx context.Context, message jsonrpc.Message) error {
	err := c.Connection.Write(ctx, message)
	if err == nil && c.transport.consumeCloseResult(message) {
		c.transport.cancel()
	}
	return err
}

func newBridge(ctx context.Context, node, driver string, init map[string]any) (*bridge, error) {
	controlDirectory, _ := init["controlDir"].(string)
	if !filepath.IsAbs(node) || !filepath.IsAbs(driver) || !validPrivateDirectory(controlDirectory) {
		return nil, errors.New("browser preview unavailable")
	}
	childCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(childCtx, node, driver)
	input, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, errors.New("browser preview unavailable")
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, errors.New("browser preview unavailable")
	}
	if err = cmd.Start(); err != nil {
		cancel()
		return nil, errors.New("browser preview unavailable")
	}
	worker := &bridge{cmd: cmd, input: input, output: bufio.NewScanner(output), stop: cancel, done: make(chan struct{}), gate: make(chan struct{}, 1)}
	worker.output.Buffer(make([]byte, 4096), maxLineBytes)
	go func() { _ = cmd.Wait(); close(worker.done) }()
	ready, err := worker.call(ctx, "init", init)
	if err != nil || ready["ready"] != true {
		worker.forceClose()
		return nil, errors.New("browser preview unavailable")
	}
	return worker, nil
}

func (b *bridge) forceClose() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		_ = b.input.Close()
		b.stop()
	}
	b.mu.Unlock()
}

func (b *bridge) close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	_ = b.input.Close()
	b.mu.Unlock()
	select {
	case <-b.done:
	case <-time.After(2 * time.Second):
		b.stop()
		<-b.done
	}
}

func (b *bridge) live() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.closed
}

func (b *bridge) call(ctx context.Context, method string, params map[string]any) (map[string]any, error) {
	select {
	case b.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, errors.New("browser operation cancelled before dispatch")
	case <-b.done:
		return nil, errors.New("browser session is unavailable")
	}
	defer func() { <-b.gate }()
	if ctx.Err() != nil {
		return nil, errors.New("browser operation cancelled before dispatch")
	}
	if !b.live() {
		return nil, errors.New("browser session is unavailable")
	}
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.mu.Unlock()
	line, err := json.Marshal(request{ID: id, Method: method, Params: params})
	if err != nil || len(line) > maxLineBytes {
		return nil, errors.New("browser operation unavailable")
	}
	written := make(chan error, 1)
	go func() {
		n, writeErr := b.input.Write(append(line, '\n'))
		switch {
		case n < len(line)+1:
			// The worker only dispatches complete newline-delimited frames.
			written <- errors.New("browser session is unavailable")
		case writeErr != nil:
			written <- unknownOutcomeError("browser session is unavailable")
		default:
			written <- nil
		}
	}()
	select {
	case err = <-written:
		if err != nil {
			b.forceClose()
			return nil, err
		}
	case <-ctx.Done():
		b.forceClose()
		return nil, unknownOutcomeError("browser operation outcome unknown")
	case <-b.done:
		return nil, unknownOutcomeError("browser session is unavailable")
	}
	type received struct {
		reply response
		ok    bool
	}
	next := make(chan received, 1)
	go func() {
		if !b.output.Scan() {
			next <- received{}
			return
		}
		var reply response
		if json.Unmarshal(b.output.Bytes(), &reply) != nil || reply.ID != id {
			next <- received{}
			return
		}
		next <- received{reply, true}
	}()
	select {
	case got := <-next:
		if !got.ok || got.reply.Fatal || (got.reply.Error == "" && got.reply.Value == nil) {
			b.forceClose()
			return nil, unknownOutcomeError("browser session is unavailable")
		}
		if got.reply.OutcomeUnknown {
			return nil, unknownOutcomeError("browser operation outcome unknown")
		}
		if got.reply.Error != "" {
			return nil, browserError(got.reply.Error)
		}
		return got.reply.Value, nil
	case <-ctx.Done():
		b.forceClose()
		return nil, unknownOutcomeError("browser operation outcome unknown")
	case <-b.done:
		return nil, unknownOutcomeError("browser session is unavailable")
	case <-time.After(10 * time.Second):
		b.forceClose()
		return nil, unknownOutcomeError("browser operation unavailable")
	}
}

func browserError(message string) error {
	if len(message) > 256 {
		return errors.New("browser operation unavailable")
	}
	for _, allowed := range []string{"stale", "page ", "element ", "canvas ", "text ", "invalid ", "preview ", "outcome unknown", "session is closed", "browser-use pilot"} {
		if len(message) >= len(allowed) && message[:len(allowed)] == allowed {
			return errors.New(message)
		}
	}
	return errors.New("browser operation unavailable")
}

type tool struct {
	name, description string
	keys              []string
	readOnly          bool
}

func rejected(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}}
}

func validArgument(key string, value any) bool {
	switch key {
	case "direction":
		return value == "up" || value == "down"
	case "start", "end":
		n, ok := value.(float64)
		return ok && n >= 0 && n <= 2147483647 && n == float64(int64(n))
	case "version", "start_x", "start_y", "end_x", "end_y":
		_, ok := value.(float64)
		return ok
	default:
		// BrowserUseSession enforces the text limit in JavaScript UTF-16 code units.
		_, ok := value.(string)
		return ok
	}
}

// Serve starts the private browser before making model-visible tools available.
func Serve(ctx context.Context, node, driver, origin, controlDirectory string, openHome, floatingPreview bool) error {
	return serve(ctx, node, driver, origin, controlDirectory, openHome, floatingPreview, &mcp.StdioTransport{})
}

func serve(ctx context.Context, node, driver, origin, controlDirectory string, openHome, floatingPreview bool, transport mcp.Transport) error {
	worker, err := newBridge(ctx, node, driver, map[string]any{
		"origin": origin, "controlDir": controlDirectory, "openHome": openHome, "floatingPreview": floatingPreview,
	})
	if err != nil {
		return err
	}
	defer worker.close()
	serverCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	closedByPeer := errors.New("browser close acknowledged")
	closeTransport := &closeAfterWriteTransport{base: transport, cancel: func() { cancel(closedByPeer) }}
	go func() {
		select {
		case <-worker.done:
			cancel(errors.New("browser worker exited"))
		case <-serverCtx.Done():
		}
	}()
	server := mcp.NewServer(&mcp.Implementation{Name: "yhc-browser-preview", Version: "0.1.0"}, nil)
	for _, definition := range []tool{
		{"open", "Open an approved-origin path in a fresh browser.", []string{"path"}, false},
		{"observe", "Read the shared page. content shows document text, headings, table rows and cells, and control states. status contains visible output and status messages. Use only the actions listed in elements with the current session, version and ref. Observe again after each action.", nil, true},
		{"click", "Click an element from the most recent observation.", []string{"session", "version", "ref"}, false},
		{"type", "Replace text in an observed editable element.", []string{"session", "version", "ref", "text"}, false},
		{"select_text", "Select [start,end) UTF-16 offsets inside an observed text field. Observe again before inserting.", []string{"session", "version", "ref", "start", "end"}, false},
		{"insert_text", "Insert at the caret or replace the selection in the observed text field without the system clipboard.", []string{"session", "version", "ref", "text"}, false},
		{"scroll", "Scroll one page up or down inside the observed scrollable element. moved=false means no progress.", []string{"session", "version", "ref", "direction"}, false},
		{"drag", "Drag inside an observed canvas using CSS pixels relative to that canvas.", []string{"session", "version", "ref", "start_x", "start_y", "end_x", "end_y"}, false},
		{"screenshot", "Capture the approved page for an image-capable model to read visual details, including text drawn in images or on a canvas. Use observe for document text and control references.", nil, true},
		{"close", "Close this non-recoverable browser session.", nil, false},
	} {
		properties := map[string]any{}
		for _, key := range definition.keys {
			kind := "string"
			if key == "version" || key == "start_x" || key == "start_y" || key == "end_x" || key == "end_y" {
				kind = "number"
			}
			property := map[string]any{"type": kind}
			switch key {
			case "start", "end":
				property["type"] = "integer"
				property["minimum"] = 0
				property["maximum"] = 2147483647
			case "direction":
				property["enum"] = []string{"up", "down"}
			}
			properties[key] = property
		}
		schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(definition.keys) != 0 {
			schema["required"] = definition.keys
		}
		item := &mcp.Tool{Name: definition.name, Description: definition.description, InputSchema: schema}
		if definition.readOnly {
			item.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
		}
		server.AddTool(item, func(call context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := map[string]any{}
			if len(request.Params.Arguments) > 0 && json.Unmarshal(request.Params.Arguments, &args) != nil || len(args) != len(definition.keys) {
				return rejected("Invalid browser tool arguments."), nil
			}
			for _, key := range definition.keys {
				if !validArgument(key, args[key]) {
					return rejected("Invalid browser tool arguments."), nil
				}
			}
			value, callErr := worker.call(call, definition.name, args)
			if callErr != nil {
				result := rejected(callErr.Error())
				if _, unknown := errors.AsType[unknownOutcomeError](callErr); unknown && !definition.readOnly {
					result.Meta = mcp.Meta{yhcmcp.OutcomeUnknownMeta: true}
				}
				return result, nil
			}
			if definition.name == "screenshot" {
				encoded, _ := value["data"].(string)
				data, decodeErr := base64.StdEncoding.DecodeString(encoded)
				if decodeErr != nil || len(data) == 0 || len(data) > 5*1024*1024 {
					return rejected("Browser screenshot is unavailable."), nil
				}
				guide := &mcp.TextContent{Text: "Read visual details and text drawn in images or on a canvas directly from the attached image. Use the current observe result for document text (content), live output (status), and control references (elements). Keep page access within the shared browser tools."}
				content := []mcp.Content{&mcp.ImageContent{MIMEType: "image/png", Data: data}, guide}
				if strip := readingStrip(call, data); strip != nil {
					guide.Text += " The second image repeats one line with extra spacing every three marks. Compare each group with the original and join them without adding spaces." +
						" Before copying an identifier, check separators at group boundaries against the original. In a plain ASCII identifier, enter a short hyphen as the literal keyboard hyphen-minus '-' (U+002D) in the tool argument. Preserve explicit Unicode punctuation in other text." +
						" Only use the first image for coordinates."
					content = append(content, &mcp.ImageContent{MIMEType: "image/png", Data: strip})
				}
				return &mcp.CallToolResult{Content: content}, nil
			}
			data, encodeErr := json.Marshal(value)
			if encodeErr != nil {
				return rejected("Browser operation unavailable."), nil
			}
			result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
			if definition.name == "close" {
				closeTransport.arm()
			}
			return result, nil
		})
	}
	err = server.Run(serverCtx, closeTransport)
	if errors.Is(err, context.Canceled) && errors.Is(context.Cause(serverCtx), closedByPeer) {
		return nil
	}
	return err
}
