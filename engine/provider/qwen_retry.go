package provider

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/cloudwego/eino-ext/components/model/agenticqwen"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/internal/providerdiag"
)

// The Qwen SDK exposes the HTTP status but drops response headers when
// decoding errors. Capture only the retry minimum, scoped to one SDK call.
// The SDK still owns the response body, error decoding and cancellation.
type qwenModel struct{ *agenticqwen.Model }

type retryAfterKey struct{}

type retryAfterTransport struct{}

func (retryAfterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if delay, ok := req.Context().Value(retryAfterKey{}).(*atomic.Int64); ok {
		delay.Store(int64(providerdiag.ResponseRetryAfter(resp)))
	}
	return resp, err
}

func (m *qwenModel) Generate(ctx context.Context, in []*schema.AgenticMessage, opts ...model.Option) (*schema.AgenticMessage, error) {
	var delay atomic.Int64
	out, err := m.Model.Generate(context.WithValue(ctx, retryAfterKey{}, &delay), in, opts...)
	return out, providerdiag.RetryAfter(delay.Load()).Wrap(err)
}

func (m *qwenModel) Stream(ctx context.Context, in []*schema.AgenticMessage, opts ...model.Option) (*schema.StreamReader[*schema.AgenticMessage], error) {
	var delay atomic.Int64
	out, err := m.Model.Stream(context.WithValue(ctx, retryAfterKey{}, &delay), in, opts...)
	return out, providerdiag.RetryAfter(delay.Load()).Wrap(err)
}
