package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCountLinesIncludesFinalUnterminatedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("first\nsecond"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := countLines(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != 2 {
		t.Fatalf("countLines() = %d, want 2", got)
	}
}

func TestScanGoProjectUsesExplicitMetricSemantics(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "go.mod", "module example.test/scan\n")
	writeFixture(t, root, "pkg/sample.go", "package pkg\n\nfunc Value() int { return 1 }")
	writeFixture(t, root, "pkg/sample_test.go", "package pkg\n\nfunc helper() {}\n")
	writeFixture(t, root, "tools/read.go", "package tools\n\ntype ToolImpl struct{}\nfunc ReadTool() ToolImpl { return ToolImpl{} }\n")
	writeFixture(t, root, "tools/helper_test.go", "package tools\n\nfunc FakeTool() ToolImpl { return ToolImpl{} }\n")
	writeFixture(t, root, "engine/commands/cmd_one.go", "package commands\n")
	writeFixture(t, root, "engine/commands/cmd_two_test.go", "package commands\n")
	writeFixture(t, root, "docs/ignored.go", "package ignored\n")
	writeFixture(t, root, "scripts/ignored.go", "package ignored\n")

	stats := scanGoProject(root)
	if stats.ProductionFiles != 3 {
		t.Fatalf("ProductionFiles = %d, want 3", stats.ProductionFiles)
	}
	if stats.TestFiles != 3 {
		t.Fatalf("TestFiles = %d, want 3", stats.TestFiles)
	}
	if stats.Packages != 3 {
		t.Fatalf("Packages = %d, want 3", stats.Packages)
	}
	if stats.ToolConstructors != 1 {
		t.Fatalf("ToolConstructors = %d, want 1", stats.ToolConstructors)
	}
	if stats.CommandFiles != 1 {
		t.Fatalf("CommandFiles = %d, want 1", stats.CommandFiles)
	}
}

func TestScanReferenceCountsSourceAndTopLevelDirectories(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "src/query.ts", "export const query = 1;\n")
	writeFixture(t, root, "src/view.tsx", "export const view = <div />;\n")
	writeFixture(t, root, "src/commands/one/index.ts", "export {};\n")
	writeFixture(t, root, "src/tools/read/index.ts", "export {};\n")
	writeFixture(t, root, "node_modules/ignored.ts", "export {};\n")

	stats := scanReference(root)
	if stats.TSFiles != 4 {
		t.Fatalf("TSFiles = %d, want 4", stats.TSFiles)
	}
	if stats.CommandDirs != 1 {
		t.Fatalf("CommandDirs = %d, want 1", stats.CommandDirs)
	}
	if stats.ToolDirs != 1 {
		t.Fatalf("ToolDirs = %d, want 1", stats.ToolDirs)
	}
}

func writeFixture(t *testing.T, root, relative, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}
