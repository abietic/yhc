package commands

import (
	"fmt"
	"sort"
	"strings"

	"github.com/abietic/yhc/engine/skills"
)

// executeSkills implements /skills — list available skills.
// Mirrors reference commands/skills.tsx.
//
// Usage:
//
//	/skills            → list all skills
//	/skills <query>    → search skills by name/description
//	/skills <name>     → show detail for exact skill name match
func executeSkills(ctx *CommandContext, args string) (*CommandResult, error) {
	registry := getSkillRegistry(ctx)
	if registry == nil {
		return &CommandResult{Output: "No skill registry available."}, nil
	}

	// If args match an exact skill name, show detail view.
	if args != "" {
		if detail, ok := registry.Get(args); ok && detail != nil {
			return &CommandResult{Output: formatSkillDetail(detail)}, nil
		}
	}

	var skillList []*skills.Skill
	if args == "" {
		skillList = registry.List()
	} else {
		skillList = registry.Search(args)
	}

	if len(skillList) == 0 {
		if args != "" {
			return &CommandResult{Output: fmt.Sprintf("No skills matching %q.", args)}, nil
		}
		return &CommandResult{Output: "No skills registered.\n\nAdd skills in .claude/skills/ as .md files with YAML frontmatter."}, nil
	}

	// If search returns exactly one result, show detail.
	if len(skillList) == 1 {
		return &CommandResult{Output: formatSkillDetail(skillList[0])}, nil
	}

	// Sort by name for stable output.
	sort.Slice(skillList, func(i, j int) bool {
		return skillList[i].Name < skillList[j].Name
	})

	var sb strings.Builder
	if args != "" {
		fmt.Fprintf(&sb, "Skills matching %q (%d):\n\n", args, len(skillList))
	} else {
		fmt.Fprintf(&sb, "Available skills (%d):\n\n", len(skillList))
	}

	for _, s := range skillList {
		fmt.Fprintf(&sb, "  %-20s", s.Name)
		if s.Description != "" {
			sb.WriteString("  " + s.Description)
		}
		sb.WriteString("\n")
		if len(s.Tags) > 0 {
			fmt.Fprintf(&sb, "  %-20s  tags: %s\n", "", strings.Join(s.Tags, ", "))
		}
	}

	sb.WriteString("\nSkills are invoked automatically by the agent through the Skill tool.")
	sb.WriteString("\nUse /skills <name> to see details for a specific skill.")
	return &CommandResult{Output: sb.String()}, nil
}

func formatSkillDetail(s *skills.Skill) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Skill: %s\n", s.Name)
	if s.Description != "" {
		fmt.Fprintf(&sb, "Description: %s\n", s.Description)
	}
	if len(s.Tags) > 0 {
		fmt.Fprintf(&sb, "Tags: %s\n", strings.Join(s.Tags, ", "))
	}
	if s.FilePath != "" {
		fmt.Fprintf(&sb, "File: %s\n", s.FilePath)
	}
	if len(s.Args) > 0 {
		sb.WriteString("Arguments:\n")
		for _, arg := range s.Args {
			req := ""
			if arg.Required {
				req = " (required)"
			}
			fmt.Fprintf(&sb, "  {{%s}}%s", arg.Name, req)
			if arg.Description != "" {
				fmt.Fprintf(&sb, " — %s", arg.Description)
			}
			sb.WriteString("\n")
		}
	}
	sb.WriteString("\nContent preview:\n")
	content := s.Content
	if len(content) > 500 {
		content = content[:500] + "\n...(truncated, use Skill tool for full content)"
	}
	sb.WriteString(content)
	return sb.String()
}

// getSkillRegistry tries to get the skill registry from the engine or falls back
// to the global DefaultSkillRegistry in the tools package.
func getSkillRegistry(ctx *CommandContext) *skills.SkillRegistry {
	if ctx.Engine != nil {
		if eng, ok := ctx.Engine.(interface{ GetSkillRegistry() *skills.SkillRegistry }); ok {
			if r := eng.GetSkillRegistry(); r != nil {
				return r
			}
		}
	}
	// Fallback: try the global registry used by the Skill tool.
	if ctx.Extra != nil {
		if r, ok := ctx.Extra["skill_registry"].(*skills.SkillRegistry); ok {
			return r
		}
	}
	return nil
}
