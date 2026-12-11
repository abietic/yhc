package compact

import (
	"context"

	"github.com/cloudwego/eino/schema"
)

// PreparationRequest describes the route already bound by the host. EmitSnip
// publishes a stable boundary before any subsequent micro-compaction or collapse.
type PreparationRequest struct {
	Messages      []*schema.Message
	Source        string
	Model         string
	ContextWindow int
	EmitSnip      func(*schema.Message)
}

// ContextPreparation projects active history for one model request. The host
// resolves the route after Budget and publishes snip events at their original position.
type ContextPreparation interface {
	Budget([]*schema.Message) []*schema.Message
	Prepare(context.Context, PreparationRequest) ([]*schema.Message, int, error)
}

// PrefetchKind identifies a best-effort automatic attachment. Explicit tool
// calls remain available regardless of this policy.
type PrefetchKind string

const (
	PrefetchMemory PrefetchKind = "memory"
	PrefetchSkill  PrefetchKind = "skill"
)

// PrefetchPolicy is optional on a ContextPreparation. The query runtime owns
// when an attachment is collected and projected. Context implementations that
// do not implement this interface retain the default of enabling both kinds.
type PrefetchPolicy interface {
	AllowsPrefetch(PrefetchKind) bool
}

// ToolResultPreviewCandidate describes one fresh, eligible result in an
// over-budget group. Contents, stored previews and other sessions stay private.
type ToolResultPreviewCandidate struct {
	ToolUseID string
	ToolName  string
	SizeBytes int
}

// ToolResultPreviewPolicy is optional on a ContextPreparation. Higher priorities
// are shortened first, with ties resolved in message order. The host owns the
// budget, formatting, stored decisions and exempt tools.
type ToolResultPreviewPolicy interface {
	ToolResultPreviewPriority(ToolResultPreviewCandidate) int
}

// OldestPreviewFirstContext keeps standard preparation and shortens older
// eligible results first when their aggregate output exceeds the host budget.
type OldestPreviewFirstContext struct{ StandardContext }

func (OldestPreviewFirstContext) ToolResultPreviewPriority(ToolResultPreviewCandidate) int {
	return 0
}

type StandardContext struct{}

func (StandardContext) Budget(messages []*schema.Message) []*schema.Message {
	return ApplyToolResultBudget(messages, nil, nil, nil)
}

func (StandardContext) Prepare(_ context.Context, req PreparationRequest) ([]*schema.Message, int, error) {
	snip := SnipCompactIfNeededForContextWindow(req.Messages, req.Model, &req.ContextWindow)
	if snip.BoundaryMessage != nil && req.EmitSnip != nil {
		req.EmitSnip(snip.BoundaryMessage)
	}
	micro := MicrocompactForContextWindow(snip.Messages, req.Source, req.Model, &req.ContextWindow)
	collapsed := ApplyCollapsesForContextWindow(micro.Messages, req.Source, req.Model, nil, &req.ContextWindow)
	return collapsed.Messages, snip.TokensFreed, nil
}

// BudgetOnlyContext preserves history after applying the per-tool output budget.
type BudgetOnlyContext struct{ StandardContext }

func (BudgetOnlyContext) Prepare(_ context.Context, req PreparationRequest) ([]*schema.Message, int, error) {
	return req.Messages, 0, nil
}

// CompactionPolicy chooses transformations. The host owns hook execution,
// retry admission, hard capacity limits and publishing the durable boundary.
type CompactionPolicy interface {
	Auto([]*schema.Message, string, *CompactTracking, int, string, *AutoCompactParams) (*AutoCompactResult, int, *CompactTracking)
	Manual(context.Context, []*schema.Message, int, LLMCompactOptions) (*AutoCompactResult, error)
	Drain([]*schema.Message, string) *DrainResult
	Reactive([]*schema.Message, string, string) *BasicReactiveResult
}

type StandardCompaction struct{}

func (StandardCompaction) Auto(messages []*schema.Message, source string, tracking *CompactTracking, saved int, model string, params *AutoCompactParams) (*AutoCompactResult, int, *CompactTracking) {
	return AutoCompact(messages, source, tracking, saved, model, params)
}

func (StandardCompaction) Manual(ctx context.Context, messages []*schema.Message, tokens int, opts LLMCompactOptions) (*AutoCompactResult, error) {
	return BuildLLMAutoCompact(ctx, messages, tokens, opts)
}

func (StandardCompaction) Drain(messages []*schema.Message, source string) *DrainResult {
	return RecoverFromOverflow(messages, source)
}

func (StandardCompaction) Reactive(messages []*schema.Message, source, reason string) *BasicReactiveResult {
	return TryReactiveCompact(messages, source, reason)
}

// PartialCompaction tries summarizing the older prefix before a full automatic summary.
type PartialCompaction struct{ StandardCompaction }

func (PartialCompaction) Auto(messages []*schema.Message, source string, tracking *CompactTracking, saved int, model string, params *AutoCompactParams) (*AutoCompactResult, int, *CompactTracking) {
	opts := AutoCompactParams{PreferPartial: true}
	if params != nil {
		opts = *params
		opts.PreferPartial = true
	}
	return AutoCompact(messages, source, tracking, saved, model, &opts)
}
