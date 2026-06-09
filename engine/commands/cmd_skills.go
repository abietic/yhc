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
func executeSkills(ctx *CommandContext, args string) (*CommandResult, error) {
	registry := getSkillRegistry(ctx)
	if registry == nil {
		return &CommandResult{Output: "No skill registry available."}, nil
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

	// Sort by name for stable output.
	sort.Slice(skillList, func(i, j int) bool {
		return skillList[i].Name < skillList[j].Name
	})

	var sb strings.Builder
	if args != "" {
		sb.WriteString(fmt.Sprintf("Skills matching %q (%d):\n\n", args, len(skillList)))
	} else {
		sb.WriteString(fmt.Sprintf("Available skills (%d):\n\n", len(skillList)))
	}

	for _, s := range skillList {
		sb.WriteString(fmt.Sprintf("  %-20s", s.Name))
		if s.Description != "" {
			sb.WriteString("  " + s.Description)
		}
		sb.WriteString("\n")
		if len(s.Tags) > 0 {
			sb.WriteString(fmt.Sprintf("  %-20s  tags: %s\n", "", strings.Join(s.Tags, ", ")))
		}
	}

	sb.WriteString("\nSkills are invoked automatically by the agent through the Skill tool.")
	return &CommandResult{Output: sb.String()}, nil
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
