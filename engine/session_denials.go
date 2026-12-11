package engine

import "github.com/abietic/yhc/engine/permission"

// sessionDenials owns permission feedback that belongs to one live session.
// The QueryEngine mutex protects the binding and its per-turn entries. The
// tracker protects its own counters for callers that only need a threshold
// snapshot.
type sessionDenials struct {
	entries  []permission.Denial
	tracking *permission.DenialTrackingState
}

func newSessionDenials() sessionDenials {
	return sessionDenials{
		entries:  make([]permission.Denial, 0),
		tracking: permission.NewDenialTrackingState(),
	}
}

func (d *sessionDenials) resetTurn() {
	clear(d.entries)
	d.entries = d.entries[:0]
}

func (d *sessionDenials) rebind() {
	*d = newSessionDenials()
}

func (d *sessionDenials) snapshot() []permission.Denial {
	entries := make([]permission.Denial, 0, len(d.entries))
	for _, entry := range d.entries {
		entries = append(entries, permission.Denial{
			ToolName:  entry.ToolName,
			ToolUseID: entry.ToolUseID,
			Input:     cloneInputMap(entry.Input),
		})
	}
	return entries
}

func (d *sessionDenials) append(toolName, toolUseID string, input map[string]any) {
	d.entries = append(d.entries, permission.Denial{
		ToolName:  toolName,
		ToolUseID: toolUseID,
		Input:     cloneInputMap(input),
	})
}

func (e *QueryEngine) recordClassifierPermissionSuccess() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sessionDenials.tracking.RecordSuccess()
}

func (e *QueryEngine) recordClassifierPermissionDenial(
	toolName, toolUseID string,
	input map[string]any,
	message string,
) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sessionDenials.tracking.RecordDenialWithDetails(
		toolName,
		cloneInputMap(input),
		permission.ReasonClassifier,
		message,
	)
	e.sessionDenials.append(sdkCompatToolName(toolName), toolUseID, input)
}
