package providerdiag

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RetryAfter is the minimum delay advertised by a rejected model request.
// Only the duration survives decoding, never the raw headers or response.
type RetryAfter time.Duration

func ResponseRetryAfter(resp *http.Response) RetryAfter {
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		return 0
	}
	// The Anthropic SDK also accepts the millisecond variant. Preserve it
	// when the engine owns the wait, even if both headers were supplied.
	return max(parseDelay(resp.Header.Get("Retry-After"), time.Second),
		parseDelay(resp.Header.Get("Retry-After-Ms"), time.Millisecond))
}

func parseDelay(header string, unit time.Duration) RetryAfter {
	value := strings.TrimSpace(header)
	if value == "" {
		return 0
	}
	if strings.Trim(value, "0123456789") == "" {
		amount, err := strconv.ParseUint(value, 10, 64)
		if err != nil || amount > math.MaxInt64/uint64(unit) {
			// A large valid minimum must never wrap into an immediate retry.
			return math.MaxInt64
		}
		return RetryAfter(amount * uint64(unit))
	}
	if when, err := http.ParseTime(value); unit == time.Second && err == nil {
		return RetryAfter(max(0, time.Until(when)))
	}
	return 0
}

// Wrap keeps the original provider error available to errors.As and usage settlement.
func (d RetryAfter) Wrap(err error) error {
	if d <= 0 || err == nil {
		return err
	}
	return &retryAfterError{err, d}
}

type retryAfterError struct {
	error
	delay RetryAfter
}

func (e *retryAfterError) Unwrap() error             { return e.error }
func (e *retryAfterError) RetryAfter() time.Duration { return time.Duration(e.delay) }
