package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// DialogAction is the result of a dialog handling a key event.
type DialogAction interface {
	dialogAction()
}

// DialogActionNone means the dialog consumed the key but took no action.
type DialogActionNone struct{}

func (DialogActionNone) dialogAction() {}

// DialogActionClose requests that the front dialog be closed.
type DialogActionClose struct{}

func (DialogActionClose) dialogAction() {}

// DialogActionResult carries a result string from the dialog.
type DialogActionResult struct {
	Value string
}

func (DialogActionResult) dialogAction() {}

// StackableDialog is the interface for dialogs that can participate in the
// dialog stack. Existing dialogs are NOT required to implement this — the
// stack is opt-in and coexists with the legacy visibility-flag system.
type StackableDialog interface {
	DialogID() string
	HandleDialogKey(msg tea.KeyMsg) DialogAction
	RenderOverlay(base string, width, height int) string
}

// DialogStack manages a stack of StackableDialog instances.
// The front (last) dialog receives key events first.
type DialogStack struct {
	stack     []StackableDialog
	graceTime time.Time // grace period: absorb keys until this time
}

// Push adds a dialog to the top of the stack.
func (ds *DialogStack) Push(d StackableDialog) {
	ds.stack = append(ds.stack, d)
}

// PushWithGrace pushes a dialog and starts a 200ms grace period during
// which keystrokes are absorbed (prevents in-flight keys from accidentally
// triggering the new dialog).
func (ds *DialogStack) PushWithGrace(d StackableDialog) {
	ds.stack = append(ds.stack, d)
	ds.graceTime = time.Now().Add(200 * time.Millisecond)
}

// Pop removes the front (topmost) dialog.
func (ds *DialogStack) Pop() {
	if len(ds.stack) > 0 {
		ds.stack = ds.stack[:len(ds.stack)-1]
	}
}

// PopByID removes the dialog with the given ID.
func (ds *DialogStack) PopByID(id string) {
	for i, d := range ds.stack {
		if d.DialogID() == id {
			ds.stack = append(ds.stack[:i], ds.stack[i+1:]...)
			return
		}
	}
}

// Front returns the topmost dialog, or nil if empty.
func (ds *DialogStack) Front() StackableDialog {
	if len(ds.stack) == 0 {
		return nil
	}
	return ds.stack[len(ds.stack)-1]
}

// IsEmpty returns true if no dialogs are on the stack.
func (ds *DialogStack) IsEmpty() bool {
	return len(ds.stack) == 0
}

// Contains checks if a dialog with the given ID is on the stack.
func (ds *DialogStack) Contains(id string) bool {
	for _, d := range ds.stack {
		if d.DialogID() == id {
			return true
		}
	}
	return false
}

// HandleKey dispatches a key event to the front dialog.
// Returns the action and true if consumed, or nil and false if stack is empty.
// During the grace period, keys are absorbed (returns DialogActionNone, true).
func (ds *DialogStack) HandleKey(msg tea.KeyMsg) (DialogAction, bool) {
	if len(ds.stack) == 0 {
		return nil, false
	}
	// Grace period: absorb keystrokes
	if !ds.graceTime.IsZero() && time.Now().Before(ds.graceTime) {
		return DialogActionNone{}, true
	}
	ds.graceTime = time.Time{}
	return ds.Front().HandleDialogKey(msg), true
}

// RenderOverlays applies all dialog overlays back-to-front on the base view.
func (ds *DialogStack) RenderOverlays(base string, width, height int) string {
	result := base
	for _, d := range ds.stack {
		result = d.RenderOverlay(result, width, height)
	}
	return result
}

// Len returns the number of dialogs on the stack.
func (ds *DialogStack) Len() int {
	return len(ds.stack)
}
