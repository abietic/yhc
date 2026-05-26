package prefetch

import "github.com/cloudwego/eino/schema"

// MemoryPrefetch prefetches relevant memory files.
type MemoryPrefetch struct{}

// Start starts a non-blocking memory prefetch.
func (p *MemoryPrefetch) Start(messages []*schema.Message) {}

// Collect returns prefetched results (non-blocking).
func (p *MemoryPrefetch) Collect() []*schema.Message { return nil }
