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

// QueueOrder controls ordering within one durable priority band.
type QueueOrder string

const (
	QueueOrderFIFO      QueueOrder = "fifo"
	QueueOrderUserFirst QueueOrder = "user-first"
)

// Policy is copied at host composition. Allow must be pure and concurrency-safe.
// A zero value preserves the standard activity set and agent concurrency.
type Policy struct {
	MaxConcurrentAgents int
	ReserveResumeSlots  int
	QueueOrder          QueueOrder
	Allow               func(Activity) bool
}

func (p Policy) Allows(activity Activity) bool { return p.Allow == nil || p.Allow(activity) }

func (p Policy) AgentLimit() int {
	if p.MaxConcurrentAgents > 0 && p.MaxConcurrentAgents < DefaultAgentLimit {
		return p.MaxConcurrentAgents
	}
	return DefaultAgentLimit
}

func (p Policy) NewAgentLimit() int {
	limit := p.AgentLimit() - p.ReserveResumeSlots
	if limit < 1 {
		return 1
	}
	return limit
}

func (p Policy) InputQueueOrder() QueueOrder {
	if p.QueueOrder == QueueOrderUserFirst {
		return QueueOrderUserFirst
	}
	return QueueOrderFIFO
}

// Rank orders work only after the durable runtime has matched a priority
// band. Zero is admitted first.
func (order QueueOrder) Rank(isUserPrompt bool) int {
	if order == QueueOrderUserFirst && isUserPrompt {
		return 0
	}
	return 1
}
