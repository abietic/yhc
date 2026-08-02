package main

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

type ownedProcessTree interface {
	terminate() error
	kill() error
	close() error
}

func runOwnedCommand(ctx context.Context, command *exec.Cmd) error {
	if err := configureOwnedProcess(command); err != nil {
		return fail("process_tree_unavailable", err)
	}
	if err := command.Start(); err != nil {
		return fail("process_start_failed", err)
	}
	tree, err := attachOwnedProcessTree(command)
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		return fail("process_tree_unavailable", err)
	}
	waited := make(chan error, 1)
	go func() { waited <- command.Wait() }()
	select {
	case waitErr := <-waited:
		closeErr := tree.close()
		if waitErr != nil {
			return fail("process_failed", waitErr)
		}
		if closeErr != nil {
			return fail("process_tree_close_failed", closeErr)
		}
		return nil
	case <-ctx.Done():
		_ = tree.terminate()
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-waited:
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
			_ = tree.kill()
			<-waited
		}
		_ = tree.close()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail("process_timeout", ctx.Err())
		}
		return fail("process_canceled", ctx.Err())
	}
}
