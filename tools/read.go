package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
)

const (
	maxLinesToRead     = 2000 // hard maximum for any single read call
	defaultLineLimit   = 250  // default limit when no limit/offset specified; mirrors TS FileReadTool
	maxCharsPerLine    = 2000 // per-line truncation
	lineNumberPadWidth = 6    // right-align line numbers to this width
	readCoverageNotice = "[Read coverage complete across calls for this file.]\n"
)

// blockedDevicePaths are device files that should never be read (infinite output, blocking, etc.).
var blockedDevicePaths = map[string]bool{
	"/dev/zero":    true,
	"/dev/random":  true,
	"/dev/urandom": true,
	"/dev/full":    true,
	"/dev/stdin":   true,
	"/dev/tty":     true,
	"/dev/console": true,
	"/dev/stdout":  true,
	"/dev/stderr":  true,
	"/dev/fd/0":    true,
	"/dev/fd/1":    true,
	"/dev/fd/2":    true,
}

// binaryExtensions are file extensions that indicate binary content.
var binaryExtensions = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".a": true,
	".o": true, ".obj": true, ".bin": true, ".class": true, ".pyc": true,
	".pyo": true, ".wasm": true, ".lib": true, ".dat": true, ".db": true,
	".sqlite": true, ".sqlite3": true,
	".zip": true, ".tar": true, ".gz": true, ".bz2": true, ".xz": true,
	".7z": true, ".rar": true, ".jar": true, ".war": true,
	".ico": true, ".ttf": true, ".otf": true, ".woff": true, ".woff2": true, ".eot": true,
	".mp3": true, ".mp4": true, ".avi": true, ".mov": true, ".wmv": true,
	".flv": true, ".mkv": true, ".wav": true, ".flac": true, ".ogg": true,
	".m4a": true, ".m4v": true, ".webm": true,
}

// imageExtensions identify images; SVG remains editable source text.
var imageExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".bmp": true, ".svg": true, ".tiff": true, ".tif": true,
}

func isBlockedDevicePath(path string) bool {
	if blockedDevicePaths[path] {
		return true
	}
	// Block /proc/*/fd/0, /proc/*/fd/1, /proc/*/fd/2
	if strings.HasPrefix(path, "/proc/") {
		if strings.HasSuffix(path, "/fd/0") || strings.HasSuffix(path, "/fd/1") || strings.HasSuffix(path, "/fd/2") {
			return true
		}
	}
	return false
}

func hasBinaryExtension(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return binaryExtensions[ext]
}

func isImageExtension(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return imageExtensions[ext]
}

func isPDFExtension(path string) bool {
	return strings.ToLower(filepath.Ext(path)) == ".pdf"
}

func ReadTool() ToolImpl {
	execute := func(ctx context.Context, input string) (string, error) {
		var params struct {
			FilePath              string `json:"file_path"`
			Limit                 *int   `json:"limit"`
			Offset                *int   `json:"offset"`
			Line                  *int   `json:"line"`
			ByteOffset            *int   `json:"byte_offset"`
			Pages                 string `json:"pages"`
			PreserveImageEncoding bool   `json:"preserve_image_encoding"`
		}
		if err := json.Unmarshal([]byte(input), &params); err != nil {
			return "", fmt.Errorf("read: invalid params: %w", err)
		}
		if params.FilePath == "" {
			return "", fmt.Errorf("read: file_path is required")
		}

		// Resolve absolute path.
		fullPath := params.FilePath
		if !filepath.IsAbs(fullPath) {
			if wd, err := os.Getwd(); err == nil {
				fullPath = filepath.Join(wd, fullPath)
			}
		}
		fullPath = filepath.Clean(fullPath)

		// Block device paths.
		if isBlockedDevicePath(fullPath) {
			return "", fmt.Errorf("read: blocked device path: %s", params.FilePath)
		}

		rasterImage := isImageExtension(fullPath) && strings.ToLower(filepath.Ext(fullPath)) != ".svg"
		if params.ByteOffset != nil {
			if *params.ByteOffset < 0 || params.Line == nil || *params.Line < 1 {
				return "", fmt.Errorf("read: byte_offset must be non-negative and requires a positive line number")
			}
			if params.Offset != nil || params.Limit != nil || params.Pages != "" || params.PreserveImageEncoding {
				return "", fmt.Errorf("read: byte_offset cannot be used with offset, limit, pages, or preserve_image_encoding")
			}
			if rasterImage || isPDFExtension(fullPath) {
				return "", fmt.Errorf("read: byte_offset requires a text file")
			}
		}

		// Binary file detection (allow images and PDFs).
		if hasBinaryExtension(fullPath) && !isImageExtension(fullPath) && !isPDFExtension(fullPath) {
			return "", fmt.Errorf("read: this tool cannot read binary files: %s", params.FilePath)
		}
		if isPDFExtension(fullPath) {
			result, err := readPDFForTool(context.Background(), params.FilePath, fullPath, params.Pages, nil)
			if err != nil {
				return "", fmt.Errorf("read: %w", err)
			}
			recordFileReadUnverified(ctx, fullPath, false)
			return result, nil
		}
		if rasterImage {
			result, err := readImageForTool(ctx, params.FilePath, fullPath, params.PreserveImageEncoding)
			if err != nil {
				return "", fmt.Errorf("read: %w", err)
			}
			recordFileReadUnverified(ctx, fullPath, false)
			return result, nil
		}

		data, err := os.ReadFile(fullPath)
		if err != nil {
			if os.IsNotExist(err) {
				return "", fmt.Errorf("read: file not found: %s", params.FilePath)
			}
			return "", fmt.Errorf("read: %w", err)
		}

		totalLines := bytes.Count(data, []byte{'\n'}) + 1

		if params.ByteOffset != nil {
			lineNumber := *params.Line
			if lineNumber > totalLines {
				return "", fmt.Errorf("read: line %d is beyond the file's %d lines", lineNumber, totalLines)
			}
			line, start := readLineWindow(data, totalLines, lineNumber-1, 1)[0], *params.ByteOffset
			result, end, err := formatReadLineChunk(lineNumber, line, start)
			if err != nil {
				return "", err
			}
			if (end > start || len(line) == 0) && canRecordReadPage(ctx, len(data)) {
				endPosition := readTextPosition{line: lineNumber - 1, byteOffset: end}
				if end == len(line) {
					endPosition = readTextPosition{line: lineNumber}
				}
				span := readTextSpan{readTextPosition{line: lineNumber - 1, byteOffset: start}, endPosition}
				if recordFileReadPage(ctx, fullPath, data, []readTextSpan{span}, totalLines) {
					result += readCoverageNotice
				}
			}
			return result, nil
		}

		limit := defaultLineLimit
		if params.Limit != nil && *params.Limit > 0 {
			limit = min(*params.Limit, maxLinesToRead)
		}

		// Handle `line` parameter: center view around the specified line.
		// Mirrors TS FileReadTool `line` parameter behavior.
		offset := 0
		if params.Line != nil {
			lineNum := *params.Line
			if lineNum < 1 {
				lineNum = 1
			}
			// Center the returned window using its effective size.
			offset = lineNum - 1 - limit/2
			if offset < 0 {
				offset = 0
			}
		} else if params.Offset != nil {
			offset = *params.Offset
			if offset < 0 {
				return "", fmt.Errorf("read: offset must be non-negative")
			}
		}

		if offset >= totalLines {
			return "", nil
		}
		lines := readLineWindow(data, totalLines, offset, min(limit, totalLines-offset))

		// Record file-read state for Edit/Write guards.
		isPartial := offset > 0 || len(lines) < totalLines
		covered := false
		var spans []readTextSpan
		if isPartial && canRecordReadPage(ctx, len(data)) {
			spans = displayedReadPageSpans(offset, lines)
		}
		if len(spans) != 0 {
			covered = recordFileReadPage(ctx, fullPath, data, spans, totalLines)
		} else {
			recordFileReadObserved(ctx, fullPath, isPartial, data)
		}

		result := formatReadResult(params.FilePath, offset, lines)
		if isPartial {
			result += fmt.Sprintf("\n[Partial Read: lines %d-%d of %d.]\n", offset+1, offset+len(lines), totalLines)
		}
		if covered {
			result += readCoverageNotice
		}
		return result, nil
	}
	impl := ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Read",
			Desc: "Reads a file from the local filesystem.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"file_path":               {Type: schema.String, Desc: "The absolute path to the file to read", Required: true},
				"limit":                   {Type: schema.Integer, Desc: "The number of lines to read. Only provide if the file is too large to read at once."},
				"offset":                  {Type: schema.Integer, Desc: "The zero-based line offset to start reading from. Only provide if the file is too large to read at once"},
				"line":                    {Type: schema.Integer, Desc: "The one-based target line number to center the view around, or the exact line when byte_offset is present"},
				"byte_offset":             {Type: schema.Integer, Desc: "Read up to 2000 bytes within the selected text line. For a clipped line, set line to its number and byte_offset to 0, then use the next byte_offset returned by Read. Omit offset and limit."},
				"pages":                   {Type: schema.String, Desc: "Inclusive 1-indexed PDF page range such as 1-5 or 3; maximum 20 pages per request"},
				"preserve_image_encoding": {Type: schema.Boolean, Desc: "Keep original image bytes during YHC delivery when exact pixels matter."},
			}),
		},
		SkipResultBudget: true,
		ValidateInput:    validatePDFPagesInput,
		IsConcurrencySafe: func(input map[string]any) bool {
			return true
		},
	}
	impl.Execute = func(input string) (string, error) { return execute(context.Background(), input) }
	impl.ExecuteCtx = func(ctx context.Context, input string) (string, error) {
		var params struct {
			FilePath   string `json:"file_path"`
			Pages      string `json:"pages"`
			ByteOffset *int   `json:"byte_offset"`
		}
		if err := json.Unmarshal([]byte(input), &params); err != nil {
			return "", fmt.Errorf("read: invalid params: %w", err)
		}
		if params.FilePath == "" {
			return "", fmt.Errorf("read: file_path is required")
		}
		fullPath, err := resolveExecutionPath(ctx, params.FilePath)
		if err != nil {
			return "", fmt.Errorf("read: %w", err)
		}
		if isBlockedDevicePath(fullPath) {
			return "", fmt.Errorf("read: blocked device path: %s", params.FilePath)
		}
		if isPDFExtension(fullPath) && params.ByteOffset == nil {
			result, err := readPDFForTool(ctx, params.FilePath, fullPath, params.Pages, nil)
			if err != nil {
				return "", fmt.Errorf("read: %w", err)
			}
			recordFileReadUnverified(ctx, fullPath, false)
			return result, nil
		}
		rewritten, err := rewriteExecutionPathInput(ctx, input, "file_path", false)
		if err != nil {
			return "", fmt.Errorf("read: %w", err)
		}
		return execute(ctx, rewritten)
	}
	return impl
}

// readLineWindow selects count lines from an in-bounds zero-based offset.
// Preserve empty records, including the one following a trailing newline.
func readLineWindow(data []byte, total, offset, count int) []string {
	// Start at the nearer edge so a last-page read skips the prefix.
	sep := []byte{'\n'}
	if after := total - offset - count; after < offset {
		for range after {
			data, _, _ = bytes.CutLast(data, sep)
		}
		before := data
		for range count {
			before, _, _ = bytes.CutLast(before, sep)
		}
		data = data[len(before)+1:]
	} else {
		for range offset {
			_, data, _ = bytes.Cut(data, sep)
		}
		if after > 0 {
			rest := data
			for range count {
				_, rest, _ = bytes.Cut(rest, sep)
			}
			data = data[:len(data)-len(rest)-1]
		}
	}
	return strings.Split(string(data), "\n")
}

func formatReadLineChunk(lineNumber int, line string, start int) (string, int, error) {
	if start > len(line) {
		return "", 0, fmt.Errorf("read: byte_offset %d is beyond the line's %d bytes", start, len(line))
	}
	if !utf8.ValidString(line) || (start < len(line) && !utf8.RuneStart(line[start])) {
		return "", 0, fmt.Errorf("read: byte_offset requires valid UTF-8 and must start at a character boundary")
	}
	end := readLineChunkEnd(line, start)
	result := formatReadResult("", lineNumber-1, []string{line[start:end]})
	rangeInfo := fmt.Sprintf("[Read line %d bytes [%d,%d) of %d.", lineNumber, start, end, len(line))
	if end < len(line) {
		return result + fmt.Sprintf("%s Next byte_offset=%d.]\n", rangeInfo, end), end, nil
	}
	return result + rangeInfo + " End of line.]\n", end, nil
}

func readLineChunkEnd(line string, start int) int {
	end := start + min(maxCharsPerLine, len(line)-start)
	for end > start && end < len(line) && !utf8.RuneStart(line[end]) {
		end--
	}
	return end
}

func formatReadResult(_ string, startLine int, lines []string) string {
	var b strings.Builder
	for i, line := range lines {
		lineNum := startLine + i + 1
		numStr := strconv.Itoa(lineNum)

		// Keep source whitespace intact so text after the prefix can be used
		// for Edit's exact matching. Terminal consumers own tab rendering.
		// Truncate long lines.
		if len(line) > maxCharsPerLine {
			line = line[:readLineChunkEnd(line, 0)] + "..."
		}

		// Right-aligned line number with arrow: "     N→"
		if len(numStr) >= lineNumberPadWidth {
			b.WriteString(numStr)
		} else {
			for pad := lineNumberPadWidth - len(numStr); pad > 0; pad-- {
				b.WriteByte(' ')
			}
			b.WriteString(numStr)
		}
		b.WriteString("→")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}
