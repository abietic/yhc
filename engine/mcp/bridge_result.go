package mcp

import (
	"errors"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// UnknownOutcomeError carries a public message when a desktop bridge cannot
// confirm the result of a dispatched operation.
type UnknownOutcomeError string

func (e UnknownOutcomeError) Error() string { return string(e) }

// BridgeError converts a sanitized desktop error to an MCP tool result.
// Only an unconfirmed action needs recovery. A lost read has no write to replay.
func BridgeError(tool *sdkmcp.Tool, err error) *sdkmcp.CallToolResult {
	result := new(sdkmcp.CallToolResult)
	result.SetError(err)
	if _, unknown := errors.AsType[UnknownOutcomeError](err); unknown && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
		result.Meta = sdkmcp.Meta{OutcomeUnknownMeta: true}
	}
	return result
}
