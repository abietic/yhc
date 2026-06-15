package cron

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseCronExpressionAndHumanDescriptions(t *testing.T) {
	expr, err := ParseCronExpression("*/15 9-17 * * 1,2")
	if err != nil {
		t.Fatalf("ParseCronExpression failed: %v", err)
		return
	}
	if len(expr.Minute.Values) != 4 || expr.Minute.Values[1] != 15 {
		t.Fatalf("unexpected minute values: %#v", expr.Minute.Values)
	}
	if len(expr.Hour.Values) != 9 || expr.Hour.Values[0] != 9 || expr.Hour.Values[8] != 17 {
		t.Fatalf("unexpected hour values: %#v", expr.Hour.Values)
	}
	if len(expr.DayWeek.Values) != 2 || expr.DayWeek.Values[0] != 1 || expr.DayWeek.Values[1] != 2 {
		t.Fatalf("unexpected weekday values: %#v", expr.DayWeek.Values)
	}

	for _, bad := range []string{"* * * *", "60 * * * *", "*/0 * * * *", "* 24 * * *"} {
		if _, err := ParseCronExpression(bad); err == nil {
			t.Fatalf("expected invalid cron %q to fail", bad)
			return
		}
	}

	if got := CronToHuman("* * * * *"); got != "every minute" {
		t.Fatalf("unexpected every-minute description: %q", got)
	}
	if got := CronToHuman("0 * * * *"); got != "every hour" {
		t.Fatalf("unexpected hourly description: %q", got)
	}
	if got := CronToHuman("30 9 * * *"); got != "daily at 09:30" {
		t.Fatalf("unexpected daily description: %q", got)
	}
}

func TestComputeNextCronRunAndMissedTasks(t *testing.T) {
	expr, err := ParseCronExpression("30 9 * * *")
	if err != nil {
		t.Fatal(err)
		return
	}
	loc := time.Local
	start := time.Date(2026, 6, 13, 9, 29, 0, 0, loc)
	next := ComputeNextCronRun(expr, start)
	if !next.Equal(time.Date(2026, 6, 13, 9, 30, 0, 0, loc)) {
		t.Fatalf("next run = %s", next)
	}

	created := start.UnixMilli()
	tasks := []Task{{ID: "missed", Cron: "30 9 * * *", CreatedAt: created}, {ID: "future", Cron: "0 10 * * *", CreatedAt: created}}
	missed := FindMissedTasks(tasks, time.Date(2026, 6, 13, 9, 31, 0, 0, loc).UnixMilli())
	if len(missed) != 1 || missed[0].ID != "missed" {
		t.Fatalf("unexpected missed tasks: %#v", missed)
	}
}

func TestTaskPersistenceCreateRemoveAndMarkFired(t *testing.T) {
	dir := t.TempDir()
	if got := GetCronFilePath(dir); got != filepath.Join(dir, ".eino-agent", "scheduled_tasks.json") {
		t.Fatalf("unexpected cron file path: %q", got)
	}
	if HasTasks(dir) {
		t.Fatal("empty project should not have tasks")
	}

	oneShot, err := CreateTask(dir, "* * * * *", "one shot", false)
	if err != nil {
		t.Fatalf("CreateTask one-shot failed: %v", err)
		return
	}
	recurring, err := CreateTask(dir, "*/5 * * * *", "repeat", true)
	if err != nil {
		t.Fatalf("CreateTask recurring failed: %v", err)
		return
	}
	if !HasTasks(dir) {
		t.Fatal("expected tasks after create")
	}
	tasks, err := ReadTasks(dir)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("expected two tasks, got %#v err=%v", tasks, err)
		return
	}

	if err := MarkFired(dir, oneShot.ID); err != nil {
		t.Fatalf("MarkFired one-shot failed: %v", err)
		return
	}
	tasks, _ = ReadTasks(dir)
	if len(tasks) != 1 || tasks[0].ID != recurring.ID {
		t.Fatalf("expected one-shot removed, got %#v", tasks)
	}

	if err := MarkFired(dir, recurring.ID); err != nil {
		t.Fatalf("MarkFired recurring failed: %v", err)
		return
	}
	tasks, _ = ReadTasks(dir)
	if len(tasks) != 1 || tasks[0].LastFiredAt == nil {
		t.Fatalf("expected recurring last fired timestamp, got %#v", tasks)
		return
	}

	if err := RemoveTasks(dir, []string{recurring.ID}); err != nil {
		t.Fatalf("RemoveTasks failed: %v", err)
		return
	}
	tasks, _ = ReadTasks(dir)
	if len(tasks) != 0 {
		t.Fatalf("expected no tasks after remove, got %#v", tasks)
	}
}

func TestReadTasksSkipsMalformedAndInvalidCron(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(GetCronFilePath(dir)), 0o755); err != nil {
		t.Fatal(err)
		return
	}
	if err := os.WriteFile(GetCronFilePath(dir), []byte(`{"tasks":[{"id":"ok","cron":"* * * * *","prompt":"ok"},{"id":"bad","cron":"bad","prompt":"bad"}]}`), 0o644); err != nil {
		t.Fatal(err)
		return
	}
	tasks, err := ReadTasks(dir)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "ok" {
		t.Fatalf("expected only valid task, got %#v err=%v", tasks, err)
		return
	}

	if err := os.WriteFile(GetCronFilePath(dir), []byte(`not-json`), 0o644); err != nil {
		t.Fatal(err)
		return
	}
	tasks, err = ReadTasks(dir)
	if err != nil || len(tasks) != 0 {
		t.Fatalf("malformed file should return empty tasks, got %#v err=%v", tasks, err)
		return
	}
}

func TestSchedulerSessionTasksAndLockLifecycle(t *testing.T) {
	dir := t.TempDir()
	var fired []string
	scheduler := NewScheduler(dir, func(task Task) {
		fired = append(fired, task.ID)
	})
	scheduler.config = JitterConfig{}
	sessionTask := Task{ID: "session", Cron: "* * * * *", Prompt: "run", CreatedAt: time.Now().Add(-2 * time.Minute).UnixMilli()}
	scheduler.AddSessionTask(sessionTask)
	scheduler.check()
	if len(fired) != 1 || fired[0] != "session" {
		t.Fatalf("expected session task to fire, got %#v", fired)
	}
	scheduler.RemoveSessionTasks([]string{"session"})
	fired = nil
	scheduler.check()
	if len(fired) != 0 {
		t.Fatalf("removed session task should not fire, got %#v", fired)
	}

	acquired, err := TryAcquireSchedulerLock(dir)
	if err != nil || !acquired {
		t.Fatalf("expected lock acquired, acquired=%v err=%v", acquired, err)
		return
	}
	acquiredAgain, err := TryAcquireSchedulerLock(dir)
	if err != nil {
		t.Fatalf("second lock acquisition errored: %v", err)
		return
	}
	if !acquiredAgain {
		t.Fatal("same live process should reacquire lock idempotently")
	}
	ReleaseSchedulerLock(dir)
	if _, err := os.Stat(filepath.Join(dir, lockFileName)); !os.IsNotExist(err) {
		t.Fatalf("expected lock file removed, err=%v", err)
	}
}
