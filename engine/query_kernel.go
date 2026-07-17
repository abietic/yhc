package engine

import "context"

type queryKernelKind string

const (
	queryKernelLegacy queryKernelKind = "legacy"
	queryKernelADK    queryKernelKind = "adk"
)

type queryKernelRequest struct {
	params               QueryParams
	deps                 *QueryDeps
	consumedCommandUUIDs *[]string
	yield                func(QueryEvent)
}

// queryKernel is the internal compatibility boundary for one query-loop owner.
// Production selection is intentionally fixed to legacy until P13.6.
type queryKernel interface {
	kind() queryKernelKind
	run(context.Context, queryKernelRequest) Terminal
}

type legacyQueryKernel struct{}

func (legacyQueryKernel) kind() queryKernelKind {
	return queryKernelLegacy
}

func (legacyQueryKernel) run(ctx context.Context, request queryKernelRequest) Terminal {
	return queryLoop(
		ctx,
		request.params,
		request.deps,
		request.consumedCommandUUIDs,
		request.yield,
	)
}

func productionQueryKernel() queryKernel {
	return legacyQueryKernel{}
}
