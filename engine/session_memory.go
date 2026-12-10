package engine

import (
	"fmt"
	"path/filepath"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/plugins"
)

const (
	defaultSharedMemoryRetention  = 500
	defaultSessionMemoryRetention = 100
)

// memoryRetention selects how many entries the existing durable memory store
// retains for shared long-session and per-session scopes.
type memoryRetention struct {
	SharedLimit  int
	SessionLimit int
}

func (r memoryRetention) valid() bool {
	return r.SharedLimit > 0 && r.SessionLimit > 0
}

var memoryRetentionService = plugins.NewRuntimeService[memoryRetention]("session memory retention")

// NewMemoryRetentionModule contributes a linked retention policy. It changes
// only pruning limits. The engine continues to choose paths and owns recovery.
func NewMemoryRetentionModule(name string, sharedLimit, sessionLimit int) plugins.RuntimeModule {
	retention := memoryRetention{SharedLimit: sharedLimit, SessionLimit: sessionLimit}
	return plugins.RuntimeModule{Name: name, Configure: func(f *plugins.RuntimeFactories) error {
		if !retention.valid() {
			return fmt.Errorf("memory retention module %q requires positive shared and session limits", name)
		}
		return memoryRetentionService.Provide(f, retention)
	}}
}

func memoryRetentionFor(profile *plugins.RuntimeProfile) memoryRetention {
	defaults := memoryRetention{
		SharedLimit:  defaultSharedMemoryRetention,
		SessionLimit: defaultSessionMemoryRetention,
	}
	if retention, ok := memoryRetentionService.Lookup(profile.Factories()); ok {
		return retention
	}
	return defaults
}

func sessionMemoryStore(profile *plugins.RuntimeProfile, dir, id string, shared bool) *compact.MemoryStore {
	retention := memoryRetentionFor(profile)
	if shared {
		return compact.NewMemoryStore(filepath.Join(dir, "memory"), retention.SharedLimit)
	}
	return compact.NewMemoryStore(filepath.Join(dir, id), retention.SessionLimit)
}

type sessionMemoryPhase uint8

const (
	memoryOnOpen sessionMemoryPhase = iota
	memoryOnRestore
)

// Embedders may request shared storage on open even without a model. Restore
// shares memory only for a root session capable of running background work.
func (e *QueryEngine) bindSessionMemory(phase sessionMemoryPhase) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cfg := &e.config
	shared := cfg.EnableLongSessionServices
	if phase == memoryOnRestore {
		shared = shared && cfg.AgentID == "" && cfg.ChatModel != nil
	}
	e.memoryStore = sessionMemoryStore(cfg.RuntimeProfile, cfg.TranscriptDir, cfg.SessionID, shared)
}
