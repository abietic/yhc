package prefetch

import "github.com/cloudwego/eino/schema"

// SkillPrefetch prefetches skill discoveries.
type SkillPrefetch struct{}

// Start starts a non-blocking skill discovery prefetch.
func (p *SkillPrefetch) Start(messages []*schema.Message) {}

// Collect returns prefetched results (non-blocking).
func (p *SkillPrefetch) Collect() []*schema.Message { return nil }
