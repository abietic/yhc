package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

var (
	inlineLinkRE     = regexp.MustCompile(`\]\(([^)\n]+)\)`)
	labeledLinkRE    = regexp.MustCompile(`\[([^]\n]+)\]\(([^)\n]+)\)`)
	headingRE        = regexp.MustCompile(`^#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*$`)
	levelOneRE       = regexp.MustCompile(`(?m)^#[ \t]+\S.+$`)
	statusRE         = regexp.MustCompile(`(?m)^\*\*Status:\*\*[ \t]+([^\r\n]+)$`)
	ownershipRE      = regexp.MustCompile(`(?m)^>?[ \t]*\*\*Ownership:\*\*`)
	lowerKebabNameRE = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	lineAnchorRE     = regexp.MustCompile(`^L([0-9]+)(?:-L?([0-9]+))?$`)
	htmlTagRE        = regexp.MustCompile(`<[^>]+>`)
)

var allowedStatuses = map[string]struct{}{
	"current":            {},
	"active-plan":        {},
	"gap-inventory":      {},
	"reference-snapshot": {},
	"verification":       {},
	"historical":         {},
}

type checkResult struct {
	markdownFiles int
	links         int
	reachable     int
	errs          []error
}

func main() {
	result := checkRepository(".")
	if len(result.errs) > 0 {
		for _, err := range result.errs {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
	fmt.Printf("docs valid: %d markdown files, %d local links, %d reachable from docs/README.md\n",
		result.markdownFiles, result.links, result.reachable)
}

func checkRepository(root string) checkResult {
	root, err := filepath.Abs(root)
	if err != nil {
		return checkResult{errs: []error{err}}
	}

	docFiles, err := collectMarkdown(filepath.Join(root, "docs"))
	if err != nil {
		return checkResult{errs: []error{err}}
	}
	allFiles := append([]string(nil), docFiles...)
	for _, extra := range []string{
		filepath.Join(root, "README.md"),
		filepath.Join(root, "AGENTS.md"),
		filepath.Join(root, "PROJECT_DIRECTION.md"),
	} {
		if info, statErr := os.Stat(extra); statErr == nil && !info.IsDir() {
			allFiles = append(allFiles, extra)
		}
	}

	graph := make(map[string]map[string]struct{}, len(docFiles))
	for _, file := range docFiles {
		graph[file] = make(map[string]struct{})
	}

	result := checkResult{markdownFiles: len(docFiles)}
	headingCache := make(map[string]map[string]struct{})
	lineCache := make(map[string][]string)
	for _, source := range allFiles {
		data, readErr := readFileConfined(root, source)
		if readErr != nil {
			result.errs = append(result.errs, fmt.Errorf("%s: %w", displayPath(root, source), readErr))
			continue
		}
		if _, isDoc := graph[source]; isDoc {
			result.errs = append(result.errs, validateDocumentMetadata(root, source, data)...)
		}
		result.errs = append(result.errs, validateAgentRuntimeOwnership(root, source, data)...)
		for _, match := range inlineLinkRE.FindAllStringSubmatchIndex(string(data), -1) {
			raw := string(data[match[2]:match[3]])
			destination, fragment, local := parseDestination(raw)
			if !local {
				continue
			}
			result.links++
			line := 1 + strings.Count(string(data[:match[0]]), "\n")
			target := source
			if destination != "" {
				var resolveErr error
				target, resolveErr = resolveTarget(root, source, destination)
				if resolveErr != nil {
					result.errs = append(result.errs, fmt.Errorf("%s:%d: %w", displayPath(root, source), line, resolveErr))
					continue
				}
			}
			if fragment != "" {
				if anchorErr := validateAnchor(root, target, fragment, headingCache, lineCache); anchorErr != nil {
					result.errs = append(result.errs, fmt.Errorf("%s:%d: %w", displayPath(root, source), line, anchorErr))
				}
			}

			if _, ok := graph[source]; !ok {
				continue
			}
			if _, ok := graph[target]; ok {
				graph[source][target] = struct{}{}
			}
		}
		result.errs = append(result.errs, validateLocalLinkLabels(root, source, data)...)
	}

	home := filepath.Join(root, "docs", "README.md")
	if _, ok := graph[home]; !ok {
		result.errs = append(result.errs, errors.New("docs/README.md: documentation entrypoint is missing"))
		return result
	}
	reachable := walkGraph(home, graph)
	result.reachable = len(reachable)
	for _, file := range docFiles {
		if _, ok := reachable[file]; !ok {
			result.errs = append(result.errs, fmt.Errorf("%s: not reachable from docs/README.md", displayPath(root, file)))
		}
	}
	return result
}

func validateDocumentMetadata(root, path string, data []byte) []error {
	var errs []error
	text := string(data)
	prefix := text
	if lines := strings.Split(text, "\n"); len(lines) > 30 {
		prefix = strings.Join(lines[:30], "\n")
	}
	if !levelOneRE.MatchString(text) {
		errs = append(errs, fmt.Errorf("%s: missing level-one title", displayPath(root, path)))
	}
	status := statusRE.FindStringSubmatch(prefix)
	if status == nil {
		errs = append(errs, fmt.Errorf("%s: missing Status metadata in first 30 lines", displayPath(root, path)))
	} else if _, ok := allowedStatuses[strings.TrimSpace(status[1])]; !ok {
		errs = append(errs, fmt.Errorf("%s: invalid Status %q", displayPath(root, path), strings.TrimSpace(status[1])))
	}
	if !ownershipRE.MatchString(prefix) {
		errs = append(errs, fmt.Errorf("%s: missing Ownership metadata in first 30 lines", displayPath(root, path)))
	}

	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	switch base {
	case "README", "GUIDELINE", "STATUS", "REMAINING", "PLAN":
	default:
		if !lowerKebabNameRE.MatchString(base) {
			errs = append(errs, fmt.Errorf("%s: filename is not lower-kebab", displayPath(root, path)))
		}
	}
	return errs
}

func hasLocalMarkdownDestination(data []byte, want string) bool {
	text := string(data)
	for _, match := range inlineLinkRE.FindAllStringSubmatchIndex(text, -1) {
		raw := text[match[2]:match[3]]
		destination, _, local := parseDestination(raw)
		if local && filepath.ToSlash(filepath.Clean(destination)) == want {
			return true
		}
	}
	return false
}

func validateAgentRuntimeOwnership(root, path string, data []byte) []error {
	if filepath.Clean(path) != filepath.Join(root, "AGENTS.md") {
		return nil
	}

	text := string(data)
	var errs []error
	for _, required := range []struct {
		kind  string
		value string
	}{
		{"runtime owner", "QueryEngine"},
		{"runtime owner", "projectGraphQueryKernel"},
	} {
		if !strings.Contains(text, required.value) {
			errs = append(errs, fmt.Errorf("%s: missing required %s %q",
				displayPath(root, path), required.kind, required.value))
		}
	}
	const architecturePath = "docs/architecture/runtime/query-engine.md"
	if !hasLocalMarkdownDestination(data, architecturePath) {
		errs = append(errs, fmt.Errorf("%s: missing required runtime architecture link %q",
			displayPath(root, path), architecturePath))
	}

	normalized := strings.Join(strings.Fields(text), " ")
	for _, retired := range []string{
		"imperative agent loop, not graph-based",
		"`engine/query.go` remains the production loop authority",
	} {
		if strings.Contains(normalized, retired) {
			errs = append(errs, fmt.Errorf("%s: contains retired runtime ownership claim %q",
				displayPath(root, path), retired))
		}
	}
	return errs
}

func validateLocalLinkLabels(root, source string, data []byte) []error {
	var errs []error
	text := string(data)
	for _, match := range labeledLinkRE.FindAllStringSubmatchIndex(text, -1) {
		label := strings.Trim(strings.TrimSpace(text[match[2]:match[3]]), "`")
		raw := text[match[4]:match[5]]
		destination, _, local := parseDestination(raw)
		if !local || !strings.HasSuffix(strings.ToLower(label), ".md") {
			continue
		}
		target, err := resolveTarget(root, source, destination)
		if err != nil {
			continue // The main link validator reports the authoritative error.
		}
		labelPath := filepath.ToSlash(filepath.Clean(filepath.FromSlash(label)))
		if !strings.Contains(labelPath, "/") {
			if labelPath == filepath.Base(target) {
				continue
			}
		} else {
			destinationPath := filepath.ToSlash(filepath.Clean(filepath.FromSlash(destination)))
			targetRootPath := displayPath(root, target)
			targetDocsPath := strings.TrimPrefix(targetRootPath, "docs/")
			if labelPath == destinationPath || labelPath == targetRootPath || labelPath == targetDocsPath {
				continue
			}
		}
		line := 1 + strings.Count(text[:match[0]], "\n")
		errs = append(errs, fmt.Errorf("%s:%d: markdown link label %q does not match target path %q",
			displayPath(root, source), line, label, displayPath(root, target)))
	}
	return errs
}

func collectMarkdown(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		files = append(files, abs)
		return nil
	})
	sort.Strings(files)
	return files, err
}

func parseDestination(raw string) (destination, fragment string, local bool) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "<") {
		if end := strings.Index(raw, ">"); end > 0 {
			raw = raw[1:end]
		}
	} else if fields := strings.Fields(raw); len(fields) > 0 {
		raw = fields[0]
	}
	if raw == "" {
		return "", "", false
	}
	if strings.HasPrefix(raw, "#") {
		fragment := strings.TrimPrefix(raw, "#")
		return "", fragment, fragment != ""
	}
	lower := strings.ToLower(raw)
	for _, prefix := range []string{"http://", "https://", "mailto:", "data:", "app://"} {
		if strings.HasPrefix(lower, prefix) {
			return "", "", false
		}
	}
	pathPart, fragment, _ := strings.Cut(raw, "#")
	pathPart, _, _ = strings.Cut(pathPart, "?")
	unescaped, err := url.PathUnescape(pathPart)
	if err != nil {
		return pathPart, fragment, true
	}
	return unescaped, fragment, true
}

func resolveTarget(root, source, destination string) (string, error) {
	if destination == "" {
		return "", errors.New("empty local link target")
	}
	var target string
	if filepath.IsAbs(destination) {
		target = filepath.Clean(destination)
	} else {
		target = filepath.Clean(filepath.Join(filepath.Dir(source), filepath.FromSlash(destination)))
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("local link escapes repository: %s", destination)
	}
	info, err := statConfined(root, target)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("local link target does not exist: %s", destination)
		}
		return "", fmt.Errorf("local link target is not confined to repository: %s: %w", destination, err)
	}
	if info.IsDir() {
		readme := filepath.Join(target, "README.md")
		if _, err := statConfined(root, readme); err != nil {
			return "", fmt.Errorf("linked directory has no README.md: %s", destination)
		}
		target = readme
	}
	return target, nil
}

func validateAnchor(root, target, fragment string, headings map[string]map[string]struct{}, lines map[string][]string) error {
	decoded, err := url.PathUnescape(fragment)
	if err == nil {
		fragment = decoded
	}
	if match := lineAnchorRE.FindStringSubmatch(fragment); match != nil {
		fileLines, ok := lines[target]
		if !ok {
			fileLines, err = readLines(root, target)
			if err != nil {
				return err
			}
			lines[target] = fileLines
		}
		start, _ := strconv.Atoi(match[1])
		end := start
		if match[2] != "" {
			end, _ = strconv.Atoi(match[2])
		}
		if start < 1 || end < start || end > len(fileLines) {
			return fmt.Errorf("line anchor #%s is outside %s (1-%d)", fragment, filepath.ToSlash(target), len(fileLines))
		}
		if strings.TrimSpace(fileLines[start-1]) == "" {
			return fmt.Errorf("line anchor #%s lands on a blank line in %s", fragment, filepath.ToSlash(target))
		}
		return nil
	}
	if !strings.EqualFold(filepath.Ext(target), ".md") {
		return nil
	}
	targetHeadings, ok := headings[target]
	if !ok {
		targetHeadings, err = markdownHeadings(root, target)
		if err != nil {
			return err
		}
		headings[target] = targetHeadings
	}
	if _, ok := targetHeadings[fragment]; !ok {
		return fmt.Errorf("markdown anchor #%s does not exist in %s", fragment, filepath.ToSlash(target))
	}
	return nil
}

func readLines(root, path string) ([]string, error) {
	data, err := readFileConfined(root, path)
	if err != nil {
		return nil, err
	}
	var lines []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	buffer := make([]byte, 64*1024)
	scanner.Buffer(buffer, 4*1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines, scanner.Err()
}

func readFileConfined(root, path string) ([]byte, error) {
	rel, err := confinedRelativePath(root, path)
	if err != nil {
		return nil, err
	}
	rootDir, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open repository root: %w", err)
	}
	defer rootDir.Close()
	data, err := rootDir.ReadFile(rel)
	if err != nil {
		return nil, fmt.Errorf("read path confined to repository root %s: %w", path, err)
	}
	return data, nil
}

func statConfined(root, path string) (os.FileInfo, error) {
	rel, err := confinedRelativePath(root, path)
	if err != nil {
		return nil, err
	}
	rootDir, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open repository root: %w", err)
	}
	defer rootDir.Close()
	return rootDir.Stat(rel)
}

func confinedRelativePath(root, path string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve repository root: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve path %s: %w", path, err)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes repository root: %s", path)
	}
	return rel, nil
}

func markdownHeadings(root, path string) (map[string]struct{}, error) {
	lines, err := readLines(root, path)
	if err != nil {
		return nil, err
	}
	headings := make(map[string]struct{})
	counts := make(map[string]int)
	for _, line := range lines {
		match := headingRE.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		base := githubSlug(match[1])
		if base == "" {
			continue
		}
		slug := base
		if count := counts[base]; count > 0 {
			slug = fmt.Sprintf("%s-%d", base, count)
		}
		counts[base]++
		headings[slug] = struct{}{}
	}
	return headings, nil
}

func githubSlug(text string) string {
	text = htmlTagRE.ReplaceAllString(text, "")
	text = strings.ToLower(strings.TrimSpace(text))
	var b strings.Builder
	lastDash := false
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			b.WriteRune(r)
			lastDash = false
		case unicode.IsSpace(r) || r == '-':
			if b.Len() > 0 && !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func walkGraph(start string, graph map[string]map[string]struct{}) map[string]struct{} {
	seen := map[string]struct{}{start: {}}
	queue := []string{start}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for next := range graph[current] {
			if _, ok := seen[next]; ok {
				continue
			}
			seen[next] = struct{}{}
			queue = append(queue, next)
		}
	}
	return seen
}

func displayPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}
