package commands

import (
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/permission"
)

func executePermissions(ctx *CommandContext, args string) (*CommandResult, error) {
	fields := append([]string(nil), ctx.Args...)
	if len(fields) == 0 {
		fields, _ = tokenize(strings.TrimSpace(args))
	}

	// Subcommand dispatch
	if len(fields) > 0 {
		switch strings.ToLower(fields[0]) {
		case "add":
			return permissionsAdd(ctx.CWD, fields[1:])
		case "remove", "rm":
			return permissionsRemove(ctx.CWD, fields[1:])
		default:
			return &CommandResult{Output: permissionsUsage()}, nil
		}
	}

	// Default: list all rules
	return permissionsList(ctx.CWD)
}

func permissionsList(cwd string) (*CommandResult, error) {
	rules, err := permission.LoadPermissionRules(cwd)
	if err != nil {
		return &CommandResult{Output: fmt.Sprintf("Error loading rules: %v", err)}, nil
	}

	if len(rules) == 0 {
		return &CommandResult{Output: "No permission rules configured.\n\nUse /permissions add <allow|deny|ask> \"Rule\" to add rules."}, nil
	}

	// Group by action
	var allow, deny, ask []permission.PermissionRule
	for _, r := range rules {
		switch r.Action {
		case permission.ActionAllow:
			allow = append(allow, r)
		case permission.ActionDeny:
			deny = append(deny, r)
		case permission.ActionAsk:
			ask = append(ask, r)
		}
	}

	var sb strings.Builder
	sb.WriteString("Permission Rules\n")
	sb.WriteString("================\n\n")

	writeRuleSection(&sb, "Allow", allow)
	writeRuleSection(&sb, "Deny", deny)
	writeRuleSection(&sb, "Ask", ask)

	fmt.Fprintf(&sb, "Total: %d rule(s)\n", len(rules))

	return &CommandResult{Output: sb.String()}, nil
}

func writeRuleSection(sb *strings.Builder, label string, rules []permission.PermissionRule) {
	fmt.Fprintf(sb, "%s (%d):\n", label, len(rules))
	if len(rules) == 0 {
		sb.WriteString("  (none)\n")
	}
	for _, r := range rules {
		ruleStr := permission.FormatRuleString(r.ToolName, r.InputPattern)
		fmt.Fprintf(sb, "  %-40s [%s]\n", ruleStr, sourceLabel(r.Source))
	}
	sb.WriteString("\n")
}

func sourceLabel(source string) string {
	switch source {
	case permission.SourceProject:
		return "project"
	case permission.SourceLocal:
		return "local"
	case permission.SourceUser:
		return "user"
	default:
		return source
	}
}

// permissionsAdd handles "/permissions add <action> <rule> [--user|--project|--local]"
func permissionsAdd(cwd string, args []string) (*CommandResult, error) {
	if len(args) < 2 {
		return &CommandResult{Output: "Usage: /permissions add <allow|deny|ask> \"Rule\"\n\nExample: /permissions add allow \"Bash(npm *)\" --local"}, nil
	}

	action, err := parsePermAction(args[0])
	if err != nil {
		return &CommandResult{Output: err.Error()}, nil
	}

	// Collect rule and destination flag
	var rule string
	dest := permission.DestLocalSettings
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--user":
			dest = permission.DestUserSettings
		case "--project":
			dest = permission.DestProjectSettings
		case "--local":
			dest = permission.DestLocalSettings
		default:
			rule = strings.Trim(args[i], "\"'")
		}
	}
	if rule == "" {
		return &CommandResult{Output: "Missing rule. Usage: /permissions add <allow|deny|ask> \"Rule\""}, nil
	}

	if err := permission.PersistPermissionRules(cwd, []string{rule}, action, dest); err != nil {
		return &CommandResult{Output: fmt.Sprintf("Error adding rule: %v", err)}, nil
	}

	return &CommandResult{Output: fmt.Sprintf("Added %s rule: %s (to %s settings)", action, rule, dest)}, nil
}

// permissionsRemove handles "/permissions remove <action> <rule> [--user|--project|--local]"
func permissionsRemove(cwd string, args []string) (*CommandResult, error) {
	if len(args) < 2 {
		return &CommandResult{Output: "Usage: /permissions remove <allow|deny|ask> \"Rule\""}, nil
	}

	action, err := parsePermAction(args[0])
	if err != nil {
		return &CommandResult{Output: err.Error()}, nil
	}

	var rule string
	dest := permission.DestLocalSettings
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--user":
			dest = permission.DestUserSettings
		case "--project":
			dest = permission.DestProjectSettings
		case "--local":
			dest = permission.DestLocalSettings
		default:
			rule = strings.Trim(args[i], "\"'")
		}
	}
	if rule == "" {
		return &CommandResult{Output: "Missing rule. Usage: /permissions remove <allow|deny|ask> \"Rule\""}, nil
	}

	if err := permission.RemovePermissionRules(cwd, []string{rule}, action, dest); err != nil {
		return &CommandResult{Output: fmt.Sprintf("Error removing rule: %v", err)}, nil
	}

	return &CommandResult{Output: fmt.Sprintf("Removed %s rule: %s (from %s settings)", action, rule, dest)}, nil
}

func parsePermAction(s string) (permission.PermissionAction, error) {
	switch strings.ToLower(s) {
	case "allow":
		return permission.ActionAllow, nil
	case "deny":
		return permission.ActionDeny, nil
	case "ask":
		return permission.ActionAsk, nil
	default:
		return "", fmt.Errorf("invalid action %q; must be: allow, deny, or ask", s)
	}
}

func permissionsUsage() string {
	return `Usage:
  /permissions                                    List all rules
  /permissions add <allow|deny|ask> "Rule"        Add a rule
  /permissions remove <allow|deny|ask> "Rule"     Remove a rule

Options:
  --user      Write to user settings (~/.claude/settings.json)
  --project   Write to project settings (.claude/settings.json)
  --local     Write to local settings (.claude/settings.local.json) [default]

Examples:
  /permissions add allow "Bash(npm *)"
  /permissions add deny "Bash(rm -rf *)" --project
  /permissions remove allow "Read"`
}
