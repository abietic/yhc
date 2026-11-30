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
