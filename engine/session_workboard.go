package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/internal/workboard"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

var sessionWorkService = plugins.NewScopeService[*sessionWorkBinding]("session task binding")

// One session view of a root lineage. Task tools and child executors borrow
// the same facade; only a successful restore changes its active target.
type sessionWorkBinding struct {
	taskManager        *tools.TaskManager
	logicalWorkAdapter *workboard.LogicalWorkAdapter
	logicalWorkErr     error
	workBoardShadow    *workboard.Shadow
	defaults           workboard.AdapterConfig
}

func newSessionWorkBinding(tasks *tools.TaskManager, runner *tools.AgentRunner, gate *sessionDeletionGate, clock func() time.Time) sessionWorkBinding {
	return sessionWorkBinding{taskManager: tasks, defaults: workboard.AdapterConfig{
		Clock: clock, SettlementSnapshot: workboardSettlementSnapshot(runner), MutationAdmission: gate.open,
	}}
}

func (b *sessionWorkBinding) config(sessionID, agentID, dir string) workboard.AdapterConfig {
	cfg := b.defaults
	cfg.SessionID, cfg.Dir = sessionID, dir
	cfg.LeaderScope = tools.TodoScope{SessionID: sessionID, AgentID: agentID}
	return cfg
}

func (b *sessionWorkBinding) start(config *QueryEngineConfig, mode queryEngineConstructionOptions) {
	cfg := b.config(config.SessionID, config.AgentID, config.TranscriptDir)
	b.logicalWorkAdapter, b.logicalWorkErr = b.openAuthority(cfg, config.logicalWorkAdapter, mode.administration || mode.restoreStaging)
	b.workBoardShadow = config.workBoardShadow
	if b.workBoardShadow == nil && config.WorkBoardShadow && strings.TrimSpace(config.AgentID) == "" && !mode.administration && !mode.restoreStaging {
		b.workBoardShadow = workboard.NewShadow(workboard.Config{SessionID: cfg.SessionID, Dir: cfg.Dir})
	}
}

func (b *sessionWorkBinding) openAuthority(cfg workboard.AdapterConfig, inherited *workboard.LogicalWorkAdapter, passive bool) (*workboard.LogicalWorkAdapter, error) {
	bound, exists := b.taskManager.BoundAuthority()
	switch {
	case inherited != nil && !exists:
		return nil, fmt.Errorf("workboard authority: shared TaskManager is not bound")
	case inherited != nil && bound != inherited:
		return nil, fmt.Errorf("workboard authority: inherited adapter does not own the shared TaskManager")
	case inherited == nil && passive:
		store, err := workboard.NewStore(workboard.StoreConfig{SessionID: cfg.SessionID, Dir: cfg.Dir})
		if err == nil {
			_, err = store.Inspect()
		}
		return nil, err
	case !exists:
		return workboard.BindLogicalWorkAdapter(cfg, b.taskManager)
	}
	adapter, ok := bound.(*workboard.LogicalWorkAdapter)
	if !ok {
		return nil, fmt.Errorf("workboard authority: shared TaskManager has an incompatible authority")
	}
	err := adapter.RegisterTodoScope(cfg.LeaderScope, nil)
	adapter.BindSettlementSnapshot(cfg.SettlementSnapshot)
	adapter.BindMutationAdmission(cfg.MutationAdmission)
	return adapter, err
}

// Only the restoring engine owns this candidate. The pointer is consumed at
// publication, so retrying a later plugin cannot re-activate a live adapter.
type preparedSessionWork struct {
	candidate *workboard.LogicalWorkAdapter
}

func (b *sessionWorkBinding) prepare(sessionID, agentID, dir, currentID string, forkSeed func(string) (tools.TaskManagerSnapshot, bool)) (*preparedSessionWork, error) {
	seed, exists := forkSeed(sessionID)
	if !exists {
		seed = tools.TaskManagerSnapshot{NextID: 1}
		if currentID == sessionID && b.logicalWorkAdapter != nil {
			seed = b.logicalWorkAdapter.LegacyTaskSnapshot()
		}
	}
	adapter, err := workboard.NewLogicalWorkAdapter(b.config(sessionID, agentID, dir), seed)
	if err != nil {
		return nil, err
	}
	return &preparedSessionWork{candidate: adapter}, nil
}

// The caller holds the restore boundary. For a live authority it must hold
// the returned guard through publication of the new engine identity.
func (p *preparedSessionWork) begin(b *sessionWorkBinding, beforePublish func() error) (*workboard.LogicalWorkAdapter, func(), error) {
	active := b.logicalWorkAdapter
	var release func()
	var err error
	if active == nil {
		active = p.candidate
		err = active.BindPrepared(b.taskManager, beforePublish)
	} else {
		release, err = active.BeginActivation(p.candidate, beforePublish)
	}
	if err != nil {
		return nil, nil, err
	}
	p.candidate = nil
	return active, release, nil
}

func (e *QueryEngine) commitStagedWork(p *preparedSessionWork) error {
	if p == nil || p.candidate == nil || e.administrationOnly {
		return nil
	}
	active, release, err := p.begin(&e.sessionWorkBinding, nil)
	if err != nil {
		return err
	}
	if release != nil {
		defer release()
	}
	e.mu.Lock()
	e.logicalWorkAdapter, e.logicalWorkErr = active, nil
	e.subagentExecutor.inheritWork(&e.sessionWorkBinding)
	e.mu.Unlock()
	return nil
}
