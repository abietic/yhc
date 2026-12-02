//go:build darwin || linux

package processtree

import (
	"errors"
	"os/exec"
	"syscall"
)

type unixProcessTree struct{ pgid int }

func Supported() error { return nil }

func Configure(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

func Attach(cmd *exec.Cmd) (Tree, error) {
	if cmd.Process == nil {
		return nil, errors.New("stdio process ownership unavailable")
	}
	return unixProcessTree{pgid: cmd.Process.Pid}, nil
}

func (p unixProcessTree) Terminate() error { return signalProcessGroup(p.pgid, syscall.SIGTERM) }
func (p unixProcessTree) Kill() error      { return signalProcessGroup(p.pgid, syscall.SIGKILL) }
func (unixProcessTree) Close() error       { return nil }

func signalProcessGroup(pgid int, signal syscall.Signal) error {
	err := syscall.Kill(-pgid, signal)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
