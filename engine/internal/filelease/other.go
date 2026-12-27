//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris && !windows

package filelease

import (
	"errors"
	"os"
)

func TryExclusive(*os.File) (bool, error) {
	return false, errors.New("file locking unsupported on this platform")
}

func Unlock(*os.File) error { return nil }

// TryAppend preserves ordinary JSONL writes on platforms without leases.
func TryAppend(_ *os.File, conditional bool) (func(), error) {
	if conditional {
		return nil, errors.ErrUnsupported
	}
	return func() {}, nil
}
