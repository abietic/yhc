package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	engineconfig "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/internal/providerorigin"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestOpenCodeGoRouting(t *testing.T) {
	for _, tc := range []struct{ provider, selector, want string }{
		{"opencode-go", "", "deepseek-v4.1-flash"},
		{"opencode-go", "default", "deepseek-v4.1-flash"},
		{"opencode-go", "kimi-k3", "kimi-k3"},
		{"opencode-go", "deepseek-v4-pro", "deepseek-v4-pro"},
		{"", "opencode-go:kimi-k3", "kimi-k3"},
		{"", "opencode-go/glm-5.3", "glm-5.3"},
		{"", "opencode-go/vendor/model-v2", "vendor/model-v2"},
	} {
		t.Run(tc.provider+"-"+tc.selector, func(t *testing.T) {
			cfg, err := ResolveConfig(ResolveInput{
				Explicit: Config{Provider: Provider(tc.provider), Model: tc.selector},
				Getenv: getenvMap(map[string]string{
					"OPENAI_API_KEY": "other", "KIMI_API_KEY": "other", "DEEPSEEK_API_KEY": "other",
					"OPENAI_BASE_URL": "https://other.invalid", "OPENCODE_GO_API_KEY": "go-test", "OPENCODE_API_KEY": "console-test",
				}), CredentialLookup: credStore(nil),
			})
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Provider != "agenticopencodego" || cfg.Model != tc.want || cfg.BaseURL != "https://opencode.ai/inference/go/openai/v1" || cfg.APIKey != "go-test" {
				t.Fatal("wrong provider, wire model, endpoint or credential")
			}
		})
	}
	for _, c := range []Config{
		{Model: "opencode-go/"},
		{Provider: "openai", Model: "opencode-go/kimi-k3"},
		{Provider: "opencode-go", Model: "kimi:kimi-k3"},
	} {
		if _, err := ResolveConfig(ResolveInput{Explicit: c, Getenv: getenvMap(map[string]string{"PROV_API_KEY": "test"})}); err == nil {
			t.Fatal("empty or conflicting selector accepted")
		}
	}
	_, err := ResolveConfig(ResolveInput{
		Explicit: Config{Provider: "opencode-go", Model: "kimi-k3"},
		Getenv:   getenvMap(map[string]string{"KIMI_API_KEY": "other", "OPENAI_API_KEY": "other"}), CredentialLookup: credStore(nil),
	})
	if err == nil || !strings.Contains(err.Error(), "OPENCODE_GO_API_KEY") {
		t.Fatal("expected missing OpenCode Go credential diagnostic")
	}
}

func TestOpenCodeGoDesktopBinding(t *testing.T) {
	env := map[string]string{desktopProviderFallbackEnv: "opencode-go", desktopModelFallbackEnv: "kimi-k3", desktopCredentialEnv: desktopVaultSecret}
	input := ResolveInput{Getenv: getenvMap(env), CredentialLookup: credStore(nil)}
	cfg, err := ResolveConfig(input)
	if err != nil || cfg.Provider != "agenticopencodego" || cfg.Model != "kimi-k3" || cfg.APIKey != desktopVaultSecret {
		t.Fatal("desktop route unavailable", err)
	}
	env[desktopModelFallbackEnv] = "default"
	cfg, err = ResolveConfig(input)
	if err != nil || cfg.Provider != "agenticopencodego" || cfg.Model != "deepseek-v4.1-flash" || cfg.APIKey != desktopVaultSecret {
		t.Fatal("desktop Go default unavailable", err)
	}
	input.Explicit = Config{Provider: "opencode-go", BaseURL: "https://opencode.ai/inference/openai/v1"}
	if _, err = ResolveConfig(input); err == nil {
		t.Fatal("vault key escaped Go path")
	}
}

func TestOpenCodeGoResponses(t *testing.T) {
	const base = "/inference/go/openai/v1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer go-test" {
			t.Error("wrong authorization")
		}
		if r.Method == "GET" && r.URL.Path == base+"/models" {
			_, _ = io.WriteString(w, `{"data":[]}`)
			return
		}
		if r.Method != "POST" || r.URL.Path != base+"/responses" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Opencode-Session") == "" || r.UserAgent() != "yhc" {
			t.Error("missing Go session or client identification")
		}
		var payload struct {
			Model  string
			Input  json.RawMessage
			Stream bool
			Tools  []struct{ Name string }
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		if len(payload.Tools) != 1 || payload.Tools[0].Name != "status" {
			t.Error("missing function tool")
		}
		if payload.Stream {
			if payload.Model != "deepseek-v4-pro" {
				t.Error("stream model", payload.Model)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", strings.ReplaceAll(responsesSDKFixture, "gpt-4o", payload.Model))
			return
		}
		if !strings.Contains(string(payload.Input), "data:image/png;base64,") {
			t.Error("image missing from gateway request")
		}
		if payload.Model != "deepseek-v4.1-flash" {
			t.Error("generate model", payload.Model)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"deepseek-v4.1-flash","output":[{"type":"function_call","id":"fc_1","call_id":"call_1","name":"status","arguments":"{}","status":"completed"}]}`)
	}))
	defer srv.Close()
	rt, err := NewRuntime(t.Context(), RuntimeOptions{Preflight: true, Resolution: ResolveInput{
		Explicit: Config{Provider: "opencode-go"}, Getenv: getenvMap(map[string]string{"OPENCODE_API_KEY": "go-test", "OPENCODE_GO_BASE_URL": srv.URL + base}),
		CredentialLookup: credStore(nil),
	}})
	if err != nil {
		t.Fatal(err)
	}
	client, err := rt.ChatModel.(model.ToolCallingChatModel).WithTools([]*schema.ToolInfo{{Name: "status", Desc: "get status", ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{})}})
	if err != nil {
		t.Fatal(err)
	}
	input := []*schema.Message{schema.UserMessage("status")}
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	image := &schema.Message{Role: schema.User, UserInputMultiContent: []schema.MessageInputPart{{
		Type: schema.ChatMessagePartTypeImageURL, Image: &schema.MessageInputImage{MessagePartCommon: schema.MessagePartCommon{MIMEType: "image/png", Base64Data: &png}, Detail: "auto"},
	}}}
	out, err := client.Generate(t.Context(), append(input, image))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.ToolCalls) != 1 || out.ToolCalls[0].Function.Name != "status" || out.ToolCalls[0].ID != "call_1" {
		t.Fatalf("tool call = %+v", out.ToolCalls)
	}
	stream, err := client.Stream(t.Context(), input, model.WithModel("deepseek-v4-pro"))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if chunk.ResponseMeta != nil && chunk.ResponseMeta.Usage != nil && chunk.ResponseMeta.Usage.TotalTokens == 10 {
			return
		}
	}
	t.Fatal("stream had no final usage")
}

func TestOpenCodeGoSameIDFallback(t *testing.T) {
	for _, tc := range []struct{ main, fallback string }{
		{"opencode-go", "kimi"},
		{"kimi", "opencode-go"},
	} {
		t.Run(tc.main, func(t *testing.T) {
			env := map[string]string{"OPENCODE_GO_API_KEY": "gateway", "KIMI_API_KEY": "direct"}
			rt, err := NewConfiguredRuntime(t.Context(), ConfiguredRuntimeOptions{
				Sources:             &engineconfig.ConfigSources{User: &engineconfig.Config{}, Project: &engineconfig.Config{}},
				Resolution:          ResolveInput{Explicit: Config{Provider: Provider(tc.main), Model: "kimi-k3"}, Getenv: getenvMap(env), CredentialLookup: credStore(nil)},
				LegacyFallbackModel: tc.fallback + ":kimi-k3",
			})
			if err != nil {
				t.Fatal(err)
			}
			want, err := NormalizeProvider(Provider(tc.fallback))
			if err != nil {
				t.Fatal(err)
			}
			inv := rt.InventorySnapshot()
			if len(inv.Entries) != 2 || inv.Entries[0].Selector == inv.Entries[1].Selector {
				t.Fatal("same-ID routes lost provider qualification")
			}
			for _, row := range inv.Entries {
				prepared, err := rt.PrepareModel(t.Context(), row.Selector)
				if err != nil || string(prepared.Provider) != row.Provider || prepared.Model != "kimi-k3" {
					t.Fatal("selector reached wrong account", row.Selector, err)
				}
			}
			fallback, err := rt.PrepareModel(t.Context(), "legacy.fallback")
			if err != nil || fallback.Provider != want {
				t.Fatal("fallback re-selected main provider", err)
			}
		})
	}
}

func TestOpenCodeGoPrivateContinuationRequiresExactProvider(t *testing.T) {
	for _, target := range []Provider{ProviderAgenticOpenCodeGo, ProviderAgenticOpenAI} {
		t.Run(string(target), func(t *testing.T) {
			capture := &originCaptureAgenticModel{}
			rt, err := NewRuntime(t.Context(), RuntimeOptions{
				Resolution: ResolveInput{
					Explicit: Config{Provider: target, Model: "shared-route"},
					Getenv:   getenvMap(nil), CredentialLookup: credStore(map[string]string{providerCredentialID(target): "test-only"}),
					CredentialOriginLookup: func(string) (string, string, bool, error) { return "test-only", "test-record/r1", true, nil },
				},
				factory: func(context.Context, Config) (model.BaseChatModel, error) { return wrapAgenticModel(capture), nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, source := range []Provider{ProviderAgenticOpenCodeGo, ProviderAgenticOpenAI} {
				origin := runtimeOriginForTest(t, rt)
				origin.Provider = string(source)
				ctx := providerorigin.WithBindingResolver(t.Context(), fixedOriginResolver{resolution: providerorigin.BindingResolution{State: providerorigin.BindingVerified, Origin: origin}})
				_, err = rt.ChatModel.Generate(ctx, []*schema.Message{{Role: schema.Assistant, Content: "public", ReasoningContent: "private"}})
				if err != nil {
					t.Fatal(err)
				}
				assertCapturedPrivateReasoning(t, capture.lastInput(), source == target)
			}
			if !hasOriginDiagnostic(rt.ReasoningOriginDiagnostics(), "generate", providerorigin.ReasonProviderMismatch) {
				t.Fatal("cross-provider continuation not rejected")
			}
		})
	}
}

func TestOpenCodeGoSessionHeaders(t *testing.T) {
	headers := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case headers <- r.Header.Clone():
		default:
			t.Error("duplicate model request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", responsesSDKFixture)
	}))
	defer srv.Close()
	client := func(provider Provider) model.BaseChatModel {
		t.Helper()
		rt, err := NewRuntime(t.Context(), RuntimeOptions{Resolution: ResolveInput{
			Explicit: Config{Provider: provider, BaseURL: srv.URL, APIKey: "test-only"},
			Getenv:   getenvMap(nil), CredentialLookup: credStore(nil),
		}})
		if err != nil {
			t.Fatal(err)
		}
		return rt.ChatModel
	}
	call := func(m model.BaseChatModel, session string) http.Header {
		t.Helper()
		result, err := execution.CallModel(t.Context(), m, []*schema.Message{schema.UserMessage("hi")}, nil, nil, execution.CallModelOptions{SessionID: session})
		if err != nil {
			t.Fatal(err)
		}
		defer result.StreamReader.Close()
		if _, err = result.StreamReader.Recv(); err != nil {
			t.Fatal(err)
		}
		return <-headers
	}

	goClient := client(ProviderAgenticOpenCodeGo)
	session := func(m model.BaseChatModel, id string) string {
		t.Helper()
		h := call(m, id)
		values := h.Values("X-Opencode-Session")
		if h.Get("User-Agent") != "yhc" || len(values) != 1 || values[0] == "" || strings.Contains(values[0], "private") {
			t.Fatalf("invalid Go session headers, agent %q, sessions %d", h.Get("User-Agent"), len(values))
		}
		return values[0]
	}
	first := session(goClient, "private-A")
	if first == session(goClient, "private-B") || first != session(goClient, "private-A") ||
		first != session(client(ProviderAgenticOpenCodeGo), "private-A") {
		t.Fatal("Go session must follow the conversation across switches and restarts")
	}
	if id := session(goClient, ""); id == first || id != session(goClient, "") || id == session(client(ProviderAgenticOpenCodeGo), "") {
		t.Fatal("standalone fallback must be local to a single client")
	}
	if h := call(client(ProviderAgenticOpenAI), "private-A"); h.Get("X-Opencode-Session") != "" || h.Get("User-Agent") == "yhc" {
		t.Fatal("Go headers leaked to direct OpenAI")
	}
}

func TestOpenCodeGoDeclinesRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Error("followed redirect with Go request")
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	resp, err := newOpenCodeGoHTTPClient().Post(srv.URL+"/responses", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatal("lost redirect status", resp.StatusCode)
	}
}
