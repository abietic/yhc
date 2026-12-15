package nativeuse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fixtureHelper(t *testing.T, script string) (*swiftHelper, context.Context) {
	t.Helper()
	// Exercise the real subprocess and pipes without charging the protocol
	// deadline for macOS to admit a newly created executable on each case.
	ctx, cancel := context.WithCancel(context.Background())
	child, err := startHelper(ctx, "/bin/sh", "-c", script, cancel)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { child.stop(); cancel() })
	return child, ctx
}

func TestHelperRetiresInvalidOrUnsolicitedReplies(t *testing.T) {
	for _, reply := range []string{`{"id":2,"ok":true}`, `{"id":1}`, "bad"} {
		child, ctx := fixtureHelper(t, "read -r line\nprintf '%s\\n' '"+reply+"'\nread -r line\n")
		if _, err := child.call(ctx, "bind", nil, nil); !errors.Is(err, errUnavailable) {
			t.Fatalf("bad reply accepted: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("protocol failure did not retire session")
		}
	}
	child, ctx := fixtureHelper(t, "printf '%s\\n' '{\"id\":1,\"ok\":true}'\nread -r line\n")
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("unsolicited reply did not retire idle session")
	}
	if _, err := child.call(ctx, "observe", nil, nil); err == nil {
		t.Fatal("retired channel accepted observe")
	}
}

func TestServeRejectsUntrustedControlDirectoryBeforeStartingHelper(t *testing.T) {
	private := t.TempDir()
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{link, private} {
		if dir == private {
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := Serve(context.Background(), "/unused", "1:2:3", "", dir); err == nil || err.Error() != "invalid private control directory" {
			t.Fatalf("bad control directory: %v", err)
		}
	}
}

func TestHelperEOFOverlongReplyAndTimeoutTerminateProcess(t *testing.T) {
	cases := map[string]string{
		"eof":          "read -r line\nexit 0\n",
		"oversize":     "read -r line\n/usr/bin/head -c 2097153 /dev/zero\nread -r line\n",
		"unresponsive": "read -r line\nread -r line\n",
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, ctx := fixtureHelper(t, script)
			dispatched := 0
			if _, err := h.call(ctx, "append", nil, func() { dispatched++ }); !errors.Is(err, errUnavailable) || dispatched != 1 {
				t.Fatalf("dispatch=%d err=%v", dispatched, err)
			}
			select {
			case <-h.exited:
			case <-time.After(time.Second):
				t.Fatal("helper not reaped")
			}
		})
	}
}
