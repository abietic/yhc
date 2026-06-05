package promptctx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ClaudeMdFile represents a discovered CLAUDE.md file.
type ClaudeMdFile struct {
	Path    string
	Content string
	Source  string // "project", "project-dot-claude", "user", "parent"
}

// cacheEntry holds a cached file's content and metadata for staleness detection.
type cacheEntry struct {
	content string
	modTime time.Time
	size    int64
}

// ClaudeMdCache provides simple file-content caching to avoid re-reading files
// on every turn. Entries are invalidated when the file modification time changes.
type ClaudeMdCache struct {
	mu      sync.RWMutex
	entries map[string]*cacheEntry
}

// NewClaudeMdCache creates a new empty cache.
func NewClaudeMdCache() *ClaudeMdCache {
	return &ClaudeMdCache{
		entries: make(map[string]*cacheEntry),
	}
}

// Get retrieves a cached file content. Returns the content and true if the
// cached entry is still valid (file mod time unchanged), or empty string and
// false if the cache is stale or has no entry.
func (c *ClaudeMdCache) Get(path string) (string, bool) {
	c.mu.RLock()
	entry, ok := c.entries[path]
	c.mu.RUnlock()

	if !ok {
		return "", false
	}

	info, err := os.Stat(path)
	if err != nil {
		// File gone — remove from cache
		c.mu.Lock()
		delete(c.entries, path)
		c.mu.Unlock()
		return "", false
	}

	if info.ModTime().Equal(entry.modTime) && info.Size() == entry.size {
		return entry.content, true
	}

	// Stale
	c.mu.Lock()
	delete(c.entries, path)
	c.mu.Unlock()
	return "", false
}

// Set stores a file's content in the cache along with its current stat info.
func (c *ClaudeMdCache) Set(path, content string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}

	c.mu.Lock()
	c.entries[path] = &cacheEntry{
		content: content,
		modTime: info.ModTime(),
		size:    info.Size(),
	}
	c.mu.Unlock()
}

// Invalidate removes a single entry from the cache.
func (c *ClaudeMdCache) Invalidate(path string) {
	c.mu.Lock()
	delete(c.entries, path)
	c.mu.Unlock()
}

// Clear removes all entries from the cache.
func (c *ClaudeMdCache) Clear() {
	c.mu.Lock()
	c.entries = make(map[string]*cacheEntry)
	c.mu.Unlock()
}

// defaultCache is a package-level cache used by the convenience functions.
var defaultCache = NewClaudeMdCache()

// DiscoverClaudeMds finds all applicable CLAUDE.md files for the given working
// directory. Files are returned in priority order (lowest to highest):
//
//  1. User home: ~/.claude/CLAUDE.md
//  2. Parent directories: walking from root down to CWD (for monorepo support)
//  3. Project root .claude dir: <cwd>/.claude/CLAUDE.md
//  4. Project root: <cwd>/CLAUDE.md
//
// Missing files are silently skipped.
func DiscoverClaudeMds(cwd string) ([]ClaudeMdFile, error) {
	return DiscoverClaudeMdsWithCache(cwd, defaultCache)
}

// DiscoverClaudeMdsWithCache is like DiscoverClaudeMds but uses a provided cache.
func DiscoverClaudeMdsWithCache(cwd string, cache *ClaudeMdCache) ([]ClaudeMdFile, error) {
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("resolving cwd: %w", err)
	}

	var files []ClaudeMdFile

	// 1. User home: ~/.claude/CLAUDE.md
	if home, err := os.UserHomeDir(); err == nil {
		userPath := filepath.Join(home, ".claude", "CLAUDE.md")
		if f := readClaudeMdFile(userPath, "user", cache); f != nil {
			files = append(files, *f)
		}
	}

	// 2. Parent directories: walk from root toward CWD.
	// Collect dirs from CWD up to root, then reverse to walk root-to-CWD.
	parentDirs := collectParentDirs(absCwd)
	for _, dir := range parentDirs {
		// CLAUDE.md in parent dir
		parentPath := filepath.Join(dir, "CLAUDE.md")
		if f := readClaudeMdFile(parentPath, "parent", cache); f != nil {
			files = append(files, *f)
		}
		// .claude/CLAUDE.md in parent dir
		parentDotPath := filepath.Join(dir, ".claude", "CLAUDE.md")
		if f := readClaudeMdFile(parentDotPath, "parent", cache); f != nil {
			files = append(files, *f)
		}
	}

	// 3. Project .claude dir: <cwd>/.claude/CLAUDE.md
	dotClaudePath := filepath.Join(absCwd, ".claude", "CLAUDE.md")
	if f := readClaudeMdFile(dotClaudePath, "project-dot-claude", cache); f != nil {
		files = append(files, *f)
	}

	// 4. Project root: <cwd>/CLAUDE.md (highest priority — loaded last)
	projectPath := filepath.Join(absCwd, "CLAUDE.md")
	if f := readClaudeMdFile(projectPath, "project", cache); f != nil {
		files = append(files, *f)
	}

	return files, nil
}

// DiscoverAgentsMds finds AGENTS.md files (and all .md files) in the
// .claude/agents/ directory relative to cwd. This mirrors the reference
// implementation's loadMarkdownFilesForSubdir("agents", cwd).
func DiscoverAgentsMds(cwd string) ([]ClaudeMdFile, error) {
	return DiscoverAgentsMdsWithCache(cwd, defaultCache)
}

// DiscoverAgentsMdsWithCache is like DiscoverAgentsMds but uses a provided cache.
func DiscoverAgentsMdsWithCache(cwd string, cache *ClaudeMdCache) ([]ClaudeMdFile, error) {
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("resolving cwd: %w", err)
	}

	agentsDir := filepath.Join(absCwd, ".claude", "agents")
	entries, err := os.ReadDir(agentsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading agents dir: %w", err)
	}

	var files []ClaudeMdFile
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		fullPath := filepath.Join(agentsDir, entry.Name())
		if f := readClaudeMdFile(fullPath, "agent", cache); f != nil {
			files = append(files, *f)
		}
	}
	return files, nil
}

// LoadClaudeMdContent loads and concatenates CLAUDE.md content in priority order.
// Content from each file is separated by clear section markers.
func LoadClaudeMdContent(cwd string) (string, error) {
	return LoadClaudeMdContentWithCache(cwd, defaultCache)
}

// LoadClaudeMdContentWithCache is like LoadClaudeMdContent but uses a provided cache.
func LoadClaudeMdContentWithCache(cwd string, cache *ClaudeMdCache) (string, error) {
	files, err := DiscoverClaudeMdsWithCache(cwd, cache)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", nil
	}
	return FormatClaudeMdContent(files), nil
}

// FormatClaudeMdContent formats discovered CLAUDE.md files into a single string
// with clear section separators, suitable for inclusion in a system prompt.
func FormatClaudeMdContent(files []ClaudeMdFile) string {
	if len(files) == 0 {
		return ""
	}

	const header = "Codebase and user instructions are shown below. Be sure to adhere to these instructions. IMPORTANT: These instructions OVERRIDE any default behavior and you MUST follow them exactly as written."

	var sections []string
	for _, f := range files {
		trimmed := strings.TrimSpace(f.Content)
		if trimmed == "" {
			continue
		}
		desc := sourceDescription(f.Source)
		sections = append(sections, fmt.Sprintf("Contents of %s%s:\n\n%s", f.Path, desc, trimmed))
	}

	if len(sections) == 0 {
		return ""
	}

	return header + "\n\n" + strings.Join(sections, "\n\n")
}

// ComposeSystemPromptWithClaudeMd composes the full system prompt by inserting
// CLAUDE.md content between the base prompt and dynamic context. This extends
// the existing ComposeSystemPrompt with CLAUDE.md awareness.
func ComposeSystemPromptWithClaudeMd(base, appendPrompt, claudeMdContent string, userContext, systemContext map[string]string) string {
	sections := make([]string, 0, 5)
	if trimmed := strings.TrimSpace(base); trimmed != "" {
		sections = append(sections, trimmed)
	}
	if trimmed := strings.TrimSpace(claudeMdContent); trimmed != "" {
		sections = append(sections, trimmed)
	}
	if rendered := renderContextBlock("User context", userContext); rendered != "" {
		sections = append(sections, rendered)
	}
	if rendered := renderContextBlock("System context", systemContext); rendered != "" {
		sections = append(sections, rendered)
	}
	if trimmed := strings.TrimSpace(appendPrompt); trimmed != "" {
		sections = append(sections, trimmed)
	}
	return strings.Join(sections, "\n\n")
}

// --- Internal helpers ---

// collectParentDirs returns directories from root to CWD (exclusive of CWD).
// This gives the "parent directories" in root-to-leaf order for consistent
// priority (deeper = higher priority = loaded later).
func collectParentDirs(absCwd string) []string {
	var dirs []string
	dir := filepath.Dir(absCwd)
	for dir != absCwd {
		dirs = append(dirs, dir)
		absCwd = dir
		dir = filepath.Dir(dir)
	}
	// dirs is CWD-to-root; reverse to root-to-CWD
	for i, j := 0, len(dirs)-1; i < j; i, j = i+1, j-1 {
		dirs[i], dirs[j] = dirs[j], dirs[i]
	}
	return dirs
}

// readClaudeMdFile attempts to read a single CLAUDE.md file. Returns nil if the
// file does not exist or is empty. Uses the cache when available.
func readClaudeMdFile(path string, source string, cache *ClaudeMdCache) *ClaudeMdFile {
	if cache != nil {
		if content, ok := cache.Get(path); ok {
			if strings.TrimSpace(content) == "" {
				return nil
			}
			return &ClaudeMdFile{
				Path:    path,
				Content: content,
				Source:  source,
			}
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	content := string(data)
	if cache != nil {
		cache.Set(path, content)
	}

	if strings.TrimSpace(content) == "" {
		return nil
	}

	return &ClaudeMdFile{
		Path:    path,
		Content: content,
		Source:  source,
	}
}

// sourceDescription returns a human-readable description for each source type.
func sourceDescription(source string) string {
	switch source {
	case "project":
		return " (project instructions, checked into the codebase)"
	case "project-dot-claude":
		return " (project instructions, checked into the codebase)"
	case "user":
		return " (user's private global instructions for all projects)"
	case "parent":
		return " (project instructions from parent directory)"
	case "agent":
		return " (agent definition)"
	default:
		return ""
	}
}
