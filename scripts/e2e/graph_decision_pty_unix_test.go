//go:build unix

package e2e

import (
	"testing"

	"github.com/creack/pty"
)

func TestCrashAfterWriteResumesRealCLIPTY(t *testing.T) {
	s := crashAfterWrite(t, false)
	cmd := s.command("resume", s.id)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	output := newCLIContextPTYOutput(100, 30)
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 8192)
		for {
			n, err := terminal.Read(buf)
			if n > 0 {
				output.append(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		_ = terminal.Close()
		<-done
		output.close()
	}()
	cliContextWait(t, cmd, output, "Ask anything...")
	if s.provider.requestCount() != 2 {
		t.Fatal("idle terminal retried the interrupted model request")
	}
	cliContextWritePTY(t, terminal, "continue\r")
	cliContextWait(t, cmd, output, "REUSED_OUTPUT")
	cliContextWaitScreenContains(t, cmd, output, "● default")
	cliContextWritePTY(t, terminal, "/quit\r")
	if err := cmd.Wait(); err != nil {
		t.Fatalf("quit after resume: %v", err)
	}
	s.checkReuse(t)
}
