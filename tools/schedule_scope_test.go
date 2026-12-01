package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/scheduling"
)

func TestScheduleScopeRejectsDisabledCreateButKeepsInspection(t *testing.T) {
	resetScheduleState(t)
	scope := NewScheduleScope(scheduling.Policy{Allow: func(scheduling.Activity) bool { return false }})
	ctx := WithScheduleScope(context.Background(), scope)
	if _, err := ScheduleCronTool().ExecuteCtx(ctx, `{"action":"create","schedule":"* * * * *","command":"echo catalog"}`); err == nil {
		t.Fatal("disabled cron create succeeded")
	}
	if _, err := ScheduleWakeupTool().ExecuteCtx(ctx, `{"delay_seconds":1,"message":"catalog"}`); err == nil {
		t.Fatal("disabled wakeup succeeded")
	}
	if output, err := ScheduleCronTool().ExecuteCtx(ctx, `{"action":"list"}`); err != nil || output != "No cron jobs scheduled." {
		t.Fatalf("list after denied create = %q, %v", output, err)
	}
	if output, err := ScheduleCronTool().ExecuteCtx(ctx, `{"action":"delete","id":"missing"}`); err != nil || !strings.Contains(output, "not found") {
		t.Fatalf("delete after denied create = %q, %v", output, err)
	}
}

func TestScheduleScopeCloseOwnsOnlyItsWakeups(t *testing.T) {
	resetScheduleState(t)
	first, second := NewScheduleScope(scheduling.Policy{}), NewScheduleScope(scheduling.Policy{})
	firstID := scheduleScopedWakeup(t, first)
	secondID := scheduleScopedWakeup(t, second)
	first.Close()
	first.Close()
	assertScopeTimerCount(t, first, 0)
	assertScopeTimerCount(t, second, 1)
	wakeupMu.RLock()
	_, firstPresent := wakeupTimers[firstID]
	_, secondPresent := wakeupTimers[secondID]
	wakeupMu.RUnlock()
	if firstPresent || !secondPresent {
		t.Fatalf("scoped close removed wrong wakeups: first=%t second=%t", firstPresent, secondPresent)
	}
	second.Close()
	assertScopeTimerCount(t, second, 0)
	wakeupMu.RLock()
	remaining := len(wakeupTimers)
	wakeupMu.RUnlock()
	if remaining != 0 {
		t.Fatalf("scoped close leaked %d wakeups", remaining)
	}
}

func TestScheduleScopeFiredWakeupReleasesOwnership(t *testing.T) {
	resetScheduleState(t)
	scope := NewScheduleScope(scheduling.Policy{})
	id := scheduleScopedWakeup(t, scope)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		scope.mu.Lock()
		remaining := len(scope.timers)
		scope.mu.Unlock()
		if remaining == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	assertScopeTimerCount(t, scope, 0)
	wakeupMu.RLock()
	_, present := wakeupTimers[id]
	wakeupMu.RUnlock()
	if present {
		t.Fatal("fired wakeup remained in global inventory")
	}
	scope.Close()
	if _, err := ScheduleCronTool().ExecuteCtx(WithScheduleScope(context.Background(), scope), `{"action":"create","schedule":"* * * * *","command":"echo closed"}`); err == nil {
		t.Fatal("closed scope admitted cron create")
	}
}

func scheduleScopedWakeup(t *testing.T, scope *ScheduleScope) string {
	t.Helper()
	output, err := ScheduleWakeupTool().ExecuteCtx(WithScheduleScope(context.Background(), scope), `{"delay_seconds":1,"message":"catalog"}`)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "  ID:      "
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	t.Fatalf("missing wakeup ID from %q", output)
	return ""
}

func assertScopeTimerCount(t *testing.T, scope *ScheduleScope, want int) {
	t.Helper()
	scope.mu.Lock()
	got := len(scope.timers)
	scope.mu.Unlock()
	if got != want {
		t.Fatalf("scope timers = %d, want %d", got, want)
	}
}

func resetScheduleState(t *testing.T) {
	t.Helper()
	wakeupMu.Lock()
	for _, timer := range wakeupTimers {
		timer.cancel()
	}
	wakeupTimers = make(map[string]*WakeupTimer)
	wakeupMu.Unlock()
	cronMu.Lock()
	cronJobs = make(map[string]*CronJob)
	cronMu.Unlock()
	t.Cleanup(func() {
		wakeupMu.Lock()
		for _, timer := range wakeupTimers {
			timer.cancel()
		}
		wakeupTimers = make(map[string]*WakeupTimer)
		wakeupMu.Unlock()
		cronMu.Lock()
		cronJobs = make(map[string]*CronJob)
		cronMu.Unlock()
	})
}
