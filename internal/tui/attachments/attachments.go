// Package attachments implements file attachment and image handling for the TUI.
// Mirrors src/utils/attachments.ts and src/utils/imagePaste.ts from the reference.
package attachments

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// PasteThreshold is the character count for considering text a "large paste".
const PasteThreshold = 800

// MaxAttachmentBytes bounds clipboard and composer payloads retained in memory.
// It matches the practical limit used by modern coding-agent attachment flows.
const MaxAttachmentBytes = 5 * 1024 * 1024

// ImageMaxWidth and ImageMaxHeight are the maximum dimensions for pasted images.
const (
	ImageMaxWidth  = 1568
	ImageMaxHeight = 1568
)

// Attachment represents a file attachment to a message.
type Attachment struct {
	Type     string // "file", "image", "directory"
	Path     string
	Name     string
	Content  string // text content or base64 for images
	MimeType string
	Size     int64
}

// ImagePasteResult holds the result of a clipboard image paste operation.
type ImagePasteResult struct {
	HasImage bool
	Path     string
	Data     []byte
	Format   string // "png", "jpeg", "gif", "webp"
	Error    error
}

// CheckClipboardImage checks if the system clipboard contains an image.
// Mirrors the platform-specific clipboard detection from imagePaste.ts.
func CheckClipboardImage() ImagePasteResult {
	switch runtime.GOOS {
	case "darwin":
		return checkClipboardImageDarwin()
	case "linux":
		return checkClipboardImageLinux()
	case "windows":
		return checkClipboardImageWindows()
	default:
		return ImagePasteResult{Error: fmt.Errorf("unsupported platform: %s", runtime.GOOS)}
	}
}

func checkClipboardImageDarwin() ImagePasteResult {
	// Check if clipboard has PNG data
	cmd := exec.Command("osascript", "-e", "the clipboard as «class PNGf»")
	if err := cmd.Run(); err != nil {
		return ImagePasteResult{HasImage: false}
	}

	// Save clipboard image to temp file
	tmpPath := filepath.Join(os.TempDir(), "eino_agent_clipboard.png")
	script := fmt.Sprintf(
		`set png_data to (the clipboard as «class PNGf»)
set fp to open for access POSIX file "%s" with write permission
write png_data to fp
close access fp`, tmpPath)

	cmd = exec.Command("osascript", "-e", script)
	if err := cmd.Run(); err != nil {
		return ImagePasteResult{HasImage: true, Error: err}
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return ImagePasteResult{HasImage: true, Error: err}
	}
	_ = os.Remove(tmpPath)

	return ImagePasteResult{
		HasImage: true,
		Path:     tmpPath,
		Data:     data,
		Format:   "png",
	}
}

func checkClipboardImageLinux() ImagePasteResult {
	// Check xclip for image content
	cmd := exec.Command("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o")
	out, err := cmd.Output()
	if err != nil {
		return ImagePasteResult{HasImage: false}
	}

	if !strings.Contains(string(out), "image/png") {
		return ImagePasteResult{HasImage: false}
	}

	// Read image data
	cmd = exec.Command("xclip", "-selection", "clipboard", "-t", "image/png", "-o")
	data, err := cmd.Output()
	if err != nil {
		return ImagePasteResult{HasImage: true, Error: err}
	}

	return ImagePasteResult{
		HasImage: true,
		Data:     data,
		Format:   "png",
	}
}

func checkClipboardImageWindows() ImagePasteResult {
	// Use PowerShell to check clipboard for image
	script := `
$img = Get-Clipboard -Format Image
if ($img -ne $null) { Write-Output "has_image" }
`
	cmd := exec.Command("powershell", "-NoProfile", "-Command", script)
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "has_image") {
		return ImagePasteResult{HasImage: false}
	}

	// Save to temp file
	tmpPath := filepath.Join(os.TempDir(), "eino_agent_clipboard.png")
	saveScript := fmt.Sprintf(`
$img = Get-Clipboard -Format Image
$img.Save("%s")
`, tmpPath)
	cmd = exec.Command("powershell", "-NoProfile", "-Command", saveScript)
	if err := cmd.Run(); err != nil {
		return ImagePasteResult{HasImage: true, Error: err}
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return ImagePasteResult{HasImage: true, Error: err}
	}
	_ = os.Remove(tmpPath)

	return ImagePasteResult{
		HasImage: true,
		Path:     tmpPath,
		Data:     data,
		Format:   "png",
	}
}

// ImageToBase64Block converts image data to a base64-encoded content block.
func ImageToBase64Block(data []byte, format string) map[string]interface{} {
	mediaType := "image/" + format
	if format == "jpg" {
		mediaType = "image/jpeg"
	}
	return map[string]interface{}{
		"type": "image",
		"source": map[string]interface{}{
			"type":       "base64",
			"media_type": mediaType,
			"data":       base64.StdEncoding.EncodeToString(data),
		},
	}
}

// ResolveAttachment resolves a file path into an attachment with content.
func ResolveAttachment(path string) (*Attachment, error) {
	absPath := path
	if !filepath.IsAbs(path) {
		cwd, _ := os.Getwd()
		absPath = filepath.Join(cwd, path)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("attachment not found: %s", path)
	}

	if info.IsDir() {
		return &Attachment{
			Type: "directory",
			Path: absPath,
			Name: filepath.Base(absPath),
			Size: 0,
		}, nil
	}
	if info.Size() > MaxAttachmentBytes {
		return nil, fmt.Errorf("attachment is too large (maximum 5 MiB): %s", path)
	}

	// Check if it's an image
	ext := strings.ToLower(filepath.Ext(absPath))
	imageExts := map[string]string{
		".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
		".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
	}

	if mime, isImage := imageExts[ext]; isImage {
		data, err := os.ReadFile(absPath)
		if err != nil {
			return nil, err
		}
		return &Attachment{
			Type:     "image",
			Path:     absPath,
			Name:     filepath.Base(absPath),
			Content:  base64.StdEncoding.EncodeToString(data),
			MimeType: mime,
			Size:     info.Size(),
		}, nil
	}

	// Text file
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	return &Attachment{
		Type:     "file",
		Path:     absPath,
		Name:     filepath.Base(absPath),
		Content:  string(data),
		MimeType: "text/plain",
		Size:     info.Size(),
	}, nil
}

// NormalizePastedImagePath recognizes a single pasted local image path without
// touching the filesystem. Resolution and file I/O can then run asynchronously.
func NormalizePastedImagePath(text string) (string, bool) {
	path := strings.TrimSpace(text)
	path = strings.Trim(path, "\"'")
	path = strings.ReplaceAll(path, `\ `, " ")
	if strings.HasPrefix(path, "file://") {
		parsed, err := url.Parse(path)
		if err != nil {
			return "", false
		}
		path = parsed.Path
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return path, path != ""
	default:
		return "", false
	}
}

// IsLargePaste returns true if the text exceeds the paste threshold.
func IsLargePaste(text string) bool {
	return utf8.RuneCountInString(text) > PasteThreshold
}
