package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/abietic/yhc/engine/memdir"
	"github.com/cloudwego/eino/schema"
)

const writeToolPrompt = `Writes a file to the local filesystem.

Usage:
- This tool will overwrite the existing file if there is one at the provided path.
- Before overwriting an existing file, use Read to cover all its lines. Read can report complete coverage across ranges of the same file version. A prior complete Read or successful Write/Edit supplies the required state; a later partial reread does not remove it. New files do not require a prior Read.
- Prefer the Edit tool for modifying existing files — it only sends the diff. Only use this tool to create new files or for complete rewrites.
- NEVER create documentation files (*.md) or README files unless explicitly requested by the User.
- Only use emojis if the user explicitly requests it. Avoid writing emojis to files unless asked.`

// Opening a file can already create or truncate it. After that point, even a
// failed write or close cannot be taken as evidence that nothing changed.
func writeToolFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	return finishToolWrite(f, data)
}

func finishToolWrite(f io.WriteCloser, data []byte) error {
	n, err := f.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(ErrToolResultUnknown, err, closeErr)
	}
	return nil
}

func WriteTool() ToolImpl {
	execute := func(ctx context.Context, input string) (string, error) {
		var params struct {
			FilePath string `json:"file_path"`
			Content  string `json:"content"`
		}
		if err := json.Unmarshal([]byte(input), &params); err != nil {
			return "", fmt.Errorf("write: invalid params: %w", err)
		}
		if params.FilePath == "" {
			return "", fmt.Errorf("write: file_path is required")
		}

		// Resolve absolute path.
		fullPath := params.FilePath
		if !filepath.IsAbs(fullPath) {
			if wd, err := os.Getwd(); err == nil {
				fullPath = filepath.Join(wd, fullPath)
			}
		}
		fullPath = filepath.Clean(fullPath)
		if err := memdir.ValidateTeamMemoryContent(fullPath, params.Content); err != nil {
			return "", fmt.Errorf("write: %w", err)
		}

		// File-read guard: if the file already exists, it must have been read first.
		if _, err := os.Stat(fullPath); err == nil {
			// File exists — check read state.
			if !hasFileBeenReadContext(ctx, fullPath) {
				return "", fmt.Errorf("write: file has not been fully read yet; use Read to read the complete file before writing to it%s", readPageRejectionHint(ctx, fullPath))
			}
		}
		// If file doesn't exist (os.IsNotExist), allow creation without prior read.

		dir := filepath.Dir(fullPath)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("write: create directory: %w", err)
		}
		if err := writeToolFile(fullPath, []byte(params.Content)); err != nil {
			return "", fmt.Errorf("write: %w", err)
		}

		// Update read state after write so subsequent edits don't fail the file-read guard.
		// Mirrors TS: readFileState updated with new content + mtime after write.
		recordFileReadObserved(ctx, fullPath, false, []byte(params.Content))

		return fmt.Sprintf("Wrote %d bytes to %s", len(params.Content), params.FilePath), nil
	}
	impl := ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Write",
			Desc: writeToolPrompt,
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"file_path": {Type: schema.String, Desc: "The absolute path to the file to write (must be absolute, not relative)", Required: true},
				"content":   {Type: schema.String, Desc: "The content to write to the file", Required: true},
			}),
		},
	}
	impl.Execute = func(input string) (string, error) { return execute(context.Background(), input) }
	impl.ExecuteCtx = func(ctx context.Context, input string) (string, error) {
		rewritten, err := rewriteExecutionPathInput(ctx, input, "file_path", false)
		if err != nil {
			return "", fmt.Errorf("write: %w", err)
		}
		return execute(ctx, rewritten)
	}
	return impl
}
