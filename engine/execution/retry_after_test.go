package execution

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	openaisdk "github.com/meguminnnnnnnnn/go-openai"

	"github.com/abietic/yhc/engine/internal/providerdiag"
)

func TestRateLimitWaitAndStop(t *testing.T) {
	t.Setenv("CLAUDE_CODE_MAX_RETRIES", "1")
	t.Setenv("CLAUDE_CODE_UNATTENDED_RETRY", "")
	for _, tc := range []struct {
		name                      string
		minimum, deadline, budget time.Duration
		cancel, ambiguous         bool
		wantDelay                 time.Duration
		wantClass                 ModelFailureClass
	}{
		{name: "honor server minimum", minimum: 2 * time.Second, wantDelay: 2 * time.Second},
		{name: "deadline equal to server minimum", minimum: 2 * time.Second, deadline: 2 * time.Second, wantClass: ModelFailureRateLimited},
		{name: "deadline shorter than local backoff", deadline: time.Millisecond, wantClass: ModelFailureRateLimited},
		{name: "shared deadline", minimum: 2 * time.Second, budget: time.Second, wantClass: ModelFailureRateLimited},
		{name: "beyond normal wait limit", minimum: time.Hour, wantClass: ModelFailureRateLimited},
		{name: "cancel wait", minimum: 2 * time.Second, cancel: true, wantDelay: 2 * time.Second, wantClass: ModelFailureCancelled},
		{name: "unknown usage", minimum: 2 * time.Second, ambiguous: true, wantClass: ModelFailureUsageAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.deadline != 0 {
					var stop context.CancelFunc
					ctx, stop = context.WithTimeout(ctx, tc.deadline)
					defer stop()
				}
				cfg := RetryConfig{}
				if tc.budget != 0 {
					cfg.Budget = NewModelAttemptBudget(2, tc.budget)
				}
				cause := &retryStatusError{status: 429}
				calls := 0
				var wait time.Duration
				start := time.Now()
				_, err := CallModelWithRetry(ctx, cfg, func(ctx context.Context, attempt int) (*CallModelResult, error) {
					calls++
					if attempt != 0 {
						return &CallModelResult{}, nil
					}
					rejection := providerdiag.RetryAfter(tc.minimum).Wrap(cause)
					if tc.ambiguous {
						return nil, &ProviderUsageTerminalError{Err: rejection}
					}
					return nil, rejection
				}, func(info RetryWaitInfo) {
					if !info.Is429 || info.Is529 {
						t.Fatalf("wrong wait class: %+v", info)
					}
					wait = info.Delay
					if tc.cancel {
						cancel()
					}
				})
				if wait != tc.wantDelay {
					t.Fatalf("advertised wait = %v, want %v", wait, tc.wantDelay)
				}
				if tc.wantClass == "" {
					if err != nil || calls != 2 || time.Since(start) != tc.wantDelay {
						t.Fatalf("calls=%d elapsed=%v err=%v", calls, time.Since(start), err)
					}
					return
				}
				if got := ClassifyModelFailure(err); got != tc.wantClass || calls != 1 || time.Since(start) != 0 {
					t.Fatalf("calls=%d elapsed=%v failure=%s, want %s", calls, time.Since(start), got, tc.wantClass)
				}
				if !tc.cancel && !errors.Is(err, cause) {
					t.Fatalf("lost rejection: %v", err)
				}
			})
		})
	}
}

func TestStructuredStatusOverridesProviderText(t *testing.T) {
	for _, tc := range []struct {
		status int
		class  ModelFailureClass
	}{
		{401, ModelFailureAuthentication},
		{403, ModelFailureAuthorization},
		{429, ModelFailureRateLimited},
		{529, ModelFailureOverloaded},
	} {
		err := &openaisdk.RequestError{HTTPStatusCode: tc.status, Err: errors.New("overloaded_error rate_limit_error invalid API key")}
		if got := ClassifyModelFailure(err); got != tc.class || IsOverloadedError(err) != (tc.status == 529) || IsRateLimitError(err) != (tc.status == 429) {
			t.Errorf("status=%d: got %v, want %v", tc.status, got, tc.class)
		}
	}
}

func TestRateLimitExhaustedCallsSkipWait(t *testing.T) {
	t.Setenv("CLAUDE_CODE_MAX_RETRIES", "2")
	synctest.Test(t, func(t *testing.T) {
		budget := NewModelAttemptBudget(2, time.Minute)
		waits := 0
		start := time.Now()
		_, err := CallModelWithRetry(t.Context(), RetryConfig{Budget: budget}, func(ctx context.Context, _ int) (*CallModelResult, error) {
			if err := budget.ReserveProviderCall(ctx); err != nil {
				return nil, err
			}
			return nil, providerdiag.RetryAfter(20 * time.Second).Wrap(&retryStatusError{status: 429})
		}, func(RetryWaitInfo) { waits++ })
		if !errors.Is(err, ErrProviderCallBudgetExhausted) || budget.ProviderCalls() != 2 || waits != 1 || time.Since(start) != 20*time.Second {
			t.Fatalf("err=%v calls=%d waits=%d elapsed=%v", err, budget.ProviderCalls(), waits, time.Since(start))
		}
	})
}
