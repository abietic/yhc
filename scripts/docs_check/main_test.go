package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRepositoryAcceptsReachableLinksAndAnchors(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[guide.md](guide.md#details)\n\n[Local](#local)\n\n## Local\n")
	writeFixture(t, root, "docs/guide.md", "# Guide\n\n**Status:** current\n\n> **Ownership:** guide\n\n## Details\n\n[Code](../code.go#L2)\n")
	writeFixture(t, root, "code.go", "package fixture\nfunc owner() {}\n")

	result := checkRepository(root)
	if len(result.errs) != 0 {
		t.Fatalf("checkRepository() errors = %v", result.errs)
	}
	if result.markdownFiles != 2 || result.reachable != 2 || result.links != 3 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestCheckRepositoryRejectsBrokenBlankAndUnreachableLinks(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[Missing](missing.md)\n[Blank](../code.go#L2)\n")
	writeFixture(t, root, "docs/orphan.md", "# Orphan\n\n**Status:** current\n\n> **Ownership:** orphan\n")
	writeFixture(t, root, "code.go", "package fixture\n\nfunc owner() {}\n")

	result := checkRepository(root)
	joined := errorsText(result.errs)
	for _, want := range []string{
		"local link target does not exist: missing.md",
		"line anchor #L2 lands on a blank line",
		"docs/orphan.md: not reachable from docs/README.md",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("errors %q do not contain %q", joined, want)
		}
	}
}

func TestCheckRepositoryRejectsInvalidMetadataAndStaleMarkdownLabel(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[old-name.md](bad_name.md)\n[old/guide.md](actual/guide.md)\n")
	writeFixture(t, root, "docs/bad_name.md", "# Bad Name\n\n**Status:** active-plan / ready\n")
	writeFixture(t, root, "docs/actual/guide.md", "# Guide\n\n**Status:** current\n\n> **Ownership:** guide\n")

	result := checkRepository(root)
	joined := errorsText(result.errs)
	for _, want := range []string{
		`markdown link label "old-name.md" does not match target path`,
		`markdown link label "old/guide.md" does not match target path`,
		`invalid Status "active-plan / ready"`,
		"missing Ownership metadata in first 30 lines",
		"filename is not lower-kebab",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("errors %q do not contain %q", joined, want)
		}
	}
}

func TestCheckRepositoryValidatesProjectDirectionAndLocalAnchors(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n")
	writeFixture(t, root, "PROJECT_DIRECTION.md", "# Direction\n\n[Missing](docs/missing.md)\n[Local](#missing-heading)\n")

	result := checkRepository(root)
	joined := errorsText(result.errs)
	for _, want := range []string{
		"PROJECT_DIRECTION.md:3: local link target does not exist: docs/missing.md",
		"PROJECT_DIRECTION.md:4: markdown anchor #missing-heading does not exist",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("errors %q do not contain %q", joined, want)
		}
	}
}

func TestCheckRepositoryAcceptsCurrentAgentRuntimeOwnership(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[query-engine.md](architecture/runtime/query-engine.md)\n")
	writeFixture(t, root, "docs/architecture/runtime/query-engine.md", "# Query Engine\n\n**Status:** current\n\n> **Ownership:** runtime\n")
	writeFixture(t, root, "AGENTS.md", validAgentInstructions())

	result := checkRepository(root)
	if len(result.errs) != 0 {
		t.Fatalf("checkRepository() errors = %v", result.errs)
	}
}

func TestCheckRepositoryAllowsMissingAgentInstructions(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n")

	result := checkRepository(root)
	if len(result.errs) != 0 {
		t.Fatalf("checkRepository() errors = %v", result.errs)
	}
}

func TestCheckRepositoryRejectsMissingAgentRuntimeOwnership(t *testing.T) {
	tests := []struct {
		name   string
		remove string
		want   string
	}{
		{"query engine", "QueryEngine", `AGENTS.md: missing required runtime owner "QueryEngine"`},
		{"project graph kernel", "projectGraphQueryKernel", `AGENTS.md: missing required runtime owner "projectGraphQueryKernel"`},
		{"architecture link", "docs/architecture/runtime/query-engine.md", `AGENTS.md: missing required runtime architecture link "docs/architecture/runtime/query-engine.md"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[query-engine.md](architecture/runtime/query-engine.md)\n")
			writeFixture(t, root, "docs/architecture/runtime/query-engine.md", "# Query Engine\n\n**Status:** current\n\n> **Ownership:** runtime\n")
			writeFixture(t, root, "AGENTS.md", strings.Replace(validAgentInstructions(), tt.remove, "", 1))

			result := checkRepository(root)
			if got := errorsText(result.errs); !strings.Contains(got, tt.want) {
				t.Fatalf("errors %q do not contain %q", got, tt.want)
			}
		})
	}
}

func TestCheckRepositoryRejectsPlainTextAgentRuntimeArchitecturePath(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[query-engine.md](architecture/runtime/query-engine.md)\n")
	writeFixture(t, root, "docs/architecture/runtime/query-engine.md", "# Query Engine\n\n**Status:** current\n\n> **Ownership:** runtime\n")
	agentInstructions := strings.Replace(
		validAgentInstructions(),
		"[Query Engine architecture](docs/architecture/runtime/query-engine.md)",
		"docs/architecture/runtime/query-engine.md",
		1,
	)
	writeFixture(t, root, "AGENTS.md", agentInstructions)

	result := checkRepository(root)
	want := `AGENTS.md: missing required runtime architecture link "docs/architecture/runtime/query-engine.md"`
	if got := errorsText(result.errs); !strings.Contains(got, want) {
		t.Fatalf("errors %q do not contain %q", got, want)
	}
}

func TestCheckRepositoryRejectsRetiredAgentRuntimeOwnershipClaims(t *testing.T) {
	tests := []struct {
		name  string
		claim string
		want  string
	}{
		{"imperative loop", "imperative agent loop, not graph-based", "imperative agent loop, not graph-based"},
		{"query go authority", "`engine/query.go` remains the production loop\nauthority", "`engine/query.go` remains the production loop authority"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[query-engine.md](architecture/runtime/query-engine.md)\n")
			writeFixture(t, root, "docs/architecture/runtime/query-engine.md", "# Query Engine\n\n**Status:** current\n\n> **Ownership:** runtime\n")
			writeFixture(t, root, "AGENTS.md", validAgentInstructions()+tt.claim)

			result := checkRepository(root)
			want := `AGENTS.md: contains retired runtime ownership claim "` + tt.want + `"`
			if got := errorsText(result.errs); !strings.Contains(got, want) {
				t.Fatalf("errors %q do not contain %q", got, want)
			}
		})
	}
}

func TestMarkdownHeadingsMatchGitHubStyleAndDuplicates(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "doc.md", "# API: Query / Tool\n\n## 重复 标题\n## 重复 标题\n")
	path := filepath.Join(root, "doc.md")

	headings, err := markdownHeadings(root, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"api-query-tool", "重复-标题", "重复-标题-1"} {
		if _, ok := headings[want]; !ok {
			t.Fatalf("heading %q missing from %#v", want, headings)
		}
	}
}

func TestReadLinesConfinedToRoot(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "docs/file.md", "# Title\n\nbody\n")
	file := filepath.Join(root, "docs", "file.md")

	lines, err := readLines(root, file)
	if err != nil {
		t.Fatalf("readLines(%q) under root: %v", file, err)
	}
	if len(lines) != 3 || lines[0] != "# Title" || lines[2] != "body" {
		t.Fatalf("unexpected lines: %v", lines)
	}

	outside := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-outside.md")
	if err := os.WriteFile(outside, []byte("leak\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(outside) })
	if _, err := readLines(root, outside); err == nil || !strings.Contains(err.Error(), "escapes repository root") {
		t.Fatalf("expected escape error for absolute outside path, got %v", err)
	}

	traversal := filepath.Join(root, "..", filepath.Base(outside))
	if _, err := readLines(root, traversal); err == nil || !strings.Contains(err.Error(), "escapes repository root") {
		t.Fatalf("expected escape error for relative traversal, got %v", err)
	}

	linkPath := filepath.Join(root, "link.md")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	if _, err := readLines(root, linkPath); err == nil {
		t.Fatalf("expected escape error for symlink outside root, got %v", err)
	}
}

func TestCheckRepositoryRejectsExternalSymlinkTarget(t *testing.T) {
	root := t.TempDir()
	outside := writeOutsideMarkdown(t, root)
	linkPath := filepath.Join(root, "outside-link.md")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n\n[Outside](../outside-link.md)\n")

	result := checkRepository(root)
	joined := errorsText(result.errs)
	if !strings.Contains(joined, "local link target is not confined to repository: ../outside-link.md") {
		t.Fatalf("expected external target rejection, got %q", joined)
	}
}

func TestCheckRepositoryRejectsExternalMarkdownSourceSymlink(t *testing.T) {
	root := t.TempDir()
	outside := writeOutsideMarkdown(t, root)
	writeFixture(t, root, "docs/README.md", "# Docs\n\n**Status:** current\n\n> **Ownership:** docs index\n")
	linkPath := filepath.Join(root, "docs", "external.md")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	result := checkRepository(root)
	joined := errorsText(result.errs)
	if !strings.Contains(joined, "docs/external.md: read path confined to repository root") {
		t.Fatalf("expected external source rejection, got %q", joined)
	}
}

func writeOutsideMarkdown(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-outside.md")
	if err := os.WriteFile(path, []byte("# Outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	return path
}

func validAgentInstructions() string {
	return strings.Join([]string{
		"# Agent Instructions",
		"",
		"QueryEngine owns conversation and session composition.",
		"projectGraphQueryKernel owns the production traversal shared by direct Query calls.",
		"See [Query Engine architecture](docs/architecture/runtime/query-engine.md).",
		"",
	}, "\n")
}

func writeFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func errorsText(errs []error) string {
	parts := make([]string, 0, len(errs))
	for _, err := range errs {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, "\n")
}
