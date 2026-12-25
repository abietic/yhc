package appserver

import "golang.org/x/sys/unix"

func renameControlExclusive(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}
