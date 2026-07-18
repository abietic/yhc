package engine

import "context"

type fixtureQueryKernelContextKey struct{}

type queryKernelKind string

const (
	queryKernelLegacy       queryKernelKind = "legacy"
	queryKernelADK          queryKernelKind = "adk"
	queryKernelProjectGraph queryKernelKind = "project_graph"
)

type queryKernelRequest struct {
	params               QueryParams
	deps                 *QueryDeps
	consumedCommandUUIDs *[]string
	beforeModelRound     func(*ToolUseContext) error
	yield                func(QueryEvent)
}

// queryKernel is the internal compatibility boundary for one query-loop owner.
// Direct Query remains Legacy; QueryEngine may bind one session-pinned kernel.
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

// withFixtureQueryKernel is package-private deterministic test plumbing. It
// does not add a QueryEngine configuration surface or permit a production
// session to switch kernels.
func withFixtureQueryKernel(
	ctx context.Context,
	kernel queryKernel,
) context.Context {
	return context.WithValue(ctx, fixtureQueryKernelContextKey{}, kernel)
}

func fixtureQueryKernelFromContext(ctx context.Context) queryKernel {
	if ctx == nil {
		return nil
	}
	kernel, _ := ctx.Value(fixtureQueryKernelContextKey{}).(queryKernel)
	return kernel
}
