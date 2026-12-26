package provider

import (
	"context"
	"net/netip"
	"net/url"

	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/internal/identity"
	"github.com/cloudwego/eino/schema"
)

// Match the actual transport after fallback. Never assume a remote template
// accepts a system message following tool results.
func (r *routeRegistry) localRoundMessages(ctx context.Context, prepared *preparedRoute, input []*schema.Message) []*schema.Message {
	if prepared.apiModel == "" {
		return input
	}
	switch prepared.published.provider {
	case ProviderAgenticQwen, ProviderAgenticGLM:
		// Chat adapters verified to preserve system messages in place.
	default:
		return input
	}
	pair := identity.RuntimeEnvLocalTrailingSystem.Pair()
	var selector string
	if getenv := r.resolution.Getenv; getenv != nil {
		selector = getenv(pair.Canonical)
		// The injected string getter represents an absent value as "".
		if selector == "" {
			selector = getenv(pair.Legacy)
		}
	} else {
		selector, _, _ = identity.LookupEnv(pair)
	}
	endpoint := prepared.published.identity.Endpoint
	if selector == "" || selector != endpoint+"#"+prepared.apiModel {
		return input
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return input
	}
	addr, err := netip.ParseAddr(u.Hostname())
	if err != nil || !addr.IsLoopback() {
		return input
	}
	return promptctx.WithTrailingRoundLimit(ctx, input)
}
