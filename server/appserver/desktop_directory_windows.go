package appserver

import "golang.org/x/sys/windows"

func renameControlExclusive(from, to string) error {
	src, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFile(src, dst)
}

// These stdio control directories are only used by the Unix drivers.
func (d *controlDirectory) bindControlOwner(map[string]string) {}
func DesktopControlExit(string) func()                         { return func() {} }
