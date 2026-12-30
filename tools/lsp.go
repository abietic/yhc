package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
)

// LSPLocation represents a source code location returned by LSP operations.
type LSPLocation struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Character int    `json:"character"`
	Preview   string `json:"preview,omitempty"`
}

// LSPSymbol represents a workspace symbol returned by LSP symbol search.
type LSPSymbol struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"` // "function", "class", "variable", etc.
	File          string `json:"file"`
	Line          int    `json:"line"`
	ContainerName string `json:"container_name,omitempty"`
}

// LSPHoverInfo represents hover information for a symbol.
type LSPHoverInfo struct {
	Content  string `json:"content"`
	Language string `json:"language,omitempty"`
}

func LSPTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "LSP",
			Desc: "Search workspace text for definition, reference, hover and symbol candidates. Matches may include unrelated names and do not resolve types or scope.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"action":    {Type: schema.String, Desc: "LSP action: 'definition', 'references', 'hover', 'symbols'", Required: true},
				"file_path": {Type: schema.String, Desc: "Path to the source file"},
				"line":      {Type: schema.Integer, Desc: "1-based line number in the file"},
				"character": {Type: schema.Integer, Desc: "0-based Unicode code point index on the identifier (not bytes or UTF-16 units)"},
				"query":     {Type: schema.String, Desc: "Symbol name prefix for workspace symbol search"},
			}),
		},
		IsConcurrencySafe: func(input map[string]any) bool {
			return true
		},
		Execute: func(input string) (string, error) {
			return executeLSP(context.Background(), input)
		},
		ExecuteCtx: executeLSP,
	}
}

func executeLSP(ctx context.Context, input string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("lsp: %w", err)
	}
	cwd, err := effectiveExecutionCWD(ctx)
	if err != nil {
		return "", fmt.Errorf("lsp: %w", err)
	}
	var params struct {
		Action   string `json:"action"`
		FilePath string `json:"file_path"`
		Line     *int   `json:"line"`
		Char     *int   `json:"character"`
		Query    string `json:"query"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("lsp: invalid params: %w", err)
	}

	switch params.Action {
	case "symbols":
		if strings.TrimSpace(params.Query) == "" || strings.ContainsAny(params.Query, "\r\n\x00") {
			return "", errors.New("lsp: query must be a non-empty single-line symbol prefix")
		}
		matches, err := searchLSP(ctx, cwd, lspDeclarationPattern(regexp.QuoteMeta(params.Query)))
		if err != nil {
			return "", err
		}
		return formatLocations("Symbol", matches), nil
	case "definition", "references", "hover":
		if strings.TrimSpace(params.FilePath) == "" {
			return "", errors.New("lsp: file_path is required")
		}
		if params.Line == nil || *params.Line < 1 {
			return "", errors.New("lsp: line must be a positive 1-based line number")
		}
		if params.Char == nil || *params.Char < 0 {
			return "", errors.New("lsp: character must be a non-negative Unicode code point index")
		}
	default:
		return "", errors.New("lsp: action must be one of: definition, references, hover, symbols")
	}

	path := params.FilePath
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	line := *params.Line
	text, err := lspSource(ctx, path, line, 0)
	if err != nil {
		return "", err
	}
	symbol, err := lspIdentifier(text, line, *params.Char)
	if err != nil {
		return "", err
	}
	name := regexp.QuoteMeta(symbol)
	if params.Action == "references" {
		matches, err := searchLSP(ctx, cwd, `\b`+name+`\b`)
		if err != nil {
			return "", err
		}
		return formatLocations("Reference", matches), nil
	}

	// Include short declarations and possible fields as well as named declarations.
	pattern := lspDeclarationPattern(name+`\b`) + `|^\s*` + name + `(?:\s*:=|\s+\S)`
	matches, err := searchLSP(ctx, cwd, pattern)
	if err != nil {
		return "", err
	}
	if params.Action == "hover" {
		return lspHover(ctx, symbol, path, line, matches)
	}
	return formatLocations("Definition", matches), nil
}

func lspDeclarationPattern(prefix string) string {
	return `^\s*(?:func\s+(?:\([^)]*\)\s+)?|(?:type|def|class|function)\s+|(?:export\s+)?(?:const|let|var)\s+)` + prefix
}

// lspSource reads a window without granting the full-file Read required by Edit.
func lspSource(ctx context.Context, path string, line, radius int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("lsp: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("lsp: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("lsp: expected a regular source file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("lsp: open source: %w", err)
	}
	defer f.Close() //nolint:errcheck

	scanner := bufio.NewScanner(f)
	var lines []string
	n := 0
	for n < line+radius && scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("lsp: %w", err)
		}
		n++
		if n >= line-radius {
			if !utf8.Valid(scanner.Bytes()) {
				return "", fmt.Errorf("lsp: invalid UTF-8 at %s:%d", path, n)
			}
			lines = append(lines, scanner.Text())
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("lsp: read %s at line %d: %w", path, n+1, err)
	}
	if n < line {
		return "", fmt.Errorf("lsp: line %d not found in %s (file has %d lines)", line, path, n)
	}
	return strings.Join(lines, "\n"), nil
}

func lspIdentifier(text string, line, column int) (string, error) {
	runes := []rune(text)
	if column < 0 || column >= len(runes) {
		return "", fmt.Errorf("lsp: character %d outside line %d (%d Unicode code points, indexed from 0)", column, line, len(runes))
	}
	ident := func(r rune) bool {
		return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
	}
	if !ident(runes[column]) {
		return "", fmt.Errorf("lsp: no symbol at position %d:%d", line, column)
	}
	start, end := column, column+1
	for start > 0 && ident(runes[start-1]) {
		start--
	}
	if runes[start] != '_' && !unicode.IsLetter(runes[start]) {
		return "", fmt.Errorf("lsp: no symbol at position %d:%d", line, column)
	}
	for end < len(runes) && ident(runes[end]) {
		end++
	}
	return string(runes[start:end]), nil
}

func lspHover(ctx context.Context, symbol, path string, line int, matches lspMatches) (string, error) {
	header := "Symbol: " + symbol + "\n"
	radius := 3
	switch {
	case matches.truncated || len(matches.locations) > 1:
		return header + "Definition is ambiguous.\n" + formatLocations("Definition", matches), nil
	case len(matches.locations) == 1:
		loc := matches.locations[0]
		path, line, radius = loc.File, loc.Line, 5
		header += fmt.Sprintf("Possible definition (text match):\n  %s:%d", path, line)
	default:
		header += "No definition candidates found (text search). Showing the query location."
	}
	text, err := lspSource(ctx, path, line, radius)
	if err != nil {
		return "", err
	}
	return header + "\n\n" + formatHover(&LSPHoverInfo{Content: text, Language: detectLanguage(path)}), nil
}

const lspResultLimit = 50

type lspMatches struct {
	locations []LSPLocation
	truncated bool
}

func searchLSP(ctx context.Context, cwd, pattern string) (lspMatches, error) {
	if err := ctx.Err(); err != nil {
		return lspMatches{}, fmt.Errorf("lsp: %w", err)
	}
	cmd := exec.CommandContext(ctx, rgPath, buildRgArgs(pattern, cwd)...)
	stdout, stderr := newBoundedCommandBuffer(1<<20), newBoundedCommandBuffer(4096)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return lspMatches{}, fmt.Errorf("lsp: %w", ctxErr)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return lspMatches{}, nil
		}
		detail := strings.TrimSpace(trimIncompleteUTF8Suffix(string(stderr.Bytes())))
		if stderr.exceeded {
			detail += " (truncated)"
		}
		if detail != "" {
			return lspMatches{}, fmt.Errorf("lsp: ripgrep: %w: %s", err, detail)
		}
		return lspMatches{}, fmt.Errorf("lsp: ripgrep: %w", err)
	}
	return parseLSPMatches(string(stdout.Bytes()), stdout.exceeded)
}

// ripgrep --null separates paths (including drive letters and colons) from
// line:content. A bounded capture can end partway through the last record.
func parseLSPMatches(output string, truncated bool) (lspMatches, error) {
	matches := lspMatches{truncated: truncated}
	for output != "" {
		if len(matches.locations) == lspResultLimit {
			matches.truncated = true
			break
		}
		path, rest, hasPath := strings.Cut(output, "\x00")
		record, tail, complete := strings.Cut(rest, "\n")
		if truncated && !complete {
			break
		}
		number, preview, ok := strings.Cut(record, ":")
		line, err := strconv.Atoi(number)
		if !hasPath || path == "" || !ok || err != nil || line < 1 {
			return lspMatches{}, errors.New("lsp: malformed ripgrep location")
		}
		matches.locations = append(matches.locations, LSPLocation{
			File:    path,
			Line:    line,
			Preview: strings.ToValidUTF8(strings.TrimSpace(preview), "\uFFFD"),
		})
		output = tail
	}
	if len(matches.locations) == 0 {
		return lspMatches{}, errors.New("lsp: ripgrep returned no complete locations")
	}
	return matches, nil
}

// buildRgArgs creates common ripgrep arguments for LSP searches.
func buildRgArgs(pattern, searchPath string) []string {
	args := []string{"--hidden"}

	// Exclude VCS directories
	for _, dir := range vcsDirectoriesToExclude {
		args = append(args, "--glob", "!"+dir)
	}

	// Exclude common non-source directories
	args = append(args, "--glob", "!node_modules")
	args = append(args, "--glob", "!vendor")
	args = append(args, "--glob", "!.cache")
	args = append(args, "--glob", "!*.min.js")
	args = append(args, "--glob", "!*.min.css")

	// Max columns to avoid binary/minified lines
	args = append(args, "--max-columns", "500")

	args = excludeTranscriptSearch(args, searchPath)
	return append(args, "--no-config", "--no-heading", "--color", "never", "--null", "--with-filename", "--line-number", "--max-columns-preview", "-e", pattern, "--", searchPath)
}

// detectLanguage returns the language identifier based on file extension.
func detectLanguage(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".js":
		return "javascript"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "typescriptreact"
	case ".jsx":
		return "javascriptreact"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	case ".c", ".h":
		return "c"
	case ".cpp", ".cc", ".cxx", ".hpp":
		return "cpp"
	case ".rb":
		return "ruby"
	case ".sh", ".bash":
		return "shellscript"
	default:
		return ""
	}
}

// Classify the text we actually found, without assuming a receiver or scope.
const lspName = `([\p{L}\p{M}\p{Nd}_]+)`

var lspDeclarations = []struct {
	kind    string
	pattern *regexp.Regexp
}{
	{"function", regexp.MustCompile(`^func\s+(?:\([^)]*\)\s+)?` + lspName)},
	{"class", regexp.MustCompile(`^type\s+` + lspName + `\s+struct`)},
	{"interface", regexp.MustCompile(`^type\s+` + lspName + `\s+interface`)},
	{"type", regexp.MustCompile(`^type\s+` + lspName)},
	{"constant", regexp.MustCompile(`^const\s+` + lspName)},
	{"function", regexp.MustCompile(`^(?:def|function)\s+` + lspName)},
	{"class", regexp.MustCompile(`^class\s+` + lspName)},
	{"variable", regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+` + lspName)},
}

func classifyLSPDeclaration(preview string) (kind, name string) {
	for _, decl := range lspDeclarations {
		if m := decl.pattern.FindStringSubmatch(preview); m != nil {
			return decl.kind, m[1]
		}
	}
	return "", ""
}

func lspHeading(kind string, matches lspMatches) string {
	n := len(matches.locations)
	if n == 0 {
		return fmt.Sprintf("No %s candidates found (text search).", strings.ToLower(kind))
	}
	if matches.truncated {
		return fmt.Sprintf("%s candidates (text search, truncated to %d):\n", kind, n)
	}
	return fmt.Sprintf("%s candidates (text search) (%d result%s):\n", kind, n, pluralS(n))
}

func formatLocations(kind string, matches lspMatches) string {
	var b strings.Builder
	b.WriteString(lspHeading(kind, matches))
	for _, loc := range matches.locations {
		if kind == "Symbol" {
			if class, name := classifyLSPDeclaration(loc.Preview); name != "" {
				fmt.Fprintf(&b, "\n  [%s] %s\n    %s:%d", class, name, loc.File, loc.Line)
				continue
			}
			// ripgrep and Go can disagree on Unicode whitespace. Preserve
			// the matching line even if its declaration kind is unknown.
		}
		fmt.Fprintf(&b, "\n  %s:%d", loc.File, loc.Line)
		preview := loc.Preview
		if len(preview) > 200 {
			preview = trimIncompleteUTF8Suffix(preview[:200]) + "..."
		}
		if preview != "" {
			fmt.Fprintf(&b, "\n    %s", preview)
		}
	}
	return b.String()
}

// formatHover formats LSPHoverInfo into a readable string.
func formatHover(info *LSPHoverInfo) string {
	if info == nil {
		return "No hover information available."
	}

	var b strings.Builder
	if info.Language != "" {
		fmt.Fprintf(&b, "```%s\n%s\n```", info.Language, info.Content)
	} else {
		b.WriteString(info.Content)
	}
	return b.String()
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
