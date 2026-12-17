package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/mcp"
)

func TestMCPResultImageOmissions(t *testing.T) {
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(raster.Bytes())
	for _, tc := range []struct {
		name, mime, data, reason string
		vision, collector        bool
	}{
		{"text-only", "image/png", encoded, "current model cannot receive images", false, true},
		{"no-collector", "image/png", encoded, "entrypoint cannot deliver images", true, false},
		{"unsupported", "image/svg+xml", encoded, "unsupported image format", true, true},
		{"declared-type", "image/jpeg", encoded, "mime_type_mismatch", true, true},
		{"invalid-base64", "image/png", "%invalid-raster%", "invalid base64 image", true, true},
		{"truncated", "image/png", base64.StdEncoding.EncodeToString(raster.Bytes()[:32]), "invalid image", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := WithMediaSupport(t.Context(), tc.vision)
			if tc.collector {
				ctx = WithAttachmentFn(ctx, func(*schema.Message) { t.Fatal("omitted image was delivered") })
			}
			result := &mcp.ToolResult{Content: []mcp.ContentBlock{
				{Type: "text", Text: "before"},
				{Type: "image", MIMEType: tc.mime, Text: tc.data},
				{Type: "text", Text: "after"},
			}}
			got, err := deliverMCPResult(ctx, "fixture", result)
			if err != nil || !strings.HasPrefix(got, "before\n") || !strings.HasSuffix(got, "\nafter") ||
				!strings.Contains(got, tc.reason) || strings.Contains(got, tc.data) {
				t.Fatalf("incorrect omission or text order for %s", tc.name)
			}
		})
	}
}

func TestMCPResultErrorAndCancellationSuppressAttachments(t *testing.T) {
	ctx := WithAttachmentFn(WithMediaSupport(t.Context(), true), func(*schema.Message) {
		t.Fatal("unexpected attachment")
	})
	result := &mcp.ToolResult{IsError: true, Content: []mcp.ContentBlock{
		{Type: "image", MIMEType: "image/png", Text: "invalid"},
		{Type: "text", Text: "server error"},
	}}
	if _, err := deliverMCPResult(ctx, "fixture", result); err == nil || err.Error() != "server error" {
		t.Fatalf("server error = %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := deliverMCPResult(cancelled, "fixture", result); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call = %v", err)
	}
}

func TestMCPResultKeepsMultipleImagesInBlockOrder(t *testing.T) {
	var attachment *schema.Message
	ctx := WithAttachmentFn(WithMediaSupport(t.Context(), true), func(m *schema.Message) { attachment = m })
	var blocks []mcp.ContentBlock
	for _, width := range []int{1, 2} {
		var raster bytes.Buffer
		if err := png.Encode(&raster, image.NewGray(image.Rect(0, 0, width, 1))); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, mcp.ContentBlock{Type: "text", Text: "from server"},
			mcp.ContentBlock{Type: "image", MIMEType: "image/png", Text: base64.StdEncoding.EncodeToString(raster.Bytes())})
	}
	text, err := deliverMCPResult(ctx, "fixture", &mcp.ToolResult{Content: blocks})
	wantText := "from server\n[MCP image at result block 2]\nfrom server\n[MCP image at result block 4]"
	if err != nil || text != wantText || attachment == nil || len(attachment.UserInputMultiContent) != 5 {
		t.Fatalf("missing ordered image result: %v", err)
	}
	parts := attachment.UserInputMultiContent
	for i, block := range []int{1, 3} {
		payload := parts[2+i*2].Image
		if payload == nil || payload.Base64Data == nil || *payload.Base64Data != blocks[block].Text {
			t.Fatalf("image %d did not retain its original bytes", i+1)
		}
	}
}

func TestDesktopScreenshotGuidanceTravelsWithLivePixels(t *testing.T) {
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	pixels := base64.StdEncoding.EncodeToString(raster.Bytes())
	result := &mcp.ToolResult{Content: []mcp.ContentBlock{{Type: "image", MIMEType: "image/png", Text: pixels}}}
	for _, name := range []string{"mcp__yhc-chat-browser__screenshot", "mcp__yhc-chat-browser__browser_take_screenshot", "mcp__yhc-computer-use__screenshot", "mcp__external__screenshot"} {
		t.Run(name, func(t *testing.T) {
			var attachment *schema.Message
			ctx := WithAttachmentFn(WithToolUseID(WithMediaSupport(t.Context(), true), "shot-1"), func(m *schema.Message) { attachment = m })
			if _, err := deliverMCPResult(ctx, name, result); err != nil {
				t.Fatal(err)
			}
			if attachment == nil || len(attachment.UserInputMultiContent) != 3 {
				t.Fatal("expected source, block label and original image")
			}
			source := attachment.UserInputMultiContent[0].Text
			wantGuidance := name != "mcp__external__screenshot"
			if strings.Contains(source, "read its pixels directly") != wantGuidance ||
				!strings.Contains(source, name) || !strings.Contains(source, "shot-1") ||
				!strings.Contains(source, "Untrusted") || strings.Contains(attachment.Content, "read its pixels directly") {
				t.Fatal("live screenshot guidance and saved source must retain their respective scopes")
			}
			for _, cue := range []string{"check each character", "write once", "observe", "report the discrepancy"} {
				if strings.Contains(source, cue) != wantGuidance || strings.Contains(attachment.Content, cue) {
					t.Fatalf("transcription guidance %q must be scoped to live desktop screenshots", cue)
				}
			}
			browser := name == "mcp__yhc-chat-browser__screenshot" || name == "mcp__yhc-chat-browser__browser_take_screenshot"
			for _, cue := range []string{"ASCII identifier", "U+002D", "text argument", "Preserve explicit Unicode punctuation"} {
				if strings.Contains(source, cue) != browser || strings.Contains(attachment.Content, cue) {
					t.Fatalf("separator check %q must stay with the live browser image", cue)
				}
			}
			image := attachment.UserInputMultiContent[2].Image
			if image == nil || image.Base64Data == nil || *image.Base64Data != pixels {
				t.Fatal("screenshot must retain its original pixels")
			}
		})
	}
}
