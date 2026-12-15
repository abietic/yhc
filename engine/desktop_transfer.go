package engine

import (
	"github.com/cloudwego/eino/schema"

	promptctx "github.com/abietic/yhc/engine/context"
)

// Describe a transfer only when this attempt actually advertises both ends.
// This does not infer user intent, select a tool or grant access to either target.
func desktopTransferPrompt(system *schema.Message, infos []*schema.ToolInfo, confirmed bool) *schema.Message {
	var page, window, edit bool
	for _, info := range infos {
		if info == nil {
			continue
		}
		switch info.Name {
		case "mcp__yhc-chat-browser__observe":
			page = true
		case "mcp__yhc-computer-use__observe":
			window = true
		case "mcp__yhc-computer-use__type_text":
			edit = true
		}
	}
	if !page || !window || !edit {
		return system
	}
	if confirmed {
		return promptctx.AppendSystemContext(system, map[string]string{
			"Window readback": "The readback has already verified that the destination matches the last write. This alone does not establish that you copied the source correctly. For a single copy and confirmation, finish now with the observed value. Report any discrepancy without another write or further discovery. Continue only for additional work the user requested.",
		})
	}
	return promptctx.AppendSystemContext(system, map[string]string{
		"Shared page and window": "For a transfer from the shared page to the authorized window, both targets are already connected. " +
			"Use mcp__yhc-chat-browser__observe for the source and mcp__yhc-computer-use__observe for the destination controls. You can request both observations together. " +
			"Once you have the source value, go directly to the destination. No setup, file or resource discovery is needed. Do not use Bash, WebFetch or ToolSearch for this transfer. " +
			"For a single copy and confirmation, use mcp__yhc-computer-use__type_text once with the destination revision and ref. Then observe that window again and report the actual field value.",
	})
}
