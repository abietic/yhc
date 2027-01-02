package nativeuse

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	yhcmcp "github.com/abietic/yhc/engine/mcp"
)

func helper(responses map[string]map[string]any, block chan struct{}, dispatched *int) helperCall {
	return func(ctx context.Context, action string, fields map[string]any, sent func()) (map[string]any, error) {
		if sent != nil {
			*dispatched++
			sent()
		}
		if block != nil && action == "append" {
			select {
			case <-block:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		value, ok := responses[action]
		if !ok {
			return nil, errors.New("unexpected action")
		}
		return value, nil
	}
}

func TestComputerRequiresFreshObservationAndReturnsScreenshot(t *testing.T) {
	var dispatched int
	s := newSession("computer", helper(map[string]map[string]any{
		"observe":   {"revision": "helper", "elements": []any{map[string]any{"ref": "field", "role": "text", "actions": []any{"type_text"}}}},
		"type_text": {"performed": true},
		"frame":     {"width": float64(2), "height": float64(1), "jpeg": "AQI="},
	}, nil, &dispatched))
	observed, err := s.tool(context.Background(), "observe", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.tool(context.Background(), "type_text", map[string]any{"revision": observed["revision"], "ref": "field", "text": "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.tool(context.Background(), "type_text", map[string]any{"revision": observed["revision"], "ref": "field", "text": "again"}); err == nil || err.Error() != "Observe the window again before acting." {
		t.Fatalf("stale action error = %v", err)
	}
	shot, err := s.tool(context.Background(), "screenshot", nil)
	if err != nil || shot["width"] != int64(2) || shot["jpeg"] != "AQI=" {
		t.Fatalf("screenshot = %#v, %v", shot, err)
	}
	if dispatched != 1 {
		t.Fatalf("dispatched = %d", dispatched)
	}
}

func TestComputerReceiptsAreRestricted(t *testing.T) {
	s := newSession("computer", helper(map[string]map[string]any{
		"observe":   {"revision": "helper", "readbackReceipt": "swift-read", "elements": []any{map[string]any{"ref": "field", "role": "text", "actions": []any{"type_text"}}}},
		"type_text": {"performed": true, "writeReceipt": "swift-write"},
	}, nil, new(int)))
	// Receipts must have the same constrained token shape as a Swift revision.
	observed, err := s.tool(context.Background(), "observe", nil)
	if err != nil || observed["readbackReceipt"] != "swift-read" {
		t.Fatalf("observe receipt = %#v, %v", observed, err)
	}
	acted, err := s.tool(context.Background(), "type_text", map[string]any{"revision": observed["revision"], "ref": "field", "text": "hello"})
	if err != nil || acted["writeReceipt"] != "swift-write" {
		t.Fatalf("write receipt = %#v, %v", acted, err)
	}
}

func TestHelperRejectionAtDispatch(t *testing.T) {
	for _, tt := range []struct {
		code      string
		message   string
		ambiguous bool
	}{
		{"window", "The approved window is unavailable.", false},
		{"stale", "Observe the window again before acting.", false},
		{"access", "Accessibility permission is unavailable.", false},
		{"screen", "Screen recording permission is unavailable.", false},
		{"sensitive", "The approved window contains sensitive input.", false},
		{"invalid", "The window request is invalid.", false},
		{"unsupported", "The requested window operation is unsupported.", true},
		{"", "Computer window is unavailable.", true},
		{"unknown-private-code", "Computer window is unavailable.", true},
	} {
		t.Run("code="+tt.code, func(t *testing.T) {
			err := fmt.Errorf("helper: %w", helperRejectedError{code: tt.code})
			for _, kind := range []string{"computer", "textedit"} {
				s := newSession(kind, nil)
				for _, sent := range []bool{false, true} {
					want := tt.message
					if kind == "textedit" {
						want = "Observe the document again before writing."
					}
					uncertain := sent && (kind == "textedit" || tt.ambiguous)
					if uncertain {
						want = unknown(kind).Error()
					}
					got := s.callError(err, sent)
					if _, ok := errors.AsType[yhcmcp.UnknownOutcomeError](got); ok != uncertain || got.Error() != want {
						t.Errorf("%s dispatched=%t: got %T %q, want %q (unknown=%t)", kind, sent, got, got, want, uncertain)
					}
				}
			}
		})
	}
}

func TestComputerScreenshotDoesNotSharePreviewBusyGate(t *testing.T) {
	s := newSession("computer", helper(map[string]map[string]any{
		"frame": {"width": float64(2), "height": float64(1), "jpeg": "AQI="},
	}, nil, new(int)))
	s.preview = true // A floating preview is in progress; model screenshot remains FIFO-serialized, not rejected.
	if _, err := s.tool(context.Background(), "screenshot", nil); err != nil {
		t.Fatalf("model screenshot rejected by preview: %v", err)
	}
}

func TestComputerDispatchedWriteIsUnknown(t *testing.T) {
	s := newSession("computer", func(ctx context.Context, action string, fields map[string]any, sent func()) (map[string]any, error) {
		switch action {
		case "observe":
			return map[string]any{"revision": "helper", "elements": []any{map[string]any{"ref": "button", "role": "button", "actions": []any{"press"}}}}, nil
		case "press":
			sent()
			return nil, errors.New("pipe lost")
		}
		return nil, errors.New("unexpected")
	})
	observed, err := s.tool(context.Background(), "observe", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.tool(context.Background(), "press", map[string]any{"revision": observed["revision"], "ref": "button"})
	if err == nil || err.Error() != "Action outcome unknown. Observe before another action." {
		t.Fatalf("error = %v", err)
	}
}

func TestTextEditPauseWaitsForAppendAndInvalidatesClaim(t *testing.T) {
	block := make(chan struct{})
	appendStarted := make(chan struct{})
	var once sync.Once
	s := newSession("textedit", func(ctx context.Context, action string, fields map[string]any, sent func()) (map[string]any, error) {
		switch action {
		case "observe":
			return map[string]any{"text": "before", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}, nil
		case "append":
			sent()
			once.Do(func() { close(appendStarted) })
			select {
			case <-block:
				return map[string]any{"revision": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return nil, errors.New("unexpected")
	})
	observed, err := s.tool(context.Background(), "observe_document", nil)
	if err != nil {
		t.Fatal(err)
	}
	appendDone := make(chan error, 1)
	go func() {
		_, err := s.tool(context.Background(), "append_text", map[string]any{"revision": observed["revision"], "text": "after"})
		appendDone <- err
	}()
	<-appendStarted
	status, err := s.control(context.Background(), "status", nil)
	if err != nil {
		t.Fatal(err)
	}
	pauseDone := make(chan error, 1)
	go func() { _, err := s.control(context.Background(), "pause", status); pauseDone <- err }()
	select {
	case err := <-pauseDone:
		t.Fatalf("pause returned early: %v", err)
	case <-time.After(15 * time.Millisecond):
	}
	close(block)
	if err := <-appendDone; err != nil {
		t.Fatal(err)
	}
	if err := <-pauseDone; err != nil {
		t.Fatal(err)
	}
	if _, err = s.tool(context.Background(), "append_text", map[string]any{"revision": observed["revision"], "text": "again"}); err == nil || err.Error() != "Human takeover is active." {
		t.Fatalf("paused append = %v", err)
	}
	paused, err := s.control(context.Background(), "status", nil)
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := s.control(context.Background(), "resume", paused)
	if err != nil || resumed["state"] != "active" {
		t.Fatalf("resume = %#v, %v", resumed, err)
	}
	if _, err = s.tool(context.Background(), "append_text", map[string]any{"revision": observed["revision"], "text": "again"}); err == nil || err.Error() != "Observe the document again before writing." {
		t.Fatalf("old claim = %v", err)
	}
}

func TestTextEditRejectedAndCancelledArePublic(t *testing.T) {
	s := newSession("textedit", func(ctx context.Context, action string, fields map[string]any, sent func()) (map[string]any, error) {
		return nil, ErrHelperRejected
	})
	_, err := s.tool(context.Background(), "observe_document", nil)
	if err == nil || err.Error() != "Observe the document again before writing." {
		t.Fatalf("rejected error = %v", err)
	}
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = s.tool(cancelledContext, "observe_document", nil)
	if err == nil || err.Error() != "Document operation was cancelled." {
		t.Fatalf("cancelled error = %v", err)
	}
}

func TestCancelledWaiterCannotReleasePauseBeforeDispatchedPredecessor(t *testing.T) {
	s := newSession("textedit", nil)
	started, release := make(chan struct{}), make(chan struct{})
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = s.enqueue(context.Background(), func(int64) (map[string]any, error) { close(started); <-release; return nil, nil })
	}()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	second := make(chan struct{})
	go func() {
		defer close(second)
		_, _ = s.enqueue(ctx, func(int64) (map[string]any, error) { t.Error("cancelled operation proceeded"); return nil, nil })
	}()
	deadline := time.Now().Add(time.Second)
	for {
		s.mu.Lock()
		queued := s.queued
		s.mu.Unlock()
		if queued == 2 {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("cancelled waiter released its place ahead of its predecessor")
		}
		time.Sleep(time.Millisecond)
	}
	binding, _ := s.control(context.Background(), "status", nil)
	paused := make(chan error, 1)
	go func() { _, err := s.control(context.Background(), "pause", binding); paused <- err }()
	select {
	case <-paused:
		close(release)
		t.Fatal("pause returned before in-flight action settled")
	case <-time.After(15 * time.Millisecond):
	}
	close(release)
	<-first
	<-second
	if err := <-paused; err != nil {
		t.Fatal(err)
	}
}

func TestClosedSessionRejectsActionsAndPreview(t *testing.T) {
	calls := 0
	s := newSession("computer", func(context.Context, string, map[string]any, func()) (map[string]any, error) {
		calls++
		return map[string]any{"revision": "v1", "elements": []any{map[string]any{"ref": "button", "role": "button", "actions": []any{"press"}}}}, nil
	})
	ctx := context.Background()
	observed, err := s.tool(ctx, "observe", nil)
	if err != nil {
		t.Fatal(err)
	}
	binding := map[string]any{"session": s.id, "epoch": s.epoch}
	s.close()
	if _, err := s.tool(ctx, "press", map[string]any{"revision": observed["revision"], "ref": "button"}); err == nil {
		t.Fatal("closed session accepted an observed action")
	}
	if _, err := s.control(ctx, "preview", binding); err == nil {
		t.Fatal("closed session accepted a preview request")
	}
	if calls != 1 {
		t.Fatalf("helper received %d calls, want only the initial observation", calls)
	}
}
