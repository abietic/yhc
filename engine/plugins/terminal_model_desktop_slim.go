//go:build desktop_slim

package plugins

// TerminalModel avoids linking the terminal renderer into the Desktop backend.
// Desktop does not instantiate or invoke terminal presentation wrappers.
type TerminalModel = any
