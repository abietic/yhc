// Package scheduling defines the optional work a host can admit in a session.
package scheduling

// Activity is an existing runtime action. Policies cannot start workers.
type Activity string

const (
	MemoryUpdate Activity = "memory_update"
	Extraction   Activity = "extraction"
	Dream        Activity = "dream"
	Cron         Activity = "cron"
	Wakeup       Activity = "wakeup"
)

const DefaultAgentLimit = 4

// Policy is copied at host composition. Allow must be pure and concurrency-safe.
// A zero value preserves the standard activity set and agent concurrency.
type Policy struct {
	MaxConcurrentAgents int
	Allow               func(Activity) bool
}

func (p Policy) Allows(activity Activity) bool { return p.Allow == nil || p.Allow(activity) }

func (p Policy) AgentLimit() int {
	if p.MaxConcurrentAgents > 0 && p.MaxConcurrentAgents < DefaultAgentLimit {
		return p.MaxConcurrentAgents
	}
	return DefaultAgentLimit
}
