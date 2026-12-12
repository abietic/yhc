//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func cacheTask(t *testing.T, root string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "./go-cache", args...)
	cmd.Env = append(os.Environ(), "TMPDIR="+root, "GOENV="+filepath.Join(root, "go.env"),
		"GOCACHE="+filepath.Join(root, "stale"), "GOTOOLCHAIN=local")
	return cmd
}

func TestGoCacheShared(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	shared := filepath.Join(root, "shared cache")
	if err := os.WriteFile(filepath.Join(root, "go.env"), []byte("GOCACHE="+shared+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"go", "env", "GOCACHE"}, {"sh", "-c", `printf '%s' "$GOCACHE"`}} {
		out, err := cacheTask(t, root, args...).CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != shared {
			t.Fatalf("shared: %v %q", err, out)
		}
	}
}

func TestGoCacheIsolation(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	var previous string
	for _, code := range []string{"0", "17"} {
		cmd := cacheTask(t, root, "--isolated", "sh", "-ec", `
            test -z "$GOCACHEPROG"
            test -d "$GOCACHE"
            test -z "$(ls -A "$GOCACHE")"
            printf '%s' "$GOCACHE"
            touch "$GOCACHE/output"
            exit "$1"`, "fixture", code)
		cmd.Env = append(cmd.Env, "GOCACHEPROG=must-not-run")
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if code == "0" && err != nil || code == "17" && (!errors.As(err, &exit) || exit.ExitCode() != 17) {
			t.Fatalf("exit %s: %v %q", code, err, out)
		}
		path := string(out)
		if filepath.Dir(path) != root || path == previous {
			t.Fatalf("not a fresh cache: %q", path)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("cache left behind: %v", err)
		}
		previous = path
	}
}

func TestGoCacheTermination(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ready := filepath.Join(root, "ready")
	cmd := cacheTask(t, root, "--isolated", "sh", "-ec", `
        trap 'test -d "$GOCACHE" && touch "$TMPDIR/stopped"; exit 0' TERM
        printf '%s' "$GOCACHE" > "$TMPDIR/ready"
        while :; do sleep 1; done`)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var path []byte
	for len(path) == 0 && time.Now().Before(deadline) {
		path, _ = os.ReadFile(ready)
		time.Sleep(10 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Error(err)
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 143 {
		t.Fatalf("termination status: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "stopped")); err != nil {
		t.Fatal("cache must outlive the child")
	}
	if _, err := os.Stat(string(path)); len(path) == 0 || !os.IsNotExist(err) {
		t.Fatalf("cache left after termination: %v", err)
	}
}
