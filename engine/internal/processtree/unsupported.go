//go:build !darwin && !linux && !windows

package processtree

import (
	"errors"
	"os/exec"
)

func Supported() error {
	return errors.New("stdio process trees are unsupported on this platform")
}

func Configure(*exec.Cmd) error {
	return errors.New("stdio process trees are unsupported on this platform")
}

func Attach(*exec.Cmd) (Tree, error) {
	return nil, errors.New("stdio process trees are unsupported on this platform")
}
