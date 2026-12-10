package tools

import "fmt"

// withPrompt adds a Prompt function to a ToolImpl.
func withPrompt(impl ToolImpl, fn func() string) ToolImpl {
	impl.Prompt = fn
	return impl
}

// Tool prompt functions return per-tool instructions. AssembleToolPool includes
// them in the selected tool's description without mutating the registry.

func bashToolPrompt() string {
	return fmt.Sprintf(`# Instructions for Bash tool usage

- Prefer dedicated tools over Bash when one fits (Read, Edit, Write, Glob, Grep) — reserve Bash for shell-only operations.
- A shared page or window is already connected. Use its observation tool directly. Skip shell setup or directory probes such as pwd, even alongside an observation. Use Bash when the task needs a separate terminal result.
- Foreground Bash defaults to %d ms. Set `+"`timeout`"+` in milliseconds for commands that need longer, up to %d ms.
- Use `+"`run_in_background`"+` when you can continue other work during execution. Background Bash defaults to %d ms. Use the returned Shell ID to read progress in BashOutput or wait for completion with `+"`wait=true`"+`. BashOutput's `+"`timeout_ms`"+` controls only its wait.
- Always quote file paths that contain spaces with double quotes in your command.
- Try to maintain your current working directory throughout the session by using absolute paths and avoiding usage of cd.
- When the task requires multiple shell commands, run independent commands in parallel. If they depend on each other, use && to chain them.
- For git commands: prefer to create a new commit rather than amending an existing commit. Never skip hooks (--no-verify) unless the user explicitly asks.`,
		bashDefaultForegroundTimeout.Milliseconds(), bashMaxExecutionTimeout.Milliseconds(), bashMaxExecutionTimeout.Milliseconds())
}

func readToolPrompt() string {
	return `# Instructions for Read tool usage

- The file_path parameter must be an absolute path, not a relative path.
- By default, it reads up to 250 lines starting from the beginning of the file; one call can read at most 2000 lines.
- Use zero-based offset and limit to inspect a line range. A one-based line target centers the view.
- Partial Read notices identify the displayed range and total line count. Read all lines before the first Edit or overwrite. For a file within the per-call limit, omit offset/line and set limit high enough to cover it. On Linux and macOS, untruncated ranges from a text file up to 4 MiB can qualify once Read reports complete coverage across calls.
- Successful Write/Edit also establishes complete read state, and a later partial reread preserves it. Bash, cat, and grep do not record a Read.
- Results are returned using cat -n format, with line numbers starting at 1.
- To continue a shortened line, pass its line number and byte_offset. Start at byte_offset=0 or a known UTF-8 boundary, then use the returned next offset.
- PNG, JPEG and static WebP files are delivered as image attachments when the active model and entrypoint support images. Limits are 5 MiB and 25 million pixels per file; convert other raster formats first. SVG remains source text.
- This tool also reads PDFs and Jupyter notebooks (.ipynb).
- For PDFs over 10 pages, provide the pages parameter (for example, "1-5"). PDF pages are 1-indexed and one call is limited to 20 pages.
- This tool can only read files, not directories. To read a directory, use ls via the Bash tool.
- A successful Edit confirms the text replacement, not behavioral correctness. Inspect the relevant final changes and run checks when needed to verify the requested behavior.`
}

func editToolPrompt() string {
	return `# Instructions for Edit tool usage

- Before editing an existing file, use Read to cover all its lines. Read can report complete coverage across ranges of the same file version. A prior complete Read or successful Write/Edit supplies the required state; a later partial reread does not remove it.
- When editing text from Read tool output, preserve the exact indentation (tabs/spaces) as it appears AFTER the line number prefix.
- ALWAYS prefer editing existing files. NEVER write new files unless explicitly required.
- The edit will FAIL if old_string is not unique in the file. Provide a larger string with more context to make it unique, or use replace_all.
- Use replace_all for replacing and renaming strings across the file (useful for variable renames).`
}

func writeToolPromptSection() string {
	return writeToolPrompt
}

func grepToolPrompt() string {
	return `# Instructions for Grep tool usage

- Supports full regex syntax (e.g., "log.*Error", "function\\s+\\w+").
- Filter files with glob parameter (e.g., "*.js", "**/*.tsx") or type parameter (e.g., "js", "py", "rust").
- Output modes: "content" shows matching lines, "files_with_matches" shows only file paths (default), "count" shows match counts.
- Use -A/-B/-C for context lines around matches.
- Pattern syntax uses ripgrep — literal braces need escaping.`
}
