package config

import "testing"

func TestDefaultMaxTurnsSupportsMultiStepAgentWork(t *testing.T) {
	if got := DefaultConfig().MaxTurns; got != DefaultMaxTurns {
		t.Fatalf("DefaultConfig MaxTurns = %d, want %d", got, DefaultMaxTurns)
	}
	if got := DefaultSettings().MaxTurns; got != DefaultMaxTurns {
		t.Fatalf("DefaultSettings MaxTurns = %d, want %d", got, DefaultMaxTurns)
	}
	if DefaultMaxTurns < 40 {
		t.Fatalf("DefaultMaxTurns = %d, too low for multi-step coding work", DefaultMaxTurns)
	}
}
