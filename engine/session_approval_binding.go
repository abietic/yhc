package engine

import "github.com/abietic/yhc/engine/permission"

// sessionApprovalBinding preserves the ownership decision made at engine
// construction. An injected tracker belongs to the embedding root, while an
// engine-created tracker initially loads the selected project store.
type sessionApprovalBinding struct {
	approvalTracker *permission.ApprovalTracker
	owned           bool
}

func newSessionApprovalBinding(
	injected *permission.ApprovalTracker,
) sessionApprovalBinding {
	if injected != nil {
		return sessionApprovalBinding{approvalTracker: injected}
	}
	return sessionApprovalBinding{
		approvalTracker: permission.NewApprovalTracker(),
		owned:           true,
	}
}

func (b sessionApprovalBinding) loadInitial(projectRoot string, administration bool) {
	if administration || !b.owned {
		return
	}
	b.loadProject(projectRoot)
}

// reloadForProject is only called after a resumed session has committed.
// Replacing project approvals then preserves the existing restore publication
// boundary and keeps an injected tracker's pointer identity.
func (b sessionApprovalBinding) reloadForProject(projectRoot string) {
	if b.approvalTracker == nil {
		return
	}
	b.approvalTracker.RevokeAll()
	b.loadProject(projectRoot)
}

func (b sessionApprovalBinding) loadProject(projectRoot string) {
	if b.approvalTracker == nil {
		return
	}
	if approvalsPath, err := permission.ApprovalStorePath(projectRoot); err == nil {
		_ = b.approvalTracker.LoadFrom(approvalsPath)
	}
}

func (b sessionApprovalBinding) bindExecutor(executor *SubAgentExecutor) {
	if executor != nil {
		executor.ParentApprovals = b.approvalTracker
	}
}
