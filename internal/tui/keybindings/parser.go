package keybindings

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// KeyPattern represents a parsed key combination.
type KeyPattern struct {
	Key   string
	Ctrl  bool
	Alt   bool // meta
	Shift bool
	Super bool // cmd on macOS
}

// ParseKeyPattern parses a keystroke pattern string like "ctrl+shift+k" into a KeyPattern.
// Mirrors src/keybindings/parser.ts parseKeystroke.
func ParseKeyPattern(pattern string) KeyPattern {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(pattern)), "+")
	kp := KeyPattern{}

	for _, part := range parts {
		switch part {
		case "ctrl":
			kp.Ctrl = true
		case "alt", "meta":
			kp.Alt = true
		case "shift":
			kp.Shift = true
		case "super", "cmd":
			kp.Super = true
		default:
			kp.Key = part
		}
	}
	return kp
}

// MatchesKeyMsg returns true if this pattern matches the given Bubble Tea key message.
func (kp KeyPattern) MatchesKeyMsg(msg tea.KeyMsg) bool {
	msgType := msg.Type
	msgRunes := msg.Runes
	msgAlt := msg.Alt

	// Handle special key types
	switch {
	case kp.Ctrl && kp.Key != "":
		// ctrl+letter combinations
		expected := ctrlKeyType(kp.Key)
		if expected != tea.KeyNull {
			return msgType == expected
		}
		// ctrl+special
		if kp.Key == "c" && msgType == tea.KeyCtrlC {
			return true
		}
	case kp.Alt && kp.Key != "":
		if !msgAlt {
			return false
		}
		if len(msgRunes) == 1 {
			return strings.EqualFold(string(msgRunes), kp.Key)
		}
		return keyTypeName(msgType) == kp.Key
	}

	// Named keys
	switch kp.Key {
	case "enter":
		return msgType == tea.KeyEnter
	case "escape", "esc":
		return msgType == tea.KeyEscape
	case "tab":
		if kp.Shift {
			return msgType == tea.KeyShiftTab
		}
		return msgType == tea.KeyTab
	case "space":
		return msgType == tea.KeySpace || (len(msgRunes) == 1 && msgRunes[0] == ' ')
	case "backspace":
		return msgType == tea.KeyBackspace
	case "delete":
		return msgType == tea.KeyDelete
	case "up":
		if kp.Shift {
			return msgType == tea.KeyShiftUp
		}
		if kp.Ctrl {
			return msgType == tea.KeyCtrlUp
		}
		return msgType == tea.KeyUp
	case "down":
		if kp.Shift {
			return msgType == tea.KeyShiftDown
		}
		if kp.Ctrl {
			return msgType == tea.KeyCtrlDown
		}
		return msgType == tea.KeyDown
	case "left":
		if kp.Shift {
			return msgType == tea.KeyShiftLeft
		}
		if kp.Ctrl {
			return msgType == tea.KeyCtrlLeft
		}
		return msgType == tea.KeyLeft
	case "right":
		if kp.Shift {
			return msgType == tea.KeyShiftRight
		}
		if kp.Ctrl {
			return msgType == tea.KeyCtrlRight
		}
		return msgType == tea.KeyRight
	case "home":
		return msgType == tea.KeyHome
	case "end":
		return msgType == tea.KeyEnd
	case "pageup", "pgup":
		return msgType == tea.KeyPgUp
	case "pagedown", "pgdn":
		return msgType == tea.KeyPgDown
	}

	// Single character keys
	if len(kp.Key) == 1 && !kp.Ctrl && !kp.Alt {
		if len(msgRunes) == 1 {
			actual := strings.ToLower(string(msgRunes))
			return actual == kp.Key
		}
	}

	return false
}

// String returns the canonical string representation of the key pattern.
func (kp KeyPattern) String() string {
	var parts []string
	if kp.Ctrl {
		parts = append(parts, "ctrl")
	}
	if kp.Alt {
		parts = append(parts, "meta")
	}
	if kp.Shift {
		parts = append(parts, "shift")
	}
	if kp.Super {
		parts = append(parts, "cmd")
	}
	if kp.Key != "" {
		parts = append(parts, kp.Key)
	}
	return strings.Join(parts, "+")
}

func ctrlKeyType(key string) tea.KeyType {
	if len(key) != 1 {
		return tea.KeyNull
	}
	ch := key[0]
	if ch >= 'a' && ch <= 'z' {
		return tea.KeyType(int(tea.KeyCtrlA) + int(ch-'a'))
	}
	return tea.KeyNull
}

func keyTypeName(kt tea.KeyType) string {
	switch kt {
	case tea.KeyUp:
		return "up"
	case tea.KeyDown:
		return "down"
	case tea.KeyLeft:
		return "left"
	case tea.KeyRight:
		return "right"
	case tea.KeyEnter:
		return "enter"
	case tea.KeyEscape:
		return "escape"
	case tea.KeyTab:
		return "tab"
	case tea.KeySpace:
		return "space"
	case tea.KeyBackspace:
		return "backspace"
	case tea.KeyDelete:
		return "delete"
	default:
		return ""
	}
}
