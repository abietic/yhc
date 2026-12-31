package browserpreview

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type memoryTransport struct{ connection *memoryConnection }

type failingWriteCloser struct{}

func (failingWriteCloser) Write([]byte) (int, error) { return 0, errors.New("unexpected dispatch") }
func (failingWriteCloser) Close() error              { return nil }

func (t memoryTransport) Connect(context.Context) (mcp.Connection, error) { return t.connection, nil }

type memoryConnection struct {
	incoming chan jsonrpc.Message
	outgoing chan jsonrpc.Message
	done     chan struct{}
	once     sync.Once
}

func (c *memoryConnection) Read(ctx context.Context) (jsonrpc.Message, error) {
	select {
	case message := <-c.incoming:
		return message, nil
	case <-c.done:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *memoryConnection) Write(ctx context.Context, message jsonrpc.Message) error {
	select {
	case c.outgoing <- message:
		return nil
	case <-c.done:
		return io.ErrClosedPipe
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *memoryConnection) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

func (*memoryConnection) SessionID() string { return "test" }

func nodeWorker(t *testing.T, source string) (*bridge, context.Context) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join(directory, "worker.cjs")
	if err := os.WriteFile(driver, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	worker, err := newBridge(ctx, node, driver, map[string]any{"controlDir": directory})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.close)
	return worker, ctx
}

func TestObservedActionArguments(t *testing.T) {
	for _, key := range []string{"start", "end"} {
		for _, bad := range []any{-1.0, 1.25, 2147483648.0, true, "1", nil} {
			if validArgument(key, bad) {
				t.Errorf("accepted %s=%v", key, bad)
			}
		}
		if !validArgument(key, 0.0) {
			t.Errorf("rejected %s=0", key)
		}
	}
	if validArgument("direction", "diagonal") || !validArgument("direction", "down") {
		t.Fatal("invalid scroll contract")
	}
}

func TestTextArgumentPreservesUnicodeAndEmptyInput(t *testing.T) {
	for _, text := range []string{"", strings.Repeat("中", 4096)} {
		if !validArgument("text", text) {
			t.Fatal("valid browser text rejected")
		}
	}
	if validArgument("text", 1.0) {
		t.Fatal("numeric input accepted as text")
	}
}

func TestBridgeStartsPrivateWorker(t *testing.T) {
	worker, ctx := nodeWorker(t, `const rl=require('node:readline').createInterface({input:process.stdin});rl.on('line',line=>{const q=JSON.parse(line);process.stdout.write(JSON.stringify({id:q.id,value:q.method==='init'?{ready:true}:{closed:true}})+String.fromCharCode(10))})`)
	result, err := worker.call(ctx, "close", nil)
	if err != nil || result["closed"] != true {
		t.Fatalf("close result=%v err=%v", result, err)
	}
}

func TestPrivateDirectoryRejectsWorldReadableDirectory(t *testing.T) {
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if validPrivateDirectory(directory) {
		t.Fatal("world-readable directory accepted")
	}
}

func TestBridgeKeepsRecoverableStaleErrorAlive(t *testing.T) {
	worker, ctx := nodeWorker(t, `const rl=require('node:readline').createInterface({input:process.stdin});rl.on('line',line=>{const q=JSON.parse(line);const r=q.method==='init'?{value:{ready:true}}:q.method==='stale'?{error:'stale observation'}:{value:{fresh:true}};process.stdout.write(JSON.stringify({id:q.id,...r})+String.fromCharCode(10))})`)
	if _, err := worker.call(ctx, "stale", nil); err == nil || err.Error() != "stale observation" {
		t.Fatalf("stale error=%v", err)
	}
	value, err := worker.call(ctx, "observe", nil)
	if err != nil || value["fresh"] != true {
		t.Fatalf("fresh value=%v err=%v", value, err)
	}
}

func TestBridgeCancelsBeforeQueuedDispatch(t *testing.T) {
	worker := &bridge{gate: make(chan struct{}, 1), done: make(chan struct{})}
	worker.gate <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := worker.call(ctx, "observe", nil); err == nil || err.Error() != "browser operation cancelled before dispatch" {
		t.Fatalf("queued cancellation=%v", err)
	}
}

func TestBridgeCancelsAfterGateAcquired(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 64 {
		worker := &bridge{gate: make(chan struct{}, 1), done: make(chan struct{}), input: failingWriteCloser{}, stop: func() {}}
		if _, err := worker.call(ctx, "observe", nil); err == nil || err.Error() != "browser operation cancelled before dispatch" {
			t.Fatalf("post-gate cancellation=%v", err)
		}
	}
}

func TestBridgeReportsUnexpectedWorkerExit(t *testing.T) {
	worker, ctx := nodeWorker(t, `const rl=require('node:readline').createInterface({input:process.stdin});rl.on('line',line=>{const q=JSON.parse(line);if(q.method==='init'){process.stdout.write(JSON.stringify({id:q.id,value:{ready:true}})+String.fromCharCode(10))}else{process.exit(7)}})`)
	if _, err := worker.call(ctx, "observe", nil); err == nil || err.Error() != "browser session is unavailable" {
		t.Fatalf("worker exit=%v", err)
	}
	select {
	case <-worker.done:
	case <-time.After(time.Second):
		t.Fatal("worker exit did not close lifecycle channel")
	}
}

func TestReadingStripFallback(t *testing.T) {
	encode := func(w int, gap int) []byte {
		t.Helper()
		frame := image.NewGray(image.Rect(0, 0, w, 64))
		draw.Draw(frame, frame.Bounds(), image.White, image.Point{}, draw.Src)
		for i := range 10 {
			x := 20 + i*18
			if i >= 5 {
				x += gap
			}
			draw.Draw(frame, image.Rect(x, 18, x+9, 42), image.Black, image.Point{}, draw.Src)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, frame); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	valid := encode(300, 0)
	if readingStrip(t.Context(), valid) == nil {
		t.Fatal("missing control strip")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if readingStrip(canceled, valid) != nil {
		t.Fatal("generated a strip after cancellation")
	}
	for name, data := range map[string][]byte{
		"truncated":    valid[:len(valid)/2],
		"irregular":    encode(300, 30),
		"wide":         encode(2049, 0),
		"image budget": append(valid, make([]byte, 256<<10)...),
		"clipped":      encode(187, 0),
	} {
		if readingStrip(t.Context(), data) != nil {
			t.Errorf("%s: expected original only", name)
		}
	}
}

func TestServeObservationAndScreenshotGuidance(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join(dir, "worker.cjs")
	// A sparse line with twelve identical marks, unrelated to the live fixture.
	frame := image.NewGray(image.Rect(0, 0, 360, 120))
	draw.Draw(frame, frame.Bounds(), image.White, image.Point{}, draw.Src)
	for i := range 12 {
		x := 30 + 20*i
		draw.Draw(frame, image.Rect(x, 55, x+12, 85), image.Black, image.Point{}, draw.Src)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, frame); err != nil {
		t.Fatal(err)
	}
	source := `const lines = require("node:readline").createInterface({input:process.stdin});
lines.on("line", line => {
  const {id, method} = JSON.parse(line);
  if (method === "click") {
    const {ref} = JSON.parse(line).params;
    process.stdout.write(JSON.stringify({id, error:"stale observation", outcomeUnknown:ref==="applied"})+"\n");
    return;
  }
  const value = {init:{ready:true}, observe:{content:"Pending", elements:[], status:[]},
    screenshot:{data:"` + base64.StdEncoding.EncodeToString(data.Bytes()) + `", mimeType:"image/png"}}[method];
  process.stdout.write(JSON.stringify({id, value}) + "\n");
});`
	if err := os.WriteFile(driver, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, node, driver, "http://127.0.0.1:1", dir, false, false, serverTransport)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = session.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
		case <-ctx.Done():
			t.Error("server did not stop")
		}
	}()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	descriptions := map[string]string{}
	for _, tool := range list.Tools {
		descriptions[tool.Name] = tool.Description
	}
	for name, terms := range map[string][]string{
		"observe":     {"content", "table rows", "status", "elements", "actions"},
		"select_text": {"UTF-16"},
		"insert_text": {"selection"},
		"scroll":      {"observed"},
		"screenshot":  {"image-capable", "text drawn", "canvas"},
	} {
		for _, term := range terms {
			if !strings.Contains(descriptions[name], term) {
				t.Errorf("%s description missing %q", name, term)
			}
		}
	}
	call := func(name string) []mcp.Content {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		if err != nil || res.IsError {
			t.Fatalf("%s failed: %v, %v", name, res, err)
		}
		return res.Content
	}
	obs := call("observe")
	for _, ref := range []string{"applied", "rejected"} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "click", Arguments: map[string]any{"session": "a", "version": 1, "ref": ref}})
		if err != nil || !result.IsError || (result.Meta["io.github.abietic.yhc/outcomeUnknown"] == true) != (ref == "applied") {
			t.Fatalf("click %s: result=%+v err=%v", ref, result, err)
		}
	}
	if len(obs) != 1 || !strings.Contains(obs[0].(*mcp.TextContent).Text, `"content":"Pending"`) {
		t.Fatal("worker document content lost")
	}
	shot := call("screenshot")
	if len(shot) != 3 || shot[0].(*mcp.ImageContent).MIMEType != "image/png" || !bytes.Equal(shot[0].(*mcp.ImageContent).Data, data.Bytes()) {
		t.Fatal("expected original screenshot, reading guidance and a spacing aid")
	}
	detail, err := png.Decode(bytes.NewReader(shot[2].(*mcp.ImageContent).Data))
	if err != nil {
		t.Fatal(err)
	}
	// The guide must preserve all ink and introduce a wider break every three marks.
	var starts []int
	ink := 0
	for y := range detail.Bounds().Dy() {
		black := false
		for x := range detail.Bounds().Dx() {
			next := color.GrayModel.Convert(detail.At(x, y)).(color.Gray).Y == 0
			if next {
				ink++
			}
			if next && !black && y == detail.Bounds().Dy()/2 {
				starts = append(starts, x)
			}
			black = next
		}
	}
	if ink != 12*12*30 || len(starts) != 12 || starts[3]-starts[2] <= starts[1]-starts[0] {
		t.Fatalf("ink=%d starts=%v", ink, starts)
	}
	guidance := shot[1].(*mcp.TextContent).Text
	// The spacing aid can put a separator on the edge of a group. The
	// model must check the original before entering punctuation in a code.
	for _, cue := range []string{"group boundaries", "ASCII", "hyphen-minus '-' (U+002D)", "Preserve explicit Unicode punctuation"} {
		if !strings.Contains(guidance, cue) {
			t.Errorf("missing separator check %q", cue)
		}
	}
	if !strings.Contains(guidance, "spacing") {
		t.Fatal("guide must explain added spacing")
	}
	for _, term := range []string{"directly from the attached image", "content", "status", "elements", "shared browser tools"} {
		if !strings.Contains(guidance, term) {
			t.Errorf("screenshot guidance missing %q", term)
		}
	}
}

func TestServeClosesAfterCloseResponse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(directory, "worker-exited")
	driver := filepath.Join(directory, "worker.cjs")
	source := fmt.Sprintf(`const fs=require('node:fs');process.on('exit',()=>fs.writeFileSync(%q,'done'));const rl=require('node:readline').createInterface({input:process.stdin});rl.on('line',line=>{const q=JSON.parse(line);process.stdout.write(JSON.stringify({id:q.id,value:q.method==='init'?{ready:true}:{closed:true}})+String.fromCharCode(10))})`, marker)
	if err := os.WriteFile(driver, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	connection := &memoryConnection{incoming: make(chan jsonrpc.Message, 4), outgoing: make(chan jsonrpc.Message, 4), done: make(chan struct{})}
	finished := make(chan error, 1)
	go func() {
		finished <- serve(context.Background(), node, driver, "http://127.0.0.1:1", directory, false, false, memoryTransport{connection})
	}()
	send := func(line string) {
		message, err := jsonrpc.DecodeMessage([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		connection.incoming <- message
	}
	receive := func() jsonrpc.Message {
		select {
		case message := <-connection.outgoing:
			return message
		case <-time.After(time.Second):
			t.Fatal("MCP response timed out")
			return nil
		}
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	_ = receive()
	send(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"close","arguments":{}}}`)
	response := receive()
	encoded, err := jsonrpc.EncodeMessage(response)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) == "" || !strings.Contains(string(encoded), `\"closed\":true`) {
		t.Fatalf("close response=%s", encoded)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("serve exit=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("serve did not exit after close response")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("worker was not reaped: %v", err)
	}
}
