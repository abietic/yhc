package permission

import "testing"

func TestDenialTrackingRecordDenial(t *testing.T) {
	state := NewDenialTrackingState()
	if state.ConsecutiveDenials != 0 || state.TotalDenials != 0 {
		t.Fatal("expected fresh state to be zero")
	}

	state.RecordDenial()
	if state.ConsecutiveDenials != 1 {
		t.Fatalf("expected consecutive=1, got %d", state.ConsecutiveDenials)
	}
	if state.TotalDenials != 1 {
		t.Fatalf("expected total=1, got %d", state.TotalDenials)
	}

	state.RecordDenial()
	if state.ConsecutiveDenials != 2 || state.TotalDenials != 2 {
		t.Fatalf("expected consecutive=2 total=2, got %d/%d", state.ConsecutiveDenials, state.TotalDenials)
	}
}

func TestDenialTrackingRecordSuccessResetsConsecutive(t *testing.T) {
	state := NewDenialTrackingState()
	state.RecordDenial()
	state.RecordDenial()
	state.RecordSuccess()

	if state.ConsecutiveDenials != 0 {
		t.Fatalf("expected consecutive=0 after success, got %d", state.ConsecutiveDenials)
	}
	if state.TotalDenials != 2 {
		t.Fatalf("expected total=2 preserved after success, got %d", state.TotalDenials)
	}
}

func TestShouldFallbackToPromptingConsecutive(t *testing.T) {
	state := NewDenialTrackingState()

	// Below threshold
	for i := 0; i < DenialLimits.MaxConsecutive-1; i++ {
		state.RecordDenial()
	}
	if state.ShouldFallbackToPrompting() {
		t.Fatal("should not fallback below consecutive threshold")
	}

	// At threshold
	state.RecordDenial()
	if !state.ShouldFallbackToPrompting() {
		t.Fatal("should fallback at consecutive threshold")
	}
}

func TestShouldFallbackToPromptingTotal(t *testing.T) {
	state := NewDenialTrackingState()

	// Accumulate total denials with resets to avoid consecutive trigger
	for i := 0; i < DenialLimits.MaxTotal-1; i++ {
		state.RecordDenial()
		state.RecordSuccess()
	}
	// At this point total = MaxTotal-1, consecutive = 0
	if state.ShouldFallbackToPrompting() {
		t.Fatal("should not fallback below total threshold")
	}

	state.RecordDenial()
	// Now total = MaxTotal, consecutive = 1
	if !state.ShouldFallbackToPrompting() {
		t.Fatal("should fallback at total threshold")
	}
}

func TestDenialLimitsValues(t *testing.T) {
	if DenialLimits.MaxConsecutive != 3 {
		t.Fatalf("expected MaxConsecutive=3, got %d", DenialLimits.MaxConsecutive)
	}
	if DenialLimits.MaxTotal != 20 {
		t.Fatalf("expected MaxTotal=20, got %d", DenialLimits.MaxTotal)
	}
}
