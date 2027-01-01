package mcp

import (
	"errors"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// UnknownOutcomeError carries a public message when a desktop bridge cannot
// confirm the result of a dispatched operation.
type UnknownOutcomeError string

func (e UnknownOutcomeError) Error() string { return string(e) }

// BridgeRejection returns the public protocol message for a rejected request.
func BridgeRejection(message string) *sdkmcp.CallToolResult {
	return &sdkmcp.CallToolResult{IsError: true, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: message}}}
}

// BridgeError converts a sanitized desktop error to an MCP tool result.
// Only an unconfirmed action needs recovery. A lost read has no write to replay.
func BridgeError(tool *sdkmcp.Tool, err error) *sdkmcp.CallToolResult {
	result := BridgeRejection(err.Error())
	if _, unknown := errors.AsType[UnknownOutcomeError](err); unknown && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
		result.Meta = sdkmcp.Meta{OutcomeUnknownMeta: true}
	}
	return result
}
