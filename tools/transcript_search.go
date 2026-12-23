package tools

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/abietic/yhc/internal/identity"
)

func isTranscriptDir(path string) bool {
	return filepath.Base(path) == "transcripts" && filepath.Base(filepath.Dir(path)) == identity.ProjectDirName
}

func insideTranscriptDir(path string) bool {
	dir, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	for {
		if isTranscriptDir(dir) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// A literal prefix such as .yhc/transcripts/ makes the archive the search
// root. A wildcard which happens to match that directory is ordinary discovery.
func explicitTranscriptGlob(dir, pattern string) (string, string) {
	if pattern == "" || filepath.IsAbs(pattern) || insideTranscriptDir(dir) {
		return dir, pattern
	}
	base, rest := extractGlobBaseDir(pattern)
	if base == "" || !filepath.IsLocal(base) || !insideTranscriptDir(filepath.Join(dir, base)) {
		return dir, pattern
	}
	// A glob is a filter, not permission to turn a parent or symlink
	// outside the supplied root into a new search operand.
	root := dir
	for component := range strings.SplitSeq(filepath.ToSlash(base), "/") {
		if component == ".." {
			return dir, pattern
		}
		root = filepath.Join(root, component)
		if info, err := os.Lstat(root); err != nil || !info.IsDir() {
			return dir, pattern
		}
	}
	return root, rest
}

func excludeTranscriptSearch(args []string, dir string) []string {
	if insideTranscriptDir(dir) {
		return args
	}
	const archive = "**/" + identity.ProjectDirName + "/transcripts"
	args = append(args, "--glob", "!"+archive, "--glob", "!"+archive+"/**")
	// rg sees relative operands from its working directory. When launched in
	// .yhc itself, that component is absent from those paths.
	cwd, err := filepath.Abs(".")
	if err == nil && filepath.Base(cwd) == identity.ProjectDirName {
		args = append(args, "--glob", "!/transcripts", "--glob", "!/transcripts/**")
	}
	return args
}
