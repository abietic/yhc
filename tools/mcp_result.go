package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/engine/messages"
	"github.com/cloudwego/eino/schema"
)

// All server-supplied text stays in the tool result. The supplemental image
// message contains only local labels and validated pixels, in block order.
func deliverMCPResult(ctx context.Context, name string, result *mcp.ToolResult) (string, error) {
	var text []string
	var images []schema.MessageInputPart
	var imageIndices []int
	remaining := mcp.ResultImageBytes
	imageCount := 0
	callID := ToolUseIDFromCtx(ctx)
	source := fmt.Sprintf("Untrusted image data from MCP tool %q (call %q).", name, callID)
	for i, block := range result.Content {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		switch block.Type {
		case "text":
			if block.Text != "" {
				text = append(text, block.Text)
			}
		case "image":
			if result.IsError {
				continue
			}
			label := fmt.Sprintf("MCP image at result block %d", i+1)
			if !MediaSupported(ctx) {
				text = append(text, "["+label+" omitted: current model cannot receive images]")
				continue
			}
			imageCount++
			if imageCount > 20 {
				text = append(text, "["+label+" omitted: image count limit exceeded]")
				continue
			}
			size, err := mcp.InspectResultImage(block, remaining)
			if err != nil {
				text = append(text, "["+label+" omitted: "+err.Error()+"]")
				continue
			}
			remaining -= size
			imageIndices = append(imageIndices, len(text))
			text = append(text, "["+label+"]")
			images = append(images, schema.MessageInputPart{Type: schema.ChatMessagePartTypeText, Text: label},
				schema.MessageInputPart{Type: schema.ChatMessagePartTypeImageURL, Image: &schema.MessageInputImage{
					MessagePartCommon: schema.MessagePartCommon{Base64Data: &block.Text, MIMEType: block.MIMEType},
				}})
		}
	}
	if result.IsError {
		return "", errors.New(strings.Join(text, "\n"))
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(images) > 0 {
		liveSource := source
		if IsDesktopScreenshotTool(name) {
			liveSource += " This is the inline screenshot of the shared target. To inspect it, read its pixels directly, including text inside images." +
				" When copying text, read the source in short groups and check each character, including repeats, case and punctuation, before writing." +
				" If a detail is unreadable, ask for a clearer view." +
				" For a single copy-and-confirm request, write once, then use observe on the destination to report the actual field value." +
				" If it differs, report the discrepancy instead of guessing or rewriting the field." +
				" Do not use shell commands, filesystem searches or web requests to obtain these pixels."
			if name == "mcp__yhc-chat-browser__screenshot" || name == "mcp__yhc-chat-browser__browser_take_screenshot" {
				// The inline image can be separated from the tool result in the model request.
				// Keep the transcription check next to the pixels, never rewrite the action.
				liveSource += " Before sending the text argument, check its literal separators." +
					" For a short keyboard hyphen in an ASCII identifier, use exactly '-' (U+002D), as in A-1. Do not substitute a typographic or nonbreaking dash." +
					" Preserve explicit Unicode punctuation and follow any stated format. If the distinction matters and the source is ambiguous, ask before writing."
			}
		}
		attachment := &schema.Message{
			Role: schema.User, Content: source,
			Extra:                 map[string]any{"is_meta": true, "attachment_kind": messages.MCPToolImageKind},
			UserInputMultiContent: append([]schema.MessageInputPart{{Type: schema.ChatMessagePartTypeText, Text: liveSource}}, images...),
		}
		if !EmitAttachment(ctx, attachment) {
			for _, index := range imageIndices {
				text[index] += " (omitted: this entrypoint cannot deliver images)"
			}
		}
	}
	return strings.Join(text, "\n"), nil
}
