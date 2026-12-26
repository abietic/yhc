package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/commands"
)

// Keep the runtime registry out of the lightweight docs-check executable.
func TestCurrentCommandReferences(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	files, err := collectDocuments(filepath.Join(root, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	// Restrict the extra pages to published entrypoints and team skills.
	// Acceptance fixtures also document unrelated HTTP routes such as /login.
	extra, err := trackedDocuments(t.Context(), root, ":(glob)*.md", ".github/*.md",
		".agents/skills", "webui/README.md", ":(glob)desktop/*/README.md")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, extra...)

	registry := commands.NewRegistry()
	commands.RegisterDefaults(registry)
	runCLI := regexp.MustCompile(`\bgo\s+run\s+\./cmd/([a-zA-Z0-9_-]+)\b`)
	const catalog = "docs/architecture/capabilities/commands.md"
	const section = "已移除命令的兼容处理"
	for _, path := range files {
		if !isMarkdown(path) {
			continue
		}
		data, err := readFileConfined(root, path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.ToSlash(displayPath(root, path))
		if strings.HasPrefix(name, "docs/") {
			status := statusRE.FindSubmatch(data)
			if len(status) != 2 || (string(status[1]) != "current" && string(status[1]) != "verification") {
				continue
			}
		}
		text := string(data)
		for _, match := range runCLI.FindAllStringSubmatch(text, -1) {
			if _, err := os.Stat(filepath.Join(root, "cmd", match[1], "main.go")); err != nil {
				t.Errorf("%s: no CLI entrypoint for %q: %v", name, match[0], err)
			}
		}
		if name == catalog {
			before, guide, found := strings.Cut(text, "## "+section)
			if !found {
				t.Fatalf("%s: missing migration table", name)
			}
			// Only the old-input column may name retired commands. Check the
			// suggested replacements just like examples in the rest of the page.
			var old, rest strings.Builder
			rest.WriteString(before)
			for line := range strings.Lines(guide) {
				if strings.HasPrefix(line, "| `/") {
					cell, replacement, _ := strings.Cut(line[1:], "|")
					old.WriteString(cell)
					line = replacement
				}
				rest.WriteString(line)
			}
			text = rest.String()
			for _, retired := range registry.ListRemoved() {
				for _, key := range append([]string{retired.Name}, retired.Aliases...) {
					if !strings.Contains(old.String(), "`/"+key+"`") {
						t.Errorf("%s: missing migration guidance for /%s", name, key)
					}
				}
			}
		}
		// A link to the migration table explicitly identifies an old name.
		text = labeledLinkRE.ReplaceAllStringFunc(text, func(link string) string {
			target, fragment, local := parseDestination(labeledLinkRE.FindStringSubmatch(link)[2])
			if local && fragment == section && filepath.Join(filepath.Dir(path), target) == filepath.Join(root, catalog) {
				return ""
			}
			return link
		})
		for _, match := range commandMention.FindAllStringSubmatchIndex(text, -1) {
			key := text[match[2]:match[3]]
			if registry.GetRemoved(key) != nil {
				t.Errorf("%s:%d: /%s was removed, use a supported example or link to the migration table",
					name, 1+strings.Count(text[:match[2]], "\n"), key)
			}
		}
	}
}

// Include unquoted prose and shell examples. Keep path and namespace suffixes
// in the token so /session/path and /plugin:run cannot match shorter names.
var commandMention = regexp.MustCompile("(?m)(?:^|[\\s`'\"(（，。、：])/([a-zA-Z][a-zA-Z0-9_:/-]*(?:\\.[a-zA-Z0-9_-]+)*)")

func TestCommandMentions(t *testing.T) {
	for _, example := range []string{"`/mode`", "输入 /mode plan", "切换：/mode。", "yhc exec '/mode'", "操作\n/mode"} {
		if match := commandMention.FindStringSubmatch(example); len(match) != 2 || match[1] != "mode" {
			t.Errorf("missing /mode in %q", example)
		}
	}
	for _, example := range []string{"`/model`", "`/session/path`", "`/plugin:run`", "GET /auth/login", "src/mode.go", "`/mode.go`"} {
		if match := commandMention.FindStringSubmatch(example); len(match) == 2 {
			switch match[1] {
			case "mode", "session", "plugin", "login":
				t.Errorf("misread %q as /%s", example, match[1])
			}
		}
	}
}

func TestSkillMigrationLinks(t *testing.T) {
	for skill, pages := range map[string][]string{
		"write-docs":      {"STATUS", "REMAINING", "PLAN"},
		"migration-slice": {"PLAN", "REMAINING"},
	} {
		data, err := os.ReadFile(filepath.Join("../../.agents/skills", skill, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, page := range pages {
			if !hasLocalMarkdownDestination(data, "../../../docs/migration/"+page+".md") {
				t.Errorf("%s: missing link to migration/%s.md", skill, page)
			}
		}
	}
}
