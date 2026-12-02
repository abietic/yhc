package tools

import "testing"

func TestAgentRunnerAdmissionReservesSlotsForContinuations(t *testing.T) {
	runner := NewAgentRunnerWithAdmission(2, 1)
	if runner.admitsLaunchLocked(1, false) {
		t.Fatal("new launch consumed a reserved continuation slot")
	}
	if !runner.admitsLaunchLocked(1, true) {
		t.Fatal("continuation did not receive the reserved slot")
	}
	if got := runner.newLaunchLimitError().Error(); got != "agent_runner: new agent capacity reached (1), reserving 1 slots for continuations" {
		t.Fatalf("new admission error = %q", got)
	}
	if got := NewAgentRunner(1).newLaunchLimitError().Error(); got != "agent_runner: max concurrent agents reached (1)" {
		t.Fatalf("default admission error = %q", got)
	}
}
