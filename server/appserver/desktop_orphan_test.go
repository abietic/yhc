//go:build darwin || linux

package appserver

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopControlExit(t *testing.T) {
	for _, mode := range []string{"empty", "live", "unbound", "wrong-parent", "wrong-directory", "replaced", "symlink", "occupied", "shared"} {
		t.Run(mode, func(t *testing.T) {
			d, err := reserveControlDirectory("/tmp")
			if err != nil {
				t.Fatal(err)
			}
			path := d.path
			t.Cleanup(func() { _ = os.Remove(path) })
			t.Chdir(path)
			env := make(map[string]string)
			d.bindControlOwner(env)
			if env[desktopControlOwner] != ownerStamp(os.Getpid(), d.identity) {
				t.Fatal("reservation does not identify this host")
			}
			owner := ownerStamp(os.Getppid(), d.identity)
			switch mode {
			case "unbound":
				owner = ""
			case "wrong-parent":
				owner = env[desktopControlOwner]
			case "wrong-directory":
				info, err := os.Stat("..")
				if err != nil {
					t.Fatal(err)
				}
				owner = ownerStamp(os.Getppid(), info)
			}
			t.Setenv(desktopControlOwner, owner)
			exit := desktopControlExit(path, os.Getppid())
			switch mode {
			case "replaced", "symlink":
				saved := path + "-saved"
				if err := os.Rename(path, saved); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Remove(saved) })
				if mode == "symlink" {
					err = os.Symlink(saved, path)
				} else {
					err = os.Mkdir(path, 0o700)
				}
				if err != nil {
					t.Fatal(err)
				}
			case "occupied":
				guard := filepath.Join(path, "keep")
				if err := os.WriteFile(guard, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Remove(guard) })
			case "shared":
				if err := os.Chmod(path, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "live" {
				exit(os.Getppid())
			} else {
				exit(os.Getpid()) // simulate reparenting after the host disappears
			}
			_, err = os.Lstat(path)
			if mode == "empty" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("empty reservation survived: %v", err)
				}
			} else if err != nil {
				t.Fatalf("unexpected removal: %v", err)
			}
		})
	}
}
