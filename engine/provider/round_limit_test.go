package provider

import (
	"net"
	"net/url"
	"testing"

	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/cloudwego/eino/schema"
)

func TestTrailingRoundLimitGuards(t *testing.T) {
	address := func(host string) string {
		u := url.URL{Scheme: "http", Host: net.JoinHostPort(host, "9876"), Path: "/v1"}
		return u.String()
	}
	endpoint := address(net.IPv6loopback.String())
	remote := address("example.invalid")
	const model = "local"
	r := &routeRegistry{}
	p := &preparedRoute{published: &publishedRoute{provider: ProviderAgenticQwen, identity: RouteIdentity{Endpoint: endpoint}}, apiModel: model}
	t.Setenv("YHC_LOCAL_TRAILING_SYSTEM", endpoint+"#"+model)
	initial := schema.SystemMessage("base")
	full, limit := promptctx.AppendRoundLimit(initial)
	ctx := limit.Bind(t.Context())
	call := schema.AssistantMessage("", []schema.ToolCall{{ID: "a"}, {ID: "b"}})
	a, b := schema.ToolMessage("one", "a"), schema.ToolMessage("two", "b")
	good := []*schema.Message{full, schema.UserMessage("task"), call, a, b}
	sent, _ := r.prepareTransport(ctx, p, nil, good, "generate")
	if len(sent) != 6 || sent[0].Content != "base" || sent[0] == full || sent[2] != call || sent[3] != a || sent[4] != b || sent[5].Role != schema.System || full.Content != "base\n\n"+sent[5].Content || good[0] != full {
		t.Fatalf("incorrect parallel tool projection, len=%d", len(sent))
	}
	if got, _ := r.prepareTransport(t.Context(), p, nil, good, "stream"); len(got) != len(good) {
		t.Fatal("unbound input was changed")
	}
	t.Run("injected environment", func(t *testing.T) {
		env := map[string]string{"EINO_AGENT_LOCAL_TRAILING_SYSTEM": endpoint + "#" + model}
		registry := &routeRegistry{resolution: ResolveInput{Getenv: func(key string) string { return env[key] }}}
		if got, _ := registry.prepareTransport(ctx, p, nil, good, "stream"); len(got) != len(sent) {
			t.Fatal("legacy selection was ignored")
		}
		env["YHC_LOCAL_TRAILING_SYSTEM"] = endpoint + "#another"
		if got, _ := registry.prepareTransport(ctx, p, nil, good, "stream"); len(got) != len(good) {
			t.Fatal("canonical selection did not override legacy")
		}
	})
	duplicate := schema.AssistantMessage("", []schema.ToolCall{{ID: "a"}, {ID: "a"}})
	for name, messages := range map[string][]*schema.Message{
		"additional instructions": {schema.SystemMessage(full.Content + "\nextra"), call, a, b},
		"incomplete":              {full, call, a},
		"no results":              {full, call},
		"duplicate":               {full, duplicate, a, a},
		"out of order":            {full, call, b, a},
		"empty id":                {full, schema.AssistantMessage("", []schema.ToolCall{{}}), schema.ToolMessage("data", "")},
		"unrelated":               {full, schema.UserMessage("hello"), a},
		"missing call":            {full, nil, a},
		"later user":              {full, call, a, b, schema.UserMessage("continue")},
	} {
		if got, _ := r.prepareTransport(ctx, p, nil, messages, "stream"); len(got) != len(messages) || got[0] != messages[0] {
			t.Errorf("changed %s", name)
		}
	}
	for _, tc := range []struct {
		provider           Provider
		endpoint, selector string
	}{
		{ProviderAgenticDeepSeek, endpoint, endpoint},
		{ProviderAgenticQwen, remote, remote},
		{ProviderAgenticQwen, endpoint, address("127.0.0.1")},
	} {
		t.Setenv("YHC_LOCAL_TRAILING_SYSTEM", tc.selector+"#"+model)
		p.published.provider = tc.provider
		p.published.identity.Endpoint = tc.endpoint
		if got, _ := r.prepareTransport(ctx, p, nil, good, "stream"); len(got) != len(good) || got[0] != full {
			t.Errorf("changed route %s %s", tc.provider, tc.endpoint)
		}
	}
}
