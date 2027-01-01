package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/execution"
)

func TestProviderRetryStatusAndDeadline(t *testing.T) {
	t.Setenv("CLAUDE_CODE_MAX_RETRIES", "1")
	t.Setenv("CLAUDE_CODE_UNATTENDED_RETRY", "")
	for _, provider := range []Provider{ProviderAgenticQwen, ProviderAgenticDeepSeek, ProviderAgenticGLM, ProviderAgenticKimi, ProviderAgenticOpenAI, ProviderAgenticClaude} {
		for _, status := range []int{403, 429} {
			t.Run(fmt.Sprintf("%s/%d", provider, status), func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", "60")
					w.WriteHeader(status)
					_, _ = fmt.Fprint(w, `{"error":{"message":"rate_limit_error overloaded_error","type":"rate_limit_error"}}`)
				}))
				defer server.Close()
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				client, err := newAgenticModel(ctx, Config{Provider: provider, APIKey: t.Name(), BaseURL: server.URL})
				if err != nil {
					t.Fatal(err)
				}
				chat := wrapAgenticModel(client)
				messages := []*schema.Message{schema.UserMessage("check")}
				check := func(err error, wantCalls int32) {
					t.Helper()
					want := execution.ModelFailureAuthorization
					if status == 429 {
						want = execution.ModelFailureRateLimited
						if err == nil || !strings.Contains(err.Error(), "HTTP 429") || !strings.Contains(err.Error(), "retry") {
							t.Errorf("missing rate-limit diagnostic: %v", err)
						}
					}
					if got := execution.ClassifyModelFailure(err); got != want || calls.Load() != wantCalls {
						t.Errorf("got %s (%v), %d calls, want %s and %d calls", got, err, calls.Load(), want, wantCalls)
					}
				}
				_, err = execution.CallModelWithRetry(ctx, execution.RetryConfig{BaseDelay: time.Millisecond}, func(ctx context.Context, _ int) (*execution.CallModelResult, error) {
					_, err := chat.Generate(ctx, messages)
					return nil, err
				}, func(execution.RetryWaitInfo) { t.Error("unexpected wait") })
				check(err, 1)
				_, err = execution.SideQueryWithRetry(ctx, chat, execution.SideQueryOptions{Messages: messages}, &execution.SideQueryRetryConfig{MaxRetries: 1, BaseDelay: time.Millisecond})
				check(err, 2)
			})
		}
	}
}
