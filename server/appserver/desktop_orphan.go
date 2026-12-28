//go:build darwin || linux

package appserver

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Only the bundled preview and native stdio peers are launched with this
// reservation. Neither a --control-dir argument nor a reused name is proof.
const desktopControlOwner = "YHC_DESKTOP_CONTROL_OWNER"

func ownerStamp(pid int, info os.FileInfo) string {
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d:%d", pid, stat.Dev, stat.Ino)
}

func (d *controlDirectory) bindControlOwner(env map[string]string) {
	env[desktopControlOwner] = ownerStamp(os.Getpid(), d.identity)
}

// DesktopControlExit pins the original AppServer working directory before
// serving. Only a reparented peer may retire it, after its own shutdown.
func DesktopControlExit(path string) func() {
	exit := desktopControlExit(path, os.Getppid())
	return func() { exit(os.Getppid()) }
}

func desktopControlExit(path string, parent int) func(int) {
	owner := os.Getenv(desktopControlOwner)
	_ = os.Unsetenv(desktopControlOwner)
	dir, err := os.Stat(".")
	if err != nil || owner != ownerStamp(parent, dir) || !privateControlPath(path, dir) {
		return func(int) {}
	}
	d := &controlDirectory{path: path, identity: dir}
	return func(current int) {
		if current != parent {
			d.retireEmpty()
		}
	}
}

func privateControlPath(path string, info os.FileInfo) bool {
	return path == filepath.Clean(path) && filepath.Dir(path) == "/tmp" &&
		strings.HasPrefix(filepath.Base(path), "yhc-b-") &&
		info.IsDir() && info.Mode().Perm()&0o077 == 0 &&
		int(info.Sys().(*syscall.Stat_t).Uid) == os.Getuid()
}

// The cwd keeps the inode alive across a path replacement. Never sweep here:
// Chromium owns its profile, and unexpected contents must be preserved.
func (d *controlDirectory) retireEmpty() {
	current, err := os.Lstat(d.path)
	if err != nil || !os.SameFile(d.identity, current) || !privateControlPath(d.path, current) {
		return
	}
	dir, err := os.Open(".")
	if err != nil {
		return
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil || !os.SameFile(d.identity, info) {
		return
	}
	if _, err := dir.Readdirnames(1); err == io.EOF {
		_ = d.retire(d.path)
	}
}
