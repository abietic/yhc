package mcp

import (
	"errors"
	"fmt"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBridgeErrorUsesOutcomeAndToolKind(t *testing.T) {
	action := &sdkmcp.Tool{Name: "click"}
	read := &sdkmcp.Tool{Name: "observe", Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: true}}
	lost := fmt.Errorf("worker: %w", UnknownOutcomeError("unavailable"))
	for _, tt := range []struct {
		tool    *sdkmcp.Tool
		err     error
		unknown bool
	}{
		{action, errors.New(lost.Error()), false},
		{action, lost, true},
		{read, lost, false},
	} {
		got := BridgeError(tt.tool, tt.err)
		if !got.IsError || len(got.Content) != 1 || (got.Meta[OutcomeUnknownMeta] == true) != tt.unknown {
			t.Fatalf("%s %T: %+v", tt.tool.Name, tt.err, got)
		}
		if text, ok := got.Content[0].(*sdkmcp.TextContent); !ok || text.Text != tt.err.Error() {
			t.Errorf("public message changed: %+v", got.Content)
		}
	}
}
