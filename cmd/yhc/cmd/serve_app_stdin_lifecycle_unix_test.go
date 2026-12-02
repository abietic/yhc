//go:build !windows

package cmd

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestServeAppExitOnStdinClose(t *testing.T) {
	if os.Getenv("YHC_SERVE_APP_STDIN_HELPER") == "1" {
		root := newRootCommand()
		root.SetArgs(os.Args[3:])
		root.SetIn(os.Stdin)
		root.SetOut(os.Stdout)
		root.SetErr(os.Stderr)
		if err := root.Execute(); err != nil {
			os.Exit(2)
		}
		return
	}

	for _, testCase := range []struct {
		name string
		args []string
		exit bool
	}{
		{name: "explicit parent lifetime", args: []string{"serve", "app", "--web", "--exit-on-stdin-close"}, exit: true},
		{name: "ordinary app server", args: []string{"serve", "app", "--web"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			command := exec.Command(os.Args[0], "-test.run=^TestServeAppExitOnStdinClose$", "--")
			command.Args = append(command.Args, testCase.args...)
			command.Env = append(os.Environ(), "YHC_SERVE_APP_STDIN_HELPER=1")
			stdin, err := command.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := command.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- command.Wait() }()
			finished := false
			defer func() {
				if !finished {
					_ = command.Process.Kill()
				}
				if !finished {
					<-done
				}
			}()

			ready := make(chan error, 1)
			go func() {
				scanner := bufio.NewScanner(stdout)
				if !scanner.Scan() {
					ready <- errors.New("app server closed stdout before bootstrap")
					return
				}
				if !strings.Contains(scanner.Text(), `"url":"http://127.0.0.1:`) {
					ready <- errors.New("app server did not write a loopback bootstrap")
					return
				}
				ready <- nil
			}()
			select {
			case err := <-ready:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("app server did not become ready")
			}
			if err := stdin.Close(); err != nil {
				t.Fatal(err)
			}

			if testCase.exit {
				select {
				case err := <-done:
					finished = true
					if err != nil {
						t.Fatalf("app server exit error = %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("app server stayed alive after Desktop stdin closed")
				}
				return
			}
			select {
			case err := <-done:
				finished = true
				t.Fatalf("ordinary app server exited after stdin closed: %v", err)
			case <-time.After(300 * time.Millisecond):
			}
		})
	}
}
