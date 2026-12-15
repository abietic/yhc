//go:build !desktop_slim

package plugins

import tea "charm.land/bubbletea/v2"

// TerminalModel is an alias, rather than a wrapper, so the full CLI keeps the
// established TerminalApplication.WrapModel API exactly.
type TerminalModel = tea.Model
