package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// NotificationSeverity represents the severity level of a notification.
type NotificationSeverity int

const (
	NotifyInfo    NotificationSeverity = iota // informational (default)
	NotifySuccess                             // positive outcome
	NotifyWarning                             // attention required
	NotifyError                               // error occurred
)

// Notification represents a single toast notification.
type Notification struct {
	Message   string
	Severity  NotificationSeverity
	CreatedAt time.Time
	Duration  time.Duration // auto-dismiss duration; 0 = use default
}

// NotificationStack manages a stack of toast notifications.
// Newest notifications are appended to the end; oldest are dismissed first.
type NotificationStack struct {
	items      []Notification
	maxVisible int           // max notifications shown at once
	defaultTTL time.Duration // default auto-dismiss duration
}

const (
	defaultNotificationTTL  = 5 * time.Second
	defaultMaxVisibleNotify = 3
)

// NewNotificationStack creates a notification stack with default settings.
func NewNotificationStack() *NotificationStack {
	return &NotificationStack{
		maxVisible: defaultMaxVisibleNotify,
		defaultTTL: defaultNotificationTTL,
	}
}

// Push adds a new notification to the stack.
// If the stack exceeds maxVisible, the oldest is evicted immediately.
func (ns *NotificationStack) Push(msg string, severity NotificationSeverity) {
	dur := ns.defaultTTL
	ns.items = append(ns.items, Notification{
		Message:   msg,
		Severity:  severity,
		CreatedAt: time.Now(),
		Duration:  dur,
	})
	// Evict oldest if exceeding max visible
	for len(ns.items) > ns.maxVisible {
		ns.items = ns.items[1:]
	}
}

// PushWithDuration adds a notification with a custom auto-dismiss duration.
func (ns *NotificationStack) PushWithDuration(msg string, severity NotificationSeverity, dur time.Duration) {
	ns.items = append(ns.items, Notification{
		Message:   msg,
		Severity:  severity,
		CreatedAt: time.Now(),
		Duration:  dur,
	})
	for len(ns.items) > ns.maxVisible {
		ns.items = ns.items[1:]
	}
}

// Prune removes expired notifications. Call on each tick/render.
func (ns *NotificationStack) Prune() {
	now := time.Now()
	pruned := ns.items[:0]
	for _, n := range ns.items {
		ttl := n.Duration
		if ttl == 0 {
			ttl = ns.defaultTTL
		}
		if now.Sub(n.CreatedAt) <= ttl {
			pruned = append(pruned, n)
		}
	}
	ns.items = pruned
}

// Active returns the currently visible notifications (after pruning expired ones).
func (ns *NotificationStack) Active() []Notification {
	ns.Prune()
	return ns.items
}

// HasActive returns true if there are any visible notifications.
func (ns *NotificationStack) HasActive() bool {
	ns.Prune()
	return len(ns.items) > 0
}

// Clear removes all notifications.
func (ns *NotificationStack) Clear() {
	ns.items = nil
}

// Count returns the number of active (non-expired) notifications.
func (ns *NotificationStack) Count() int {
	ns.Prune()
	return len(ns.items)
}

// Render renders the notification stack as a multi-line string.
// Each notification is rendered with severity-appropriate styling.
func (ns *NotificationStack) Render(styles Styles, width int) string {
	return ns.RenderWithEnvironment(defaultRenderEnvironment(styles), width)
}

func (ns *NotificationStack) RenderWithEnvironment(
	env RenderEnvironment,
	width int,
) string {
	env = env.normalized()
	active := ns.Active()
	if len(active) == 0 {
		return ""
	}

	var lines []string
	for _, n := range active {
		lines = append(lines, renderNotificationLine(env, n, width, ""))
	}

	return strings.Join(lines, "\n")
}

// RenderSingleLine renders the most recent notification as a single line
// (for embedding in the status bar when space is limited).
func (ns *NotificationStack) RenderSingleLine(styles Styles, width int) string {
	return ns.RenderSingleLineWithEnvironment(defaultRenderEnvironment(styles), width)
}

func (ns *NotificationStack) RenderSingleLineWithEnvironment(
	env RenderEnvironment,
	width int,
) string {
	env = env.normalized()
	active := ns.Active()
	if len(active) == 0 {
		return ""
	}
	// Show most recent notification
	n := active[len(active)-1]
	suffix := ""
	if len(active) > 1 {
		suffix = fmt.Sprintf(" (+%d)", len(active)-1)
	}
	return renderNotificationLine(env, n, width, suffix)
}

func renderNotificationLine(
	env RenderEnvironment,
	notification Notification,
	width int,
	suffix string,
) string {
	profile := env.profile
	icon, style := notificationStyle(env.styles, notification.Severity)
	prefix := icon + " "
	prefixWidth := profile.measure(prefix, 0)
	suffixWidth := profile.measure(suffix, prefixWidth)
	messageWidth := max(0, width-prefixWidth-suffixWidth)
	message := contentEllipsize(
		profile,
		notification.Message,
		messageWidth,
		prefixWidth,
		"\u2026",
	)
	return contentProjectLine(
		profile,
		prefix+style.Render(message)+suffix,
		width,
		0,
	)
}

// notificationStyle returns the icon and text style for a severity level.
func notificationStyle(styles Styles, severity NotificationSeverity) (string, lipgloss.Style) {
	switch severity {
	case NotifySuccess:
		return styles.ToolSuccess.Render("\u2713"), styles.ToolSuccess
	case NotifyWarning:
		return styles.Warning.Render("\u26a0"), styles.Warning
	case NotifyError:
		return styles.Error.Render("\u2717"), styles.Error
	default: // NotifyInfo
		return styles.Subtle.Render("\u2022"), styles.Subtle
	}
}

// TUINotificationHandler implements engine/notify.NotificationHandler
// to bridge engine notifications into the TUI notification stack.
type TUINotificationHandler struct {
	stack *NotificationStack
}

// NewTUINotificationHandler creates a handler that feeds into the given stack.
func NewTUINotificationHandler(stack *NotificationStack) *TUINotificationHandler {
	return &TUINotificationHandler{stack: stack}
}

// Notify receives an engine notification and displays it as a TUI toast.
func (h *TUINotificationHandler) Notify(_ context.Context, title, body, severity string) error {
	var sev NotificationSeverity
	switch severity {
	case "success":
		sev = NotifySuccess
	case "warning":
		sev = NotifyWarning
	case "error":
		sev = NotifyError
	default:
		sev = NotifyInfo
	}

	msg := title
	if body != "" {
		msg = title + ": " + body
	}
	h.stack.Push(msg, sev)
	return nil
}
