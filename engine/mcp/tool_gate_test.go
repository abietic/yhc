package mcp

import "testing"

func TestToolCallGatePausesAfterInFlightCallAndRequiresObservationAfterResume(t *testing.T) {
	gate := NewToolCallGate("browser_snapshot")
	state, epoch := gate.Status()
	if state != ToolGateActive || epoch != 0 {
		t.Fatalf("initial status = %q,%d", state, epoch)
	}
	call, err := gate.begin(t.Context(), "browser_click")
	if err != nil {
		t.Fatal(err)
	}
	if err := gate.Transition("pause", 0); err != nil {
		t.Fatal(err)
	}
	if state, epoch = gate.Status(); state != ToolGatePausing || epoch != 1 {
		t.Fatalf("pausing status = %q,%d", state, epoch)
	}
	if _, err := gate.begin(t.Context(), "browser_snapshot"); err == nil {
		t.Fatal("call admitted while manual control is active")
	}
	call.finish(false, false)
	if state, epoch = gate.Status(); state != ToolGatePaused || epoch != 1 {
		t.Fatalf("paused status = %q,%d", state, epoch)
	}
	if err := gate.Transition("resume", epoch); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.begin(t.Context(), "browser_click"); err == nil {
		t.Fatal("write admitted before observation after return")
	}
	observe, err := gate.begin(t.Context(), "browser_snapshot")
	if err != nil {
		t.Fatal(err)
	}
	observe.finish(false, true)
	write, err := gate.begin(t.Context(), "browser_click")
	if err != nil {
		t.Fatal(err)
	}
	write.finish(false, false)
}

func TestToolCallGateMakesUncertainCallUnavailable(t *testing.T) {
	gate := NewToolCallGate("browser_snapshot")
	call, err := gate.begin(t.Context(), "browser_snapshot")
	if err != nil {
		t.Fatal(err)
	}
	call.finish(true, false)
	if state, _ := gate.Status(); state != ToolGateUnavailable {
		t.Fatalf("status = %q, want unavailable", state)
	}
	if _, err := gate.begin(t.Context(), "browser_snapshot"); err == nil {
		t.Fatal("unavailable gate admitted a call")
	}
}

func TestToolCallGateDoesNotCountBusinessObservationError(t *testing.T) {
	gate := NewToolCallGate("browser_snapshot")
	if err := gate.Transition("pause", 0); err != nil {
		t.Fatal(err)
	}
	_, epoch := gate.Status()
	if err := gate.Transition("resume", epoch); err != nil {
		t.Fatal(err)
	}
	observation, err := gate.begin(t.Context(), "browser_snapshot")
	if err != nil {
		t.Fatal(err)
	}
	observation.finish(false, false)
	if _, err := gate.begin(t.Context(), "browser_click"); err == nil {
		t.Fatal("business-error observation opened write admission")
	}
}

func TestToolCallGateRejectsEarlierBoundContextAfterReturn(t *testing.T) {
	gate := NewToolCallGate("browser_snapshot")
	oldContext := gate.BindContext(t.Context())
	if err := gate.Transition("pause", 0); err != nil {
		t.Fatal(err)
	}
	_, epoch := gate.Status()
	if err := gate.Transition("resume", epoch); err != nil {
		t.Fatal(err)
	}
	refresh, err := gate.begin(t.Context(), "browser_snapshot")
	if err != nil {
		t.Fatal(err)
	}
	refresh.finish(false, true)
	if _, err := gate.begin(oldContext, "browser_click"); err == nil {
		t.Fatal("old turn context was admitted after a newer observation")
	}
}

func TestTurnRetainsBothMountedGateEpochs(t *testing.T) {
	browser, computer := NewToolCallGate("snapshot"), NewToolCallGate("observe")
	turn := computer.BindContext(browser.BindContext(t.Context()))
	if err := browser.Transition("pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := browser.Transition("resume", 1); err != nil {
		t.Fatal(err)
	}
	observation, err := browser.begin(browser.BindContext(t.Context()), "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	observation.finish(false, true)
	if _, err := browser.begin(turn, "click"); err == nil {
		t.Fatal("mounting computer hid the browser turn epoch")
	}
	action, err := computer.begin(turn, "press")
	if err != nil {
		t.Fatal("browser takeover affected computer", err)
	}
	action.finish(false, false)
}
