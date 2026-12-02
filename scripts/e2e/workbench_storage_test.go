package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/abietic/yhc/server/appserver"
)

// Use the same host binary for CLI seeding and every new workbench process.
// Each host is stopped and reaped before its private projection is removed.
func TestWorkbenchSQLiteRestartAndContinuation(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("SQLite example requires Python 3")
	}
	s, _, files := loadFixture(t, "permission-rejection")
	root, repo := scenarioRepo(t, files)
	binary := e2eBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	upstream := newProvider(t, providerScript{SchemaVersion: 1, Steps: []providerStep{
		{Kind: "final", Text: "default answer"},
		{Kind: "final", Text: "stored answer"},
		{Kind: "final", Text: "desktop answer", checkInput: workbenchConversation("stored prompt", "stored answer", "desktop prompt")},
		{Kind: "final", Text: "web answer", checkInput: workbenchConversation("stored prompt", "stored answer", "desktop prompt", "desktop answer", "web prompt")},
	}}, s.Tools)
	defer upstream.server.Close()
	seed := func(prompt, answer string) string {
		t.Helper()
		s.Prompt = prompt
		saved, err := runInvocation(ctx, t, binary, root, repo, s, upstream.server.URL)
		if err != nil || saved.SessionID == "" || saved.Output != answer {
			t.Fatalf("CLI failed to seed expected conversation: %v", err)
		}
		return saved.SessionID
	}
	defaultID := seed("default prompt", "default answer")
	pkg, err := filepath.Abs("../../examples/plugins/sqlite-session")
	if err != nil {
		t.Fatal(err)
	}
	runPluginCommand(t, root, repo, binary, "install", pkg)
	runPluginCommand(t, root, repo, binary, "select", "persistence", "package.sqlite-session.persistence")
	id := seed("stored prompt", "stored answer")
	dir := durableTranscriptDir(t, root, id)
	if filepath.Base(dir) != "sqlite-session" || filepath.Base(filepath.Dir(dir)) != ".yhc-storage" {
		t.Fatal("seeded session is outside the test plugin's projection")
	}
	removeProjection := func() {
		t.Helper()
		if _, err := os.Stat(filepath.Join(dir, ".yhc-session-store.sqlite3")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(dir, id+".jsonl")); err != nil {
			t.Fatal(err)
		}
	}
	withHost := func(run func(presentationBootstrap)) {
		t.Helper()
		host, stop := startPresentationServer(ctx, t, binary, root, repo,
			"--provider", "openai", "--model", "gpt-4o", "--api-key", "fixture",
			"--base-url", upstream.server.URL, "--tools", strings.Join(s.Tools, ","))
		defer stop()
		run(host)
	}

	withHost(func(host presentationBootstrap) {
		web := pairStorageWebClient(ctx, t, host)
		web.checkHistory(t, id, "stored prompt", "stored answer")
	})
	withHost(func(host presentationBootstrap) {
		desktop := workbenchStorageClient{ctx: ctx, endpoint: host.URL, bearer: host.Token}
		desktop.checkHistory(t, id, "stored prompt", "stored answer")
		desktop.continueTurn(t, id, "desktop prompt")
	})
	removeProjection()
	withHost(func(host presentationBootstrap) {
		web := pairStorageWebClient(ctx, t, host)
		web.checkHistory(t, id, "stored prompt", "stored answer", "desktop prompt", "desktop answer")
		web.continueTurn(t, id, "web prompt")
	})
	removeProjection()
	withHost(func(host presentationBootstrap) {
		desktop := workbenchStorageClient{ctx: ctx, endpoint: host.URL, bearer: host.Token}
		desktop.checkHistory(t, id, "stored prompt", "stored answer", "desktop prompt", "desktop answer", "web prompt", "web answer")
	})
	runPluginCommand(t, root, repo, binary, "select", "persistence", "yhc.jsonl")
	withHost(func(host presentationBootstrap) {
		web := pairStorageWebClient(ctx, t, host)
		web.checkHistory(t, defaultID, "default prompt", "default answer")
	})
	if calls := upstream.requestCount(); calls != 4 {
		t.Fatalf("model calls = %d, want two seeds and two continuations", calls)
	}
}

// Verify the conversation actually sent to the model. An audit transcript
// can look complete even if a resumed turn only submits the newest prompt.
func workbenchConversation(want ...string) func(json.RawMessage) bool {
	return func(input json.RawMessage) bool {
		var messages []struct {
			Role    string
			Content json.RawMessage
		}
		if json.Unmarshal(input, &messages) != nil || bytes.Contains(input, []byte("default answer")) {
			return false
		}
		i := 0
		for _, message := range messages {
			role := "user"
			if i%2 != 0 {
				role = "assistant"
			}
			if i < len(want) && message.Role == role && bytes.Contains(message.Content, []byte(want[i])) {
				i++
			}
		}
		return i == len(want)
	}
}

type workbenchStorageClient struct {
	ctx      context.Context
	endpoint string
	bearer   string
	cookie   *http.Cookie
	csrf     string
}

func pairStorageWebClient(ctx context.Context, t *testing.T, host presentationBootstrap) workbenchStorageClient {
	t.Helper()
	client := workbenchStorageClient{ctx: ctx, endpoint: host.URL}
	launch, err := url.Parse(host.WebURL)
	if err != nil || !strings.HasPrefix(launch.Fragment, "pair=") {
		t.Fatal("app-server did not issue a Web pairing URL")
	}
	var session appserver.BrowserSessionResponse
	cookies := client.call(t, http.MethodPost, "/v1/auth/browser-session",
		appserver.BrowserPairRequest{PairingToken: strings.TrimPrefix(launch.Fragment, "pair=")}, &session)
	if len(cookies) != 1 || session.CSRFToken == "" {
		t.Fatal("pairing did not issue a cookie and CSRF token")
	}
	client.cookie, client.csrf = cookies[0], session.CSRFToken
	return client
}

func (c workbenchStorageClient) call(t *testing.T, method, path string, input, output any) []*http.Cookie {
	t.Helper()
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(c.ctx, method, c.endpoint+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	} else {
		req.Header.Set("Origin", c.endpoint)
		if c.cookie != nil {
			req.AddCookie(c.cookie)
			req.Header.Set("X-YHC-CSRF", c.csrf)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		var failure appserver.ErrorEnvelope
		_ = json.NewDecoder(res.Body).Decode(&failure)
		t.Fatalf("%s %s: HTTP %d (%s)", method, req.URL.Path, res.StatusCode, failure.Error.Code)
	}
	if err := json.NewDecoder(res.Body).Decode(output); err != nil {
		t.Fatal(err)
	}
	return res.Cookies()
}

// Each fresh process must discover just the selected store. A page size of one
// forces the client to follow opaque cursors to recover the exact older turns.
func (c workbenchStorageClient) checkHistory(t *testing.T, id string, conversation ...string) {
	t.Helper()
	var list appserver.DurableSessionListResponse
	c.call(t, http.MethodGet, "/v1/durable-sessions", nil, &list)
	if len(list.Sessions) != 1 || list.HasMore || list.Sessions[0].ID != id || !list.Sessions[0].Resumable {
		t.Fatalf("expected the selected store to expose exactly the resumable session %s", id)
	}
	cursor := ""
	for i := len(conversation) - 1; i >= 0; i-- {
		var page appserver.TranscriptPageResponse
		c.call(t, http.MethodGet, "/v1/durable-sessions/"+id+"/transcript?limit=1&cursor="+url.QueryEscape(cursor), nil, &page)
		role := "user"
		if i%2 != 0 {
			role = "assistant"
		}
		if len(page.Messages) != 1 || page.Messages[0].Role != role || page.Messages[0].Content != conversation[i] {
			t.Fatalf("unexpected message at conversation offset %d (page count %d)", i, len(page.Messages))
		}
		if page.HasMore != (i > 0) || (page.NextCursor != "") != page.HasMore {
			t.Fatalf("unexpected continuation at conversation offset %d", i)
		}
		cursor = page.NextCursor
	}
}

func (c workbenchStorageClient) continueTurn(t *testing.T, id, prompt string) {
	t.Helper()
	input := appserver.AttachTurnRequest{Prompt: prompt, ClientTurnID: uuid.NewString()}
	var attached appserver.AttachTurnResponse
	c.call(t, http.MethodPost, "/v1/durable-sessions/"+id+"/attach-turn", input, &attached)
	if attached.Status != "turn_accepted" || attached.TurnID == "" || attached.Session.ID != id || attached.ClientTurnID != input.ClientTurnID {
		t.Fatal("app-server did not accept the continuation for this session")
	}
	for {
		var live appserver.SessionSummary
		c.call(t, http.MethodGet, "/v1/sessions/"+id, nil, &live)
		switch live.Status {
		case "idle":
			return
		case "running":
			select {
			case <-c.ctx.Done():
				t.Fatal(c.ctx.Err())
			case <-time.After(25 * time.Millisecond):
			}
		default:
			t.Fatalf("continuation finished with session status %q", live.Status)
		}
	}
}
