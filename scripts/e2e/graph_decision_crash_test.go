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

type crashedWriteSession struct {
	ctx                                          context.Context
	binary, root, repo, id, path, ledger, effect string
	flags                                        []string
	envelope                                     map[string]json.RawMessage
	provider                                     *provider
	command                                      func(...string) *exec.Cmd
}

// Kill the real plain CLI only after the provider has received the result.
// None of the subsequent readers share the original engine or its memory.
func crashAfterWrite(t *testing.T, checkLive bool) *crashedWriteSession {
	t.Helper()
	root, repo := scenarioRepo(t, map[string]string{"README.md": "fixture"})
	binary := e2eBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	provider := newProvider(t, providerScript{SchemaVersion: 1, Steps: []providerStep{
		{Kind: "tool_call", CallID: "write", Tool: "Write", Arguments: json.RawMessage(`{"file_path":"effect.txt","content":"once"}`)},
		{Kind: "block_until_cancel", CallID: "never", Tool: "Write", Arguments: json.RawMessage(`{}`), ExpectPrior: []priorToolResult{{CallID: "write"}}},
		{Kind: "final", Text: "REUSED_OUTPUT", ExpectPrior: []priorToolResult{{CallID: "write"}}},
	}}, []string{"Write"})
	t.Cleanup(provider.server.Close)
	t.Cleanup(cancel)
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
	case err := <-done:
		t.Fatalf("CLI exited before receiving tool result: %v, %s", err, output.Bytes())
	}
	paths, err := filepath.Glob(filepath.Join(repo, ".yhc", "transcripts", "*.jsonl.runtime-inputs.json"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("expected a single runtime ledger: %v %v", paths, err)
	}
	path := strings.TrimSuffix(paths[0], ".runtime-inputs.json")
	s := &crashedWriteSession{
		ctx: ctx, binary: binary, root: root, repo: repo, flags: flags, provider: provider, command: command,
		id: strings.TrimSuffix(filepath.Base(path), ".jsonl"), path: path, ledger: paths[0], effect: filepath.Join(repo, "effect.txt"),
	}
	if checkLive {
		check := s.unchanged(t)
		if out, err := command("exec", "--resume", s.id, "continue").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("another writer")) {
			t.Fatalf("expected live writer to exclude readers: %v, %s", err, out)
		}
		check()
	}
	if err := writer.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("writer exited normally")
	}
	if data, err := os.ReadFile(s.effect); err != nil || string(data) != "once" {
		t.Fatalf("Write did not complete: %v, %q", err, data)
	}
	data, err := os.ReadFile(s.ledger)
	if err != nil || json.Unmarshal(data, &s.envelope) != nil || s.envelope["graph_results"] == nil {
		t.Fatalf("missing durable result references: %v", err)
	}
	// A second Write would overwrite this independently saved edit.
	if err := os.WriteFile(s.effect, []byte("external edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *crashedWriteSession) unchanged(t *testing.T) func() {
	t.Helper()
	before := make(map[string]string)
	for _, name := range []string{s.path, s.ledger, s.path + ".project-graph-checkpoint.json", s.effect} {
		before[name] = hash(t, name)
	}
	return func() {
		t.Helper()
		for name, digest := range before {
			if hash(t, name) != digest {
				t.Errorf("blocked restore changed %s", filepath.Base(name))
			}
		}
	}
}

func (s *crashedWriteSession) checkReuse(t *testing.T) {
	t.Helper()
	if count, consistent := s.provider.priorObservationSnapshot("write"); count != 2 || !consistent || s.provider.requestCount() != 3 {
		t.Fatalf("restored tool output count=%d consistent=%t requests=%d", count, consistent, s.provider.requestCount())
	}
	if data, err := os.ReadFile(s.effect); err != nil || string(data) != "external edit" {
		t.Fatalf("write was replayed: %v %q", err, data)
	}
	if _, err := os.Stat(s.path + ".project-graph-checkpoint.json"); !os.IsNotExist(err) {
		t.Fatalf("old approval still active: %v", err)
	}
	data, err := os.ReadFile(s.ledger)
	if err != nil || bytes.Contains(data, []byte("graph_results")) || bytes.Contains(data, []byte("permission_decision")) {
		t.Fatalf("unsettled decision after recovery: %v", err)
	}
}

func TestCrashAfterWriteRecoversVerifiedResults(t *testing.T) {
	for _, entry := range []string{"sessions", "plain", "exec", "exec-yes", "print", "goal", "session/load", "session/resume", "app"} {
		t.Run(entry, func(t *testing.T) {
			s := crashAfterWrite(t, entry == "exec")
			id := s.id
			run := func(cmd *exec.Cmd) {
				t.Helper()
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("resume %s: %v, %s", entry, err, out)
				}
			}
			switch entry {
			case "sessions":
				run(presentationCommand(s.ctx, s.binary, s.root, s.repo, "sessions", "resume", id))
			case "session/load", "session/resume":
				checkACPRecovery(t, s.command("serve", "acp"), entry, id, s.repo, "")
			case "plain":
				cmd := s.command("--plain", "--resume", id)
				cmd.Stdin = strings.NewReader("continue\n")
				run(cmd)
			case "print":
				run(s.command("--print", "--resume", id, "continue"))
			case "goal":
				out, err := s.command("goal", "run", "--max-continuations", "1", "--resume", id).CombinedOutput()
				if err == nil || !bytes.Contains(out, []byte("saved session has no available Goal")) {
					t.Fatalf("expected normal Goal admission after recovery: %v, %s", err, out)
				}
			case "exec":
				run(s.command("exec", "--resume", id, "continue"))
			case "exec-yes":
				run(s.command("exec", "-y", "--resume", id, "continue"))
			case "app":
				host, stop := startPresentationServer(s.ctx, t, s.binary, s.root, s.repo, s.flags...)
				defer stop()
				client := workbenchStorageClient{ctx: s.ctx, endpoint: host.URL, bearer: host.Token}
				client.continueTurn(t, id, "continue")
			}
			if entry == "sessions" || entry == "goal" || strings.HasPrefix(entry, "session/") {
				if s.provider.requestCount() != 2 {
					t.Fatal("restore alone retried the interrupted model request")
				}
				run(s.command("exec", "--resume", id, "continue"))
			}

			s.checkReuse(t)
		})
	}
}

func TestCrashAfterWriteBlocksTransportResume(t *testing.T) {
	s := crashAfterWrite(t, false)
	command, id := s.command, s.id
	// A P0 dispatch marker has no result references. Even a plausible tool
	// message next to it is insufficient to authorize automatic recovery.
	delete(s.envelope, "graph_results")
	legacy, err := json.Marshal(s.envelope)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.ledger, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	defer s.unchanged(t)()
	want := engine.ErrToolExecutionUncertain.Error()
	for _, cmd := range []*exec.Cmd{
		presentationCommand(s.ctx, s.binary, s.root, s.repo, "sessions", "resume", id),
		command("resume", id),
		command("--plain", "--resume", id),
		command("--print", "--resume", id, "continue"),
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
		checkACPRecovery(t, command("serve", "acp"), method, id, s.repo, want)
	}
	host, stop := startPresentationServer(s.ctx, t, s.binary, s.root, s.repo, s.flags...)
	defer stop()
	body, err := json.Marshal(appserver.AttachTurnRequest{Prompt: "continue", ClientTurnID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, host.URL+"/v1/durable-sessions/"+id+"/attach-turn", bytes.NewReader(body))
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
	if got := s.provider.requestCount(); got != 2 {
		t.Fatalf("model requests=%d, want initial turn and tool response only", got)
	}
}

func checkACPRecovery(t *testing.T, cmd *exec.Cmd, method, id, repo, want string) {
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
		for {
			var reply struct {
				ID     int
				Method string
				Error  json.RawMessage
			}
			if err := decoder.Decode(&reply); err != nil {
				t.Fatal(err)
			}
			if (reply.Method == "session/update" || reply.Method == "_session/status") && reply.ID == 0 {
				continue
			}
			if reply.ID != index+1 || reply.Method != "" ||
				(index == 0 || want == "") && reply.Error != nil || index == 1 && !bytes.Contains(reply.Error, []byte(want)) {
				t.Fatalf("unexpected ACP %s response %d: %s %s", method, reply.ID, reply.Method, reply.Error)
			}
			break
		}
	}
}
