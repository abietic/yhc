package execution

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultMaxRetries is the default number of retry attempts for transient errors.
	// Mirrors withRetry.ts DEFAULT_MAX_RETRIES.
	DefaultMaxRetries = 10

	// BaseDelayMS is the initial backoff delay in milliseconds.
	// Mirrors withRetry.ts BASE_DELAY_MS.
	BaseDelayMS = 500

	// Max529Retries is the maximum consecutive 529 errors before triggering model fallback.
	// Mirrors withRetry.ts MAX_529_RETRIES.
	Max529Retries = 3

	// PersistentMaxBackoffMS is the maximum backoff for persistent retry mode (5 minutes).
	PersistentMaxBackoffMS = 5 * 60 * 1000

	// PersistentResetCapMS is the total retry duration cap for persistent mode (6 hours).
	PersistentResetCapMS = 6 * 60 * 60 * 1000
)

// RetryConfig configures the retry wrapper behavior.
// Mirrors withRetry.ts RetryOptions.
type RetryConfig struct {
	MaxRetries    int
	Model         string
	FallbackModel string
	QuerySource   string
	BaseDelay     time.Duration // Override base delay (for testing); 0 uses BaseDelayMS.
}

// RetryWaitInfo describes a retry wait event for callers to surface to the user.
type RetryWaitInfo struct {
	Error   error
	Attempt int
	Delay   time.Duration
	Is529   bool
	Is429   bool
}

// CallModelWithRetry wraps a model call with exponential backoff retry logic.
// On consecutive 529 overloaded errors exceeding Max529Retries, it returns
// FallbackTriggeredError (which the query loop already handles).
// Mirrors withRetry.ts:withRetry generator.
func CallModelWithRetry(
	ctx context.Context,
	config RetryConfig,
	operation func(ctx context.Context, attempt int) (*CallModelResult, error),
	onRetryWait func(info RetryWaitInfo),
) (*CallModelResult, error) {
	maxRetries := config.MaxRetries
	if maxRetries <= 0 {
		maxRetries = DefaultMaxRetries
	}
	if envMax := os.Getenv("CLAUDE_CODE_MAX_RETRIES"); envMax != "" {
		if n, err := strconv.Atoi(envMax); err == nil && n >= 0 {
			maxRetries = n
		}
	}

	persistent := isPersistentRetryEnabled()
	consecutive529 := 0
	totalElapsed := time.Duration(0)

	for attempt := 0; ; attempt++ {
		result, err := operation(ctx, attempt)
		if err == nil {
			return result, nil
		}
		if IsProviderUsageTerminalError(err) {
			return nil, err
		}

		// Context cancelled — abort immediately
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// Classify the error
		overloaded := IsOverloadedError(err)
		rateLimit := IsRateLimitError(err)
		transient := overloaded || rateLimit

		if !transient {
			// Non-transient errors are not retried
			return nil, err
		}

		// Track consecutive 529s
		if overloaded {
			consecutive529++
			// After Max529Retries consecutive 529s, trigger model fallback
			if consecutive529 >= Max529Retries && config.FallbackModel != "" {
				return nil, &FallbackTriggeredError{
					OriginalModel: config.Model,
					FallbackModel: config.FallbackModel,
				}
			}
		} else {
			// 429 resets the consecutive 529 counter
			consecutive529 = 0
		}

		// Check retry budget
		if !persistent && attempt >= maxRetries {
			return nil, err
		}

		// Persistent mode cap
		if persistent && totalElapsed >= time.Duration(PersistentResetCapMS)*time.Millisecond {
			return nil, err
		}

		// Calculate backoff delay
		delay := RetryDelay(attempt, persistent, config.BaseDelay)

		// Notify caller about the wait (for UI display)
		if onRetryWait != nil {
			onRetryWait(RetryWaitInfo{
				Error:   err,
				Attempt: attempt,
				Delay:   delay,
				Is529:   overloaded,
				Is429:   rateLimit,
			})
		}

		// Wait with cancellation support
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}

		totalElapsed += delay
	}
}

// RetryDelay calculates the project-owned retry delay used by both the legacy
// query loop and project Graph kernel. It mirrors withRetry.ts
// getRetryDelay.
func RetryDelay(attempt int, persistent bool, baseDelay time.Duration) time.Duration {
	base := float64(BaseDelayMS)
	if baseDelay > 0 {
		base = float64(baseDelay / time.Millisecond)
	}
	exp := math.Pow(2, float64(attempt))
	delayMs := base * exp

	// Cap the delay
	maxDelay := float64(60 * 1000) // 60 seconds default cap
	if persistent {
		maxDelay = float64(PersistentMaxBackoffMS)
	}
	if delayMs > maxDelay {
		delayMs = maxDelay
	}

	// Add jitter: ±25%
	jitter := delayMs * 0.25 * (2*rand.Float64() - 1)
	delayMs += jitter

	if delayMs < 0 {
		delayMs = float64(BaseDelayMS)
	}

	return time.Duration(delayMs) * time.Millisecond
}

// isPersistentRetryEnabled checks if unattended/persistent retry mode is active.
// Mirrors withRetry.ts isPersistentRetryEnabled.
func isPersistentRetryEnabled() bool {
	v := strings.TrimSpace(os.Getenv("CLAUDE_CODE_UNATTENDED_RETRY"))
	return v == "1" || strings.EqualFold(v, "true")
}

// IsOverloadedError detects a 529 overloaded error from the error chain.
// Checks both HTTP status code presence and "overloaded_error" type in the message.
// The anthropic SDK's internal error type cannot be imported directly,
// so we use string matching on the error message which has a stable format.
func IsOverloadedError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "overloaded_error") ||
		strings.Contains(msg, ": 529 ")
}

// IsRateLimitError detects a 429 rate limit error from the error chain.
func IsRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "rate_limit_error") ||
		strings.Contains(msg, ": 429 ")
}

// IsTransientAPIError returns true if the error is a transient API error
// that should be retried (429 or 529).
func IsTransientAPIError(err error) bool {
	return IsOverloadedError(err) || IsRateLimitError(err)
}

// FormatRetryMessage creates a user-facing message about the retry state.
func FormatRetryMessage(info RetryWaitInfo) string {
	if info.Is529 {
		return fmt.Sprintf("Server overloaded (attempt %d), retrying in %s...",
			info.Attempt+1, info.Delay.Round(time.Millisecond))
	}
	if info.Is429 {
		return fmt.Sprintf("Rate limited (attempt %d), retrying in %s...",
			info.Attempt+1, info.Delay.Round(time.Millisecond))
	}
	return fmt.Sprintf("Transient error (attempt %d), retrying in %s...",
		info.Attempt+1, info.Delay.Round(time.Millisecond))
}
