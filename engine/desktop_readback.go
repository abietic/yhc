package engine

import (
	"encoding/json"

	"github.com/cloudwego/eino/schema"
)

// The native helper issues a receipt only after writing a field and repeats it
// once, when it reads the same value from the very same AX element. Tool refs
// alone are local to a snapshot and cannot establish identity across reads.
func confirmedDesktopReadback(history []*schema.Message) bool {
	if len(history) < 4 {
		return false
	}
	last := history[len(history)-4:]
	result := func(call, reply *schema.Message, name string) bool {
		return call != nil && call.Role == schema.Assistant && len(call.ToolCalls) == 1 &&
			call.ToolCalls[0].Function.Name == name && call.ToolCalls[0].ID != "" &&
			reply != nil && reply.Role == schema.Tool && reply.ToolName == name &&
			reply.ToolCallID == call.ToolCalls[0].ID && reply.Extra["is_error"] != true
	}
	const prefix = "mcp__yhc-computer-use__"
	if !result(last[0], last[1], prefix+"type_text") || !result(last[2], last[3], prefix+"observe") ||
		last[1].ToolCallID == last[3].ToolCallID {
		return false
	}
	var write struct {
		Performed    bool   `json:"performed"`
		WriteReceipt string `json:"writeReceipt"`
	}
	var read struct {
		ReadbackReceipt string `json:"readbackReceipt"`
	}
	return json.Unmarshal([]byte(last[1].Content), &write) == nil && write.Performed &&
		write.WriteReceipt != "" && json.Unmarshal([]byte(last[3].Content), &read) == nil &&
		read.ReadbackReceipt == write.WriteReceipt
}
