// Command migration_scan re-scans both the Go port and the TypeScript reference,
// producing a structured report for the migration-loop align phase.
//
// Usage:
//
//	go run ./scripts/migration_scan
//	go run ./scripts/migration_scan -json
//	go run ./scripts/migration_scan -reference /path/to/claude-code-ripe
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

var (
	jsonOut   = flag.Bool("json", false, "emit JSON instead of Markdown")
	reference = flag.String("reference", ".reference/claude-code-ripe", "path to reference repo")
)

type Report struct {
	GoProject        GoStats        `json:"go_project"`
	ReferenceProject ReferenceStats `json:"reference_project"`
	TUI              TUIStats       `json:"tui"`
}

type GoStats struct {
	ProductionFiles  int `json:"production_files"`
	ProductionLines  int `json:"production_lines"`
	TestFiles        int `json:"test_files"`
	TestLines        int `json:"test_lines"`
	Packages         int `json:"packages"`
	ToolConstructors int `json:"tool_constructors"`
	CommandFiles     int `json:"command_files"`
}

type ReferenceStats struct {
	TSFiles     int `json:"ts_files"`
	TSLines     int `json:"ts_lines"`
	CommandDirs int `json:"command_dirs"`
	ToolDirs    int `json:"tool_dirs"`
}

type TUIStats struct {
	ProductionFiles int `json:"production_files"`
	ProductionLines int `json:"production_lines"`
	TestFiles       int `json:"test_files"`
	TestLines       int `json:"test_lines"`
}

func main() {
	flag.Parse()

	root, err := repositoryRoot()
	if err != nil {
		fatal(err)
	}

	refPath := *reference
	if !filepath.IsAbs(refPath) {
		refPath = filepath.Join(root, filepath.FromSlash(refPath))
	}

	report := Report{
		GoProject:        scanGoProject(root),
		ReferenceProject: scanReference(refPath),
		TUI:              scanTUI(root),
	}

	if *jsonOut {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fatal(err)
		}
	} else {
		printMarkdown(report)
	}
}

func scanGoProject(root string) GoStats {
	var s GoStats
	pkgSet := make(map[string]bool)

	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		// Skip vendor, hidden, reference, build, docs, scripts
		if skipPath(rel) {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".go" {
			return nil
		}

		lines, _ := countLines(path)
		if strings.HasSuffix(filepath.Base(path), "_test.go") {
			s.TestFiles++
			s.TestLines += lines
		} else {
			s.ProductionFiles++
			s.ProductionLines += lines
		}

		// Track package directory
		dir := filepath.Dir(rel)
		if dir != "." {
			pkgSet[dir] = true
		}
		return nil
	})

	s.Packages = len(pkgSet)
	s.ToolConstructors = countToolFactories(root)
	s.CommandFiles = countCommandFiles(root)
	return s
}

func scanReference(refPath string) ReferenceStats {
	var s ReferenceStats
	if _, err := os.Stat(refPath); err != nil {
		return s // empty if not present
	}

	// Resolve symlinks so WalkDir can traverse into the real directory.
	realPath, err := filepath.EvalSymlinks(refPath)
	if err != nil {
		realPath = refPath
	}

	_ = filepath.WalkDir(realPath, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(realPath, path)
		if skipPath(rel) {
			return nil
		}
		ext := filepath.Ext(path)
		if ext == ".ts" || ext == ".tsx" {
			lines, _ := countLines(path)
			s.TSFiles++
			s.TSLines += lines
		}
		return nil
	})

	// Count command directories in reference
	cmdDir := filepath.Join(realPath, "src", "commands")
	if entries, err := os.ReadDir(cmdDir); err == nil {
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				s.CommandDirs++
			}
		}
	}

	// Count tool directories in reference
	toolDir := filepath.Join(realPath, "src", "tools")
	if entries, err := os.ReadDir(toolDir); err == nil {
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				s.ToolDirs++
			}
		}
	}

	return s
}

func scanTUI(root string) TUIStats {
	var s TUIStats
	tuiRoot := filepath.Join(root, "internal", "tui")
	_ = filepath.WalkDir(tuiRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		lines, _ := countLines(path)
		if strings.HasSuffix(filepath.Base(path), "_test.go") {
			s.TestFiles++
			s.TestLines += lines
		} else {
			s.ProductionFiles++
			s.ProductionLines += lines
		}
		return nil
	})
	return s
}

func countToolFactories(root string) int {
	return countGoFuncPatterns(filepath.Join(root, "tools"))
}

func countCommandFiles(root string) int {
	cmdDir := filepath.Join(root, "engine", "commands")
	// Count files matching cmd_*.go (excluding test and registry/dispatch)
	entries, err := os.ReadDir(cmdDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "cmd_") && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			count++
		}
	}
	return count
}

func countGoFuncPatterns(dir string) int {
	count := 0
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil // skip unparseable files
		}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name != nil {
				name := fn.Name.Name
				if strings.HasSuffix(name, "Tool") && fn.Type != nil && fn.Type.Results != nil && len(fn.Type.Results.List) == 1 {
					// Check if result type is ToolImpl
					if ident, ok := fn.Type.Results.List[0].Type.(*ast.Ident); ok && ident.Name == "ToolImpl" {
						count++
					}
				}
			}
		}
		return nil
	})
	return count
}

func countLines(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	if len(b) == 0 {
		return 0, nil
	}
	lines := strings.Count(string(b), "\n")
	if b[len(b)-1] != '\n' {
		lines++
	}
	return lines, nil
}

func skipPath(rel string) bool {
	// Skip hidden, vendor, build, docs, scripts, .reference, .agents, .codex
	parts := strings.Split(rel, string(filepath.Separator))
	for _, p := range parts {
		if strings.HasPrefix(p, ".") || p == "vendor" || p == "build" || p == "node_modules" {
			return true
		}
	}
	// Skip top-level docs and scripts
	if len(parts) >= 1 && (parts[0] == "docs" || parts[0] == "scripts") {
		return true
	}
	return false
}

func repositoryRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not locate repository root")
		}
		dir = parent
	}
}

func printMarkdown(r Report) {
	fmt.Println("# Migration Scan Report")
	fmt.Println()
	fmt.Println("## Go Project (eino-agent)")
	fmt.Printf("| Metric | Value |\n|---|---:|\n")
	fmt.Printf("| Production files | %d |\n", r.GoProject.ProductionFiles)
	fmt.Printf("| Production lines | %d |\n", r.GoProject.ProductionLines)
	fmt.Printf("| Test files | %d |\n", r.GoProject.TestFiles)
	fmt.Printf("| Test lines | %d |\n", r.GoProject.TestLines)
	fmt.Printf("| Packages | %d |\n", r.GoProject.Packages)
	fmt.Printf("| Built-in tool constructors | %d |\n", r.GoProject.ToolConstructors)
	fmt.Printf("| Command implementation files | %d |\n", r.GoProject.CommandFiles)
	fmt.Println()
	fmt.Println("## Reference Project (claude-code-ripe)")
	fmt.Printf("| Metric | Value |\n|---|---:|\n")
	fmt.Printf("| TS/TSX files | %d |\n", r.ReferenceProject.TSFiles)
	fmt.Printf("| TS/TSX lines | %d |\n", r.ReferenceProject.TSLines)
	fmt.Printf("| Command dirs | %d |\n", r.ReferenceProject.CommandDirs)
	fmt.Printf("| Tool dirs | %d |\n", r.ReferenceProject.ToolDirs)
	fmt.Println()
	fmt.Println("## TUI")
	fmt.Printf("| Metric | Value |\n|---|---:|\n")
	fmt.Printf("| Production files | %d |\n", r.TUI.ProductionFiles)
	fmt.Printf("| Production lines | %d |\n", r.TUI.ProductionLines)
	fmt.Printf("| Test files | %d |\n", r.TUI.TestFiles)
	fmt.Printf("| Test lines | %d |\n", r.TUI.TestLines)
	fmt.Println()
	fmt.Println("---")
	fmt.Println("Compare these numbers against `docs/migration/STATUS.md`, then run `go run ./scripts/migration_manifest.go check` separately.")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "migration scan:", err)
	os.Exit(1)
}
