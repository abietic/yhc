package mcp

import (
	"context"
	"fmt"
	"sync"
)

const (
	ToolGateActive      = "active"
	ToolGatePausing     = "pausing"
	ToolGatePaused      = "paused"
	ToolGateUnavailable = "unavailable"
)

// ToolCallGate owns manual-control admission for a single connected MCP
// client. A zero-valued gate starts active and permits every tool.
// When observationTool is configured, every resume requires one successful
// observation before any other tool can be dispatched.
type ToolCallGate struct {
	mu              sync.Mutex
	state           string
	epoch           uint64
	inFlight        uint64
	observationTool string
	observedEpoch   uint64
}

type toolGateContextKey struct{}

type toolGateContextBinding struct {
	gate  *ToolCallGate
	epoch uint64
}

func NewToolCallGate(observationTool string) *ToolCallGate {
	return &ToolCallGate{observationTool: observationTool}
}

func (g *ToolCallGate) Status() (string, uint64) {
	if g == nil {
		return ToolGateActive, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.normalizedState(), g.epoch
}

// BindContext captures the current admission epoch for one model turn. A
// request prepared before a manual-control transition remains rejected after
// return, even if a newer turn has refreshed the shared tab.
func (g *ToolCallGate) BindContext(ctx context.Context) context.Context {
	if g == nil {
		return ctx
	}
	_, epoch := g.Status()
	return context.WithValue(ctx, toolGateContextKey{}, toolGateContextBinding{gate: g, epoch: epoch})
}

// Transition closes future admission immediately. It does not wait for an
// already-dispatched request, which completes independently and then marks the
// gate paused. Resume requires the caller's current epoch.
func (g *ToolCallGate) Transition(action string, expected uint64) error {
	if g == nil {
		return fmt.Errorf("mcp: tool gate is unavailable")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	switch action {
	case "pause":
		if g.normalizedState() != ToolGateActive || expected != g.epoch {
			return fmt.Errorf("mcp: tool gate transition rejected")
		}
		g.epoch++
		if g.inFlight == 0 {
			g.state = ToolGatePaused
		} else {
			g.state = ToolGatePausing
		}
		return nil
	case "resume":
		if g.normalizedState() != ToolGatePaused || expected != g.epoch {
			return fmt.Errorf("mcp: tool gate transition rejected")
		}
		g.epoch++
		g.state = ToolGateActive
		g.observedEpoch = 0
		return nil
	default:
		return fmt.Errorf("mcp: invalid tool gate action")
	}
}

type toolGateAdmission struct {
	gate  *ToolCallGate
	epoch uint64
	tool  string
	once  sync.Once
}

func (g *ToolCallGate) begin(ctx context.Context, tool string) (*toolGateAdmission, error) {
	if g == nil {
		return nil, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if binding, ok := ctx.Value(toolGateContextKey{}).(toolGateContextBinding); ok && binding.gate == g && binding.epoch != g.epoch {
		return nil, fmt.Errorf("mcp: tool call belongs to an earlier manual-control epoch")
	}
	if g.normalizedState() != ToolGateActive {
		return nil, fmt.Errorf("mcp: manual control is active")
	}
	if g.observationTool != "" && tool != g.observationTool && g.observedEpoch != g.epoch {
		return nil, fmt.Errorf("mcp: observe the shared tab before another tool call")
	}
	g.inFlight++
	return &toolGateAdmission{gate: g, epoch: g.epoch, tool: tool}, nil
}

func (a *toolGateAdmission) finish(uncertain, observationSucceeded bool) {
	if a == nil || a.gate == nil {
		return
	}
	a.once.Do(func() {
		g := a.gate
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.inFlight > 0 {
			g.inFlight--
		}
		if uncertain {
			g.state = ToolGateUnavailable
		} else if observationSucceeded && g.normalizedState() == ToolGateActive && a.epoch == g.epoch && a.tool == g.observationTool {
			g.observedEpoch = a.epoch
		}
		if g.normalizedState() == ToolGatePausing && g.inFlight == 0 {
			g.state = ToolGatePaused
		}
	})
}

func (g *ToolCallGate) normalizedState() string {
	if g.state == "" {
		return ToolGateActive
	}
	return g.state
}
