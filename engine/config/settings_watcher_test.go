package config

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestSettingsWatcherStopDrainsCallbackAndCanRestart(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, ".claude", "settings.json")
	if err := os.WriteFile(path, []byte("{\"permissions\":{\"allow\":[\"Read\"]}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce sync.Once
	watcher := NewSettingsWatcher(project, time.Millisecond, func(*Settings) {
		enteredOnce.Do(func() { close(entered) })
		<-release
	})
	watcher.Start()
	time.Sleep(2 * time.Millisecond)
	if err := os.WriteFile(path, []byte("{\"permissions\":{\"allow\":[\"Edit\"]}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("settings callback did not start")
	}
	watcher.Stop()
	watcher.Start()
	stopped := make(chan struct{})
	go func() {
		watcher.StopAndWait()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("stop returned before callback finished")
	case <-time.After(10 * time.Millisecond):
	}
	close(release)
	<-stopped
	watcher.Start()
	watcher.Stop()
}

func TestSettingsWatcherCallbackCanStopItself(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(project, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		stopped := make(chan struct{})
		var watcher *SettingsWatcher
		watcher = NewSettingsWatcher(project, time.Second, func(*Settings) {
			if calls.Add(1) == 1 {
				// Change the hash and let another tick become ready while
				// the original generation is still inside its callback.
				if err := os.Chtimes(path, time.Unix(20, 0), time.Unix(20, 0)); err != nil {
					t.Error(err)
				}
				time.Sleep(2 * time.Second)
				watcher.Stop()
				close(stopped)
			}
		})
		watcher.Start()
		if err := os.Chtimes(path, time.Unix(10, 0), time.Unix(10, 0)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-stopped:
		case <-time.After(8 * time.Second):
			t.Fatal("callback could not stop its watcher")
		}
		watcher.StopAndWait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("stopped generation ran %d callbacks", got)
		}
	})
}
