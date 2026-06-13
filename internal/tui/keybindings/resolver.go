package keybindings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
)

// Resolver resolves key events to actions based on context priority.
// Mirrors src/keybindings/resolver.ts.
type Resolver struct {
	mu       sync.RWMutex
	blocks   []Block
	compiled map[Context][]compiledBinding
}

type compiledBinding struct {
	pattern KeyPattern
	action  Action
	raw     string // original key string for display
}

// NewResolver creates a new keybinding resolver with default bindings.
func NewResolver() *Resolver {
	r := &Resolver{}
	r.SetBindings(DefaultBindings())
	return r
}

// SetBindings replaces all bindings and recompiles the lookup table.
func (r *Resolver) SetBindings(blocks []Block) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.blocks = blocks
	r.compiled = make(map[Context][]compiledBinding)

	for _, block := range blocks {
		var bindings []compiledBinding
		for key, action := range block.Bindings {
			bindings = append(bindings, compiledBinding{
				pattern: ParseKeyPattern(key),
				action:  action,
				raw:     key,
			})
		}
		r.compiled[block.Context] = bindings
	}
}

// Resolve finds the action for a key event given the active contexts.
// Contexts are checked in order (first match wins, like CSS specificity).
// The Global context is always checked last.
func (r *Resolver) Resolve(msg tea.KeyMsg, activeContexts ...Context) (Action, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Check specific contexts first
	for _, ctx := range activeContexts {
		if ctx == ContextGlobal {
			continue // Global checked last
		}
		if action, ok := r.matchInContext(ctx, msg); ok {
			return action, true
		}
	}

	// Always check Global last
	if action, ok := r.matchInContext(ContextGlobal, msg); ok {
		return action, true
	}

	return "", false
}

func (r *Resolver) matchInContext(ctx Context, msg tea.KeyMsg) (Action, bool) {
	bindings, exists := r.compiled[ctx]
	if !exists {
		return "", false
	}
	for _, b := range bindings {
		if b.pattern.MatchesKeyMsg(msg) {
			return b.action, true
		}
	}
	return "", false
}

// GetBindingsForContext returns all key->action mappings for a context.
func (r *Resolver) GetBindingsForContext(ctx Context) map[string]Action {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make(map[string]Action)
	if bindings, ok := r.compiled[ctx]; ok {
		for _, b := range bindings {
			result[b.raw] = b.action
		}
	}
	return result
}

// GetKeyForAction returns the key pattern string for a given action in a context.
// Returns empty string if not found. Used for display purposes.
func (r *Resolver) GetKeyForAction(ctx Context, action Action) string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if bindings, ok := r.compiled[ctx]; ok {
		for _, b := range bindings {
			if b.action == action {
				return b.raw
			}
		}
	}
	// Fallback to Global
	if ctx != ContextGlobal {
		if bindings, ok := r.compiled[ContextGlobal]; ok {
			for _, b := range bindings {
				if b.action == action {
					return b.raw
				}
			}
		}
	}
	return ""
}

// LoadUserBindings loads user keybindings from the config directory.
// User bindings override defaults for the same context+key combinations.
// Mirrors src/keybindings/loadUserBindings.ts.
func (r *Resolver) LoadUserBindings(configDir string) error {
	path := filepath.Join(configDir, "keybindings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // no user config
		}
		return err
	}

	var config struct {
		Bindings []struct {
			Context  string            `json:"context"`
			Bindings map[string]string `json:"bindings"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return err
	}

	// Merge user bindings on top of defaults
	merged := make([]Block, len(r.blocks))
	copy(merged, r.blocks)

	for _, userBlock := range config.Bindings {
		ctx := Context(userBlock.Context)
		found := false
		for i, existing := range merged {
			if existing.Context == ctx {
				for key, actionStr := range userBlock.Bindings {
					if actionStr == "" {
						// null/empty = unbind
						delete(merged[i].Bindings, key)
					} else {
						merged[i].Bindings[key] = Action(actionStr)
					}
				}
				found = true
				break
			}
		}
		if !found {
			bindings := make(map[string]Action)
			for key, actionStr := range userBlock.Bindings {
				if actionStr != "" {
					bindings[key] = Action(actionStr)
				}
			}
			merged = append(merged, Block{Context: ctx, Bindings: bindings})
		}
	}

	r.SetBindings(merged)
	return nil
}

// ReservedShortcuts are keys that cannot be rebound by users.
// Mirrors src/keybindings/reservedShortcuts.ts.
var ReservedShortcuts = map[string]bool{
	"ctrl+c": true,
	"ctrl+d": true,
}

// IsReserved returns true if the given key pattern is reserved and cannot be rebound.
func IsReserved(key string) bool {
	return ReservedShortcuts[key]
}
