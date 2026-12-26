//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package filelease

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func TryExclusive(file *os.File) (bool, error) {
	return tryLock(file, unix.LOCK_EX)
}

// TryAppend lets ordinary appends coexist. A conditional append must
// exclude them from the revision check through the durable write.
func TryAppend(file *os.File, conditional bool) (func(), error) {
	mode := unix.LOCK_SH
	if conditional {
		mode = unix.LOCK_EX
	}
	locked, err := tryLock(file, mode)
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, ErrBusy
	}
	return func() { _ = Unlock(file) }, nil
}

func tryLock(file *os.File, mode int) (bool, error) {
	err := unix.Flock(int(file.Fd()), mode|unix.LOCK_NB)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, unix.EWOULDBLOCK), errors.Is(err, unix.EAGAIN):
		return false, nil
	default:
		return false, err
	}
}

func Unlock(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}
