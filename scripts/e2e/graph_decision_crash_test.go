package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/server/appserver"
)

// Stop a real plain CLI while its follow-up model request is in flight. Each
// reader below is a new process with access to the same on-disk session.
func TestCrashAfterWriteBlocksTransportResume(t *testing.T) {
	root, repo := scenarioRepo(t, map[string]string{"README.md": "fixture"})
	binary := e2eBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	provider := newProvider(t, providerScript{SchemaVersion: 1, Steps: []providerStep{
		{Kind: "tool_call", CallID: "write", Tool: "Write", Arguments: json.RawMessage(`{"file_path":"effect.txt","content":"once"}`)},
		{Kind: "block_until_cancel", CallID: "never", Tool: "Write", Arguments: json.RawMessage(`{}`), ExpectPrior: []priorToolResult{{CallID: "write"}}},
	}}, []string{"Write"})
	defer provider.server.Close()
	flags := []string{"--provider", "openai", "--model", "gpt-4o", "--api-key", "fixture", "--base-url", provider.server.URL, "--tools", "Write"}
	command := func(args ...string) *exec.Cmd {
		return presentationCommand(ctx, binary, root, repo, append(args, flags...)...)
	}
	writer := command("--plain")
	writer.Stdin = strings.NewReader("create effect.txt\ny\n")
	var output limitedBuffer
	writer.Stdout, writer.Stderr = &output, &output
	if err := writer.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- writer.Wait() }()
	select {
	case <-provider.started:
		if err := writer.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err == nil {
			t.Fatal("writer exited normally")
		}
	case err := <-done:
		t.Fatalf("CLI exited before receiving tool result: %v, %s", err, output.Bytes())
	}
	effect := filepath.Join(repo, "effect.txt")
	if data, err := os.ReadFile(effect); err != nil || string(data) != "once" {
		t.Fatalf("Write did not complete: %v, %q", err, data)
	}
	paths, err := filepath.Glob(filepath.Join(repo, ".yhc", "transcripts", "*.jsonl.runtime-inputs.json"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("expected a single runtime ledger: %v %v", paths, err)
	}
	path := strings.TrimSuffix(paths[0], ".runtime-inputs.json")
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	before := make(map[string]string)
	for _, name := range []string{path, paths[0], path + ".project-graph-checkpoint.json", effect} {
		before[name] = hash(t, name)
	}
	want := engine.ErrToolExecutionUncertain.Error()
	for _, cmd := range []*exec.Cmd{
		presentationCommand(ctx, binary, root, repo, "sessions", "resume", id),
		command("resume", id),
		command("--plain", "--resume", id),
		command("exec", "--resume", id, "continue"),
		command("exec", "-y", "--resume", id, "continue"),
		command("goal", "run", "--max-continuations", "1", "--resume", id),
	} {
		out, err := cmd.CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte(want)) || bytes.Contains(out, []byte("Resume this session with:")) {
			t.Fatalf("expected blocked %s with no bootstrap hint: %v, %s", cmd.Args[1], err, out)
		}
	}
	for _, method := range []string{"session/load", "session/resume"} {
		checkBlockedACPRecovery(t, command("serve", "acp"), method, id, repo, want)
	}
	host, stop := startPresentationServer(ctx, t, binary, root, repo, flags...)
	defer stop()
	body, err := json.Marshal(appserver.AttachTurnRequest{Prompt: "continue", ClientTurnID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host.URL+"/v1/durable-sessions/"+id+"/attach-turn", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+host.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var failure appserver.ErrorEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&failure); err != nil || resp.StatusCode != http.StatusUnprocessableEntity ||
		failure.Error.Code != "attach_failed" || !strings.Contains(failure.Error.Message, want) {
		t.Fatalf("attach: status=%d err=%v failure=%+v", resp.StatusCode, err, failure)
	}
	for name, digest := range before {
		if hash(t, name) != digest {
			t.Errorf("blocked restore changed %s", filepath.Base(name))
		}
	}
	if got := provider.requestCount(); got != 2 {
		t.Fatalf("model requests=%d, want initial turn and tool response only", got)
	}
}

func checkBlockedACPRecovery(t *testing.T, cmd *exec.Cmd, method, id, repo, want string) {
	t.Helper()
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("stop ACP: %v", err)
		}
	}()
	encoder, decoder := json.NewEncoder(in), json.NewDecoder(out)
	for index, call := range []map[string]any{
		{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}},
		{"jsonrpc": "2.0", "id": 2, "method": method, "params": map[string]any{"sessionId": id, "cwd": repo, "mcpServers": []any{}}},
	} {
		if err := encoder.Encode(call); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			ID    int
			Error json.RawMessage
		}
		if err := decoder.Decode(&reply); err != nil || reply.ID != index+1 ||
			index == 0 && reply.Error != nil || index == 1 && !bytes.Contains(reply.Error, []byte(want)) {
			t.Fatalf("unexpected ACP %s response %d: %v %s", method, reply.ID, err, reply.Error)
		}
	}
}
