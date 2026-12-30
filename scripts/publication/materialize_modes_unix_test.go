//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestCheckTreeRejectsSpecialFilesAndNoncanonicalModes(t *testing.T) {
	root := t.TempDir()
	config := materializerConfig(strings.Repeat("a", 40))
	writePublicationFile(t, root, "README.md", "public\n")
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	if _, err := scanTree(root, config, false); err == nil {
		t.Fatal("accepted a special file")
	}
	if err := os.Remove(filepath.Join(root, "pipe")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "README.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := scanTree(root, config, false); err == nil {
		t.Fatal("accepted a noncanonical file mode")
	}
}
