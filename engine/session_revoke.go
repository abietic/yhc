package engine

import "errors"

// RevokeSessionModule releases a linked module's opt-in Session resources for
// this engine only. It neither uninstalls a package nor edits the profile. Hosts
// must call it between turns, after draining any direct registry users
// (including borrowers). Previously copied handlers are not invalidated.
// Disposers must not reenter the session lifecycle.
func (e *QueryEngine) RevokeSessionModule(name string) error {
	if err := e.ensureRestoreStagingCommitted(); err != nil {
		return err
	}
	// Reserve the same admission slot as commands, submissions and in-place
	// resume. Do not hold the plan or engine lock while calling plugin code.
	id := "revoke-module-" + generateUUID()
	if _, err := e.beginPlanTurn(id); err != nil {
		return err
	}
	defer e.endPlanTurn(id)
	e.mu.Lock()
	closed := e.promptRouteClosed
	e.mu.Unlock()
	if closed || e.profileScope == nil {
		return errors.New("no active session module scope")
	}
	return e.profileScope.RevokeModule(name)
}
