package permission

import (
	"regexp"
	"strings"
)

// SecurityAnalysis represents the result of analyzing a shell command for
// security-relevant constructs. It identifies pipes, redirections, background
// operations, heredocs, and other risk factors that may require user confirmation.
type SecurityAnalysis struct {
	// HasRedirection is true if the command contains output redirections (>, >>).
	HasRedirection bool
	// RedirectionTargets contains the file paths targeted by output redirections.
	RedirectionTargets []string
	// HasPipes is true if the command contains pipe operators (|).
	HasPipes bool
	// HasBackgroundOps is true if the command contains background operators (&).
	HasBackgroundOps bool
	// HasHeredoc is true if the command contains heredoc constructs (<<).
	HasHeredoc bool
	// SubCommands contains the individual commands split by operators.
	SubCommands []string
	// RiskFactors describes detected security concerns in human-readable form.
	RiskFactors []string
}

// sensitivePaths contains path prefixes and patterns considered sensitive for
// write operations via redirections.
var sensitivePaths = []string{
	"/etc/",
	"/usr/",
	"/bin/",
	"/sbin/",
	"/boot/",
	"/sys/",
	"/proc/",
	"/dev/",
	"/var/log/",
	"/root/",
	"/home/",
}

// sensitiveFilePatterns matches individual sensitive files.
var sensitiveFilePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?:^|/)\.bashrc$`),
	regexp.MustCompile(`(?:^|/)\.bash_profile$`),
	regexp.MustCompile(`(?:^|/)\.profile$`),
	regexp.MustCompile(`(?:^|/)\.zshrc$`),
	regexp.MustCompile(`(?:^|/)\.ssh/`),
	regexp.MustCompile(`(?:^|/)\.env$`),
	regexp.MustCompile(`(?:^|/)\.gitconfig$`),
	regexp.MustCompile(`(?:^|/)passwd$`),
	regexp.MustCompile(`(?:^|/)shadow$`),
	regexp.MustCompile(`(?:^|/)sudoers$`),
	regexp.MustCompile(`(?:^|/)crontab$`),
	regexp.MustCompile(`(?:^|/)authorized_keys$`),
	regexp.MustCompile(`(?:^|/)id_rsa`),
	regexp.MustCompile(`(?:^|/)id_ed25519`),
}

// SplitCommands splits a shell command string into individual sub-commands,
// separating by &&, ||, ;, and | operators. It respects quoted strings and
// nested constructs (parentheses, backticks, $()) so operators inside them
// are not treated as separators.
//
// This is a security-oriented split: the goal is to enumerate all commands
// that will actually execute, so each can be checked independently.
func SplitCommands(command string) []string {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil
	}

	var commands []string
	var current strings.Builder
	i := 0
	n := len(command)

	for i < n {
		ch := command[i]

		// Handle single-quoted strings (no escape inside)
		if ch == '\'' {
			current.WriteByte(ch)
			i++
			for i < n && command[i] != '\'' {
				current.WriteByte(command[i])
				i++
			}
			if i < n {
				current.WriteByte(command[i])
				i++
			}
			continue
		}

		// Handle double-quoted strings (backslash escape)
		if ch == '"' {
			current.WriteByte(ch)
			i++
			for i < n && command[i] != '"' {
				if command[i] == '\\' && i+1 < n {
					current.WriteByte(command[i])
					i++
					current.WriteByte(command[i])
					i++
					continue
				}
				current.WriteByte(command[i])
				i++
			}
			if i < n {
				current.WriteByte(command[i])
				i++
			}
			continue
		}

		// Handle backslash escape outside quotes
		if ch == '\\' && i+1 < n {
			current.WriteByte(ch)
			i++
			current.WriteByte(command[i])
			i++
			continue
		}

		// Handle $(...) command substitution - don't split inside
		if ch == '$' && i+1 < n && command[i+1] == '(' {
			depth := 0
			current.WriteByte(ch)
			i++
			current.WriteByte(command[i])
			i++
			depth++
			for i < n && depth > 0 {
				if command[i] == '(' {
					depth++
				} else if command[i] == ')' {
					depth--
				} else if command[i] == '\'' {
					current.WriteByte(command[i])
					i++
					for i < n && command[i] != '\'' {
						current.WriteByte(command[i])
						i++
					}
				} else if command[i] == '"' {
					current.WriteByte(command[i])
					i++
					for i < n && command[i] != '"' {
						if command[i] == '\\' && i+1 < n {
							current.WriteByte(command[i])
							i++
						}
						current.WriteByte(command[i])
						i++
					}
				}
				if i < n {
					current.WriteByte(command[i])
					i++
				}
			}
			continue
		}

		// Handle backtick command substitution - don't split inside
		if ch == '`' {
			current.WriteByte(ch)
			i++
			for i < n && command[i] != '`' {
				if command[i] == '\\' && i+1 < n {
					current.WriteByte(command[i])
					i++
				}
				current.WriteByte(command[i])
				i++
			}
			if i < n {
				current.WriteByte(command[i])
				i++
			}
			continue
		}

		// Handle parentheses (subshells) - don't split inside
		if ch == '(' {
			depth := 1
			current.WriteByte(ch)
			i++
			for i < n && depth > 0 {
				if command[i] == '(' {
					depth++
				} else if command[i] == ')' {
					depth--
				} else if command[i] == '\'' {
					current.WriteByte(command[i])
					i++
					for i < n && command[i] != '\'' {
						current.WriteByte(command[i])
						i++
					}
				} else if command[i] == '"' {
					current.WriteByte(command[i])
					i++
					for i < n && command[i] != '"' {
						if command[i] == '\\' && i+1 < n {
							current.WriteByte(command[i])
							i++
						}
						current.WriteByte(command[i])
						i++
					}
				}
				if i < n {
					current.WriteByte(command[i])
					i++
				}
			}
			continue
		}

		// Check for && operator
		if ch == '&' && i+1 < n && command[i+1] == '&' {
			if s := strings.TrimSpace(current.String()); s != "" {
				commands = append(commands, s)
			}
			current.Reset()
			i += 2
			continue
		}

		// Check for || operator
		if ch == '|' && i+1 < n && command[i+1] == '|' {
			if s := strings.TrimSpace(current.String()); s != "" {
				commands = append(commands, s)
			}
			current.Reset()
			i += 2
			continue
		}

		// Check for | pipe operator (single)
		if ch == '|' {
			if s := strings.TrimSpace(current.String()); s != "" {
				commands = append(commands, s)
			}
			current.Reset()
			i++
			continue
		}

		// Check for ; separator
		if ch == ';' {
			if s := strings.TrimSpace(current.String()); s != "" {
				commands = append(commands, s)
			}
			current.Reset()
			i++
			continue
		}

		// Check for background & (standalone, not &&)
		if ch == '&' {
			// Already handled && above, so this is standalone &
			if s := strings.TrimSpace(current.String()); s != "" {
				commands = append(commands, s)
			}
			current.Reset()
			i++
			continue
		}

		current.WriteByte(ch)
		i++
	}

	if s := strings.TrimSpace(current.String()); s != "" {
		commands = append(commands, s)
	}

	return commands
}

// DetectHeredoc returns true if the command contains a heredoc construct
// (<<WORD, <<'WORD', <<"WORD", <<-WORD). It distinguishes heredocs from
// herestrings (<<<) and simple redirections.
func DetectHeredoc(command string) bool {
	if !strings.Contains(command, "<<") {
		return false
	}
	// Exclude herestrings (<<<) — we need << that is NOT followed by <
	// Use a more precise check: find << that is not <<< and not inside quotes
	i := 0
	n := len(command)
	for i < n {
		ch := command[i]
		// Skip single-quoted strings
		if ch == '\'' {
			i++
			for i < n && command[i] != '\'' {
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		// Skip double-quoted strings
		if ch == '"' {
			i++
			for i < n && command[i] != '"' {
				if command[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		// Skip comments
		if ch == '#' {
			for i < n && command[i] != '\n' {
				i++
			}
			continue
		}
		// Check for <<
		if ch == '<' && i+1 < n && command[i+1] == '<' {
			// Ensure it's not <<<
			if i+2 < n && command[i+2] == '<' {
				i += 3
				continue
			}
			// This is << (possibly <<-), which is a heredoc
			return true
		}
		i++
	}
	return false
}

// DetectOutputRedirection checks if the command contains output redirections
// (> or >>). It returns whether a redirection was found and the first target
// path. It respects quoting so that > inside quoted strings is not a false
// positive.
func DetectOutputRedirection(command string) (bool, string) {
	i := 0
	n := len(command)
	for i < n {
		ch := command[i]
		// Skip single-quoted strings
		if ch == '\'' {
			i++
			for i < n && command[i] != '\'' {
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		// Skip double-quoted strings
		if ch == '"' {
			i++
			for i < n && command[i] != '"' {
				if command[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		// Skip backslash escapes
		if ch == '\\' && i+1 < n {
			i += 2
			continue
		}
		// Skip comments
		if ch == '#' {
			for i < n && command[i] != '\n' {
				i++
			}
			continue
		}
		// Check for > or >> (output redirection)
		if ch == '>' {
			// Make sure it's not inside a heredoc operator like <<
			if i > 0 && command[i-1] == '<' {
				i++
				continue
			}
			// Skip >> (advance past second >)
			j := i + 1
			if j < n && command[j] == '>' {
				j++
			}
			// Skip whitespace after operator
			for j < n && (command[j] == ' ' || command[j] == '\t') {
				j++
			}
			// Extract target path
			target := extractRedirectTarget(command, j)
			if target != "" {
				return true, target
			}
			i = j
			continue
		}
		i++
	}
	return false, ""
}

// extractRedirectTarget extracts the redirect target starting at position pos.
// It handles quoted targets and stops at shell metacharacters.
func extractRedirectTarget(command string, pos int) string {
	n := len(command)
	if pos >= n {
		return ""
	}

	var target strings.Builder

	// Handle quoted target
	if command[pos] == '\'' {
		pos++
		for pos < n && command[pos] != '\'' {
			target.WriteByte(command[pos])
			pos++
		}
		return target.String()
	}
	if command[pos] == '"' {
		pos++
		for pos < n && command[pos] != '"' {
			if command[pos] == '\\' && pos+1 < n {
				pos++
			}
			target.WriteByte(command[pos])
			pos++
		}
		return target.String()
	}

	// Unquoted target: stop at whitespace or shell metacharacters
	for pos < n {
		ch := command[pos]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == ';' ||
			ch == '&' || ch == '|' || ch == '<' || ch == '>' ||
			ch == '(' || ch == ')' {
			break
		}
		if ch == '\\' && pos+1 < n {
			pos++
			target.WriteByte(command[pos])
			pos++
			continue
		}
		target.WriteByte(ch)
		pos++
	}
	return target.String()
}

// AnalyzeCommandSecurity performs a comprehensive security analysis of a shell
// command string, identifying pipes, redirections, background operations,
// heredocs, sub-commands, and risk factors.
func AnalyzeCommandSecurity(command string) *SecurityAnalysis {
	analysis := &SecurityAnalysis{
		RedirectionTargets: []string{},
		SubCommands:        []string{},
		RiskFactors:        []string{},
	}

	command = strings.TrimSpace(command)
	if command == "" {
		return analysis
	}

	// Split into sub-commands
	analysis.SubCommands = SplitCommands(command)

	// Detect heredoc
	analysis.HasHeredoc = DetectHeredoc(command)
	if analysis.HasHeredoc {
		analysis.RiskFactors = append(analysis.RiskFactors,
			"command contains heredoc construct which may obscure content")
	}

	// Detect pipes (check using quote-aware scanning)
	analysis.HasPipes = detectPipesQuoteAware(command)
	if analysis.HasPipes {
		analysis.RiskFactors = append(analysis.RiskFactors,
			"command uses pipes which may chain operations")
	}

	// Detect background operations
	analysis.HasBackgroundOps = detectBackgroundOpsQuoteAware(command)
	if analysis.HasBackgroundOps {
		analysis.RiskFactors = append(analysis.RiskFactors,
			"command runs operations in background")
	}

	// Detect output redirections and collect targets
	analysis.RedirectionTargets = collectAllRedirectTargets(command)
	analysis.HasRedirection = len(analysis.RedirectionTargets) > 0
	if analysis.HasRedirection {
		analysis.RiskFactors = append(analysis.RiskFactors,
			"command writes output to file via redirection")
		// Check for sensitive path targets
		for _, target := range analysis.RedirectionTargets {
			if IsWriteToSensitivePath(target) {
				analysis.RiskFactors = append(analysis.RiskFactors,
					"redirection targets sensitive system path: "+target)
			}
		}
	}

	// Check for multiple sub-commands (compound command risk)
	if len(analysis.SubCommands) > 1 {
		analysis.RiskFactors = append(analysis.RiskFactors,
			"compound command with multiple sub-commands")
	}

	return analysis
}

// detectPipesQuoteAware returns true if the command contains a pipe operator
// (|) that is not inside quotes and is not part of || .
func detectPipesQuoteAware(command string) bool {
	i := 0
	n := len(command)
	for i < n {
		ch := command[i]
		if ch == '\'' {
			i++
			for i < n && command[i] != '\'' {
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		if ch == '"' {
			i++
			for i < n && command[i] != '"' {
				if command[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		if ch == '\\' && i+1 < n {
			i += 2
			continue
		}
		if ch == '|' {
			// Check it's not ||
			if i+1 < n && command[i+1] == '|' {
				i += 2
				continue
			}
			// Check it's not |&
			if i+1 < n && command[i+1] == '&' {
				i += 2
				// Still a pipe (with stderr), so return true
				return true
			}
			return true
		}
		i++
	}
	return false
}

// detectBackgroundOpsQuoteAware returns true if the command contains a
// background operator (&) that is not inside quotes and is not part of && .
func detectBackgroundOpsQuoteAware(command string) bool {
	i := 0
	n := len(command)
	for i < n {
		ch := command[i]
		if ch == '\'' {
			i++
			for i < n && command[i] != '\'' {
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		if ch == '"' {
			i++
			for i < n && command[i] != '"' {
				if command[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		if ch == '\\' && i+1 < n {
			i += 2
			continue
		}
		if ch == '&' {
			// Check it's not &&
			if i+1 < n && command[i+1] == '&' {
				i += 2
				continue
			}
			// Check it's not &> or &>> (redirection)
			if i+1 < n && command[i+1] == '>' {
				i += 2
				continue
			}
			return true
		}
		i++
	}
	return false
}

// collectAllRedirectTargets scans the command for all output redirection targets
// (> and >>), returning them as a slice. It respects quoting context.
func collectAllRedirectTargets(command string) []string {
	var targets []string
	i := 0
	n := len(command)

	for i < n {
		ch := command[i]
		// Skip single-quoted strings
		if ch == '\'' {
			i++
			for i < n && command[i] != '\'' {
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		// Skip double-quoted strings
		if ch == '"' {
			i++
			for i < n && command[i] != '"' {
				if command[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		// Skip backslash escapes
		if ch == '\\' && i+1 < n {
			i += 2
			continue
		}
		// Skip comments
		if ch == '#' {
			for i < n && command[i] != '\n' {
				i++
			}
			continue
		}
		// Check for output redirection
		if ch == '>' {
			// Skip if preceded by < (part of heredoc <<)
			if i > 0 && command[i-1] == '<' {
				i++
				continue
			}
			// Advance past > or >>
			j := i + 1
			if j < n && command[j] == '>' {
				j++
			}
			// Skip &> style (already past >)
			// Skip whitespace
			for j < n && (command[j] == ' ' || command[j] == '\t') {
				j++
			}
			target := extractRedirectTarget(command, j)
			if target != "" {
				targets = append(targets, target)
			}
			i = j + len(target)
			if i <= j {
				i = j + 1
			}
			continue
		}
		i++
	}
	return targets
}

// IsWriteToSensitivePath returns true if the given path is a sensitive system
// location that should not be written to via shell redirections without explicit
// user approval.
func IsWriteToSensitivePath(path string) bool {
	if path == "" {
		return false
	}

	// Normalize the path for comparison
	normalized := strings.TrimSpace(path)

	// Check absolute paths against sensitive prefixes
	if strings.HasPrefix(normalized, "/") {
		for _, prefix := range sensitivePaths {
			if strings.HasPrefix(normalized, prefix) {
				return true
			}
		}
		// Also catch writes directly to /etc, /usr, etc. (without trailing /)
		directSensitive := []string{"/etc", "/usr", "/bin", "/sbin", "/boot", "/sys", "/proc", "/dev"}
		for _, p := range directSensitive {
			if normalized == p {
				return true
			}
		}
	}

	// Check against sensitive file patterns regardless of path type
	for _, pattern := range sensitiveFilePatterns {
		if pattern.MatchString(normalized) {
			return true
		}
	}

	return false
}

