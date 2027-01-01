package providerdiag

import (
	"math"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestRetryAfterFromResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now().UTC()
		resp := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After-Ms": {"1250"}, "Retry-After": {"1"}}}
		if got := ResponseRetryAfter(resp); got != RetryAfter(1250*time.Millisecond) {
			t.Fatalf("millisecond retry minimum = %v", got)
		}
		for _, tc := range []struct {
			status int
			value  string
			want   RetryAfter
		}{
			{429, " 12 ", RetryAfter(12 * time.Second)},
			{429, now.Add(30 * time.Second).Format(http.TimeFormat), RetryAfter(30 * time.Second)},
			{429, now.Add(-time.Second).Format(http.TimeFormat), 0},
			{429, "9223372037", math.MaxInt64},
			{429, "9999999999999999999999999", math.MaxInt64},
			{429, "", 0},
			{429, "0", 0},
			{429, "+1", 0},
			{429, "-1", 0},
			{429, "0.5", 0},
			{429, "invalid", 0},
			{403, "12", 0},
			{529, "12", 0},
		} {
			resp := &http.Response{StatusCode: tc.status, Header: http.Header{"Retry-After": {tc.value}}}
			if got := ResponseRetryAfter(resp); got != tc.want {
				t.Errorf("status %d, header %q: delay %v, want %v", tc.status, tc.value, got, tc.want)
			}
		}
	})
}
