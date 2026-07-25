package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
)

func TestP200PlanDigestIdentifiesExactBytes(t *testing.T) {
	withoutNewline := PlanBytesDigest([]byte("# Plan"))
	withNewline := PlanBytesDigest([]byte("# Plan\n"))
	if withoutNewline == withNewline {
		t.Fatal("Plan digest normalized a trailing newline")
	}
	if !strings.HasPrefix(withoutNewline, "sha256:") ||
		len(withoutNewline) != len("sha256:")+64 ||
		!validPlanDigest(withoutNewline) {
		t.Fatalf("canonical Plan digest = %q", withoutNewline)
	}
	for _, invalid := range []string{
		"",
		" " + withoutNewline,
		strings.ToUpper(withoutNewline),
		planDigestPrefix + strings.ToUpper(
			strings.TrimPrefix(withoutNewline, planDigestPrefix),
		),
		"sha256:00",
		strings.TrimPrefix(withoutNewline, "sha256:"),
	} {
		if validPlanDigest(invalid) {
			t.Fatalf("accepted invalid Plan digest %q", invalid)
		}
	}
}

func TestP200BeginApprovalCapturesExactInitialDigest(t *testing.T) {
	const content = "# Plan\n\n1. preserve exact bytes\n"
	path := p200PreparePlan(t, "digest-session", "", content)
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "digest-session",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
	})
	t.Cleanup(eng.Close)
	if _, err := eng.beginPlanTurn("digest-turn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.endPlanTurn("digest-turn") })

	request, err := eng.beginPlanApproval("digest-request", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, digest, err := ReadPlanReviewSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	state := eng.PlanState()
	if string(data) != content ||
		request.InitialPlanDigest != PlanBytesDigest([]byte(content)) ||
		request.InitialPlanDigest != digest ||
		state.ApprovalInitialDigest != request.InitialPlanDigest ||
		state.ApprovalRequestID != request.RequestID ||
		state.Phase != PlanPhaseAwaitingApproval {
		t.Fatalf("captured Plan review identity request=%#v state=%#v", request, state)
	}
}

func TestP200ApprovalBindsReviewedBytesAtSettlement(t *testing.T) {
	t.Run("unchanged reviewed bytes approve", func(t *testing.T) {
		request, _ := p200ReviewRequest(t, "# Initial\n")
		result := normalizePlanApprovalDecision(
			request,
			p200TypedApproval(request, request.InitialPlanDigest, permission.ModeDefault, false),
		)
		if !result.Allowed() ||
			result.PlanApproval == nil ||
			result.PlanApproval.Outcome != PlanApprovalApprove ||
			!result.PlanApproval.Approved {
			t.Fatalf("unchanged approval = %#v", result)
		}
	})

	t.Run("changed after review fails closed", func(t *testing.T) {
		request, path := p200ReviewRequest(t, "# Initial\n")
		reviewedDigest := request.InitialPlanDigest
		if err := os.WriteFile(path, []byte("# Changed after review\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		result := normalizePlanApprovalDecision(
			request,
			p200TypedApproval(request, reviewedDigest, permission.ModeDefault, false),
		)
		if result.Allowed() ||
			result.PlanApproval == nil ||
			result.PlanApproval.Outcome != PlanApprovalCancel ||
			!strings.Contains(result.Message, "stale") {
			t.Fatalf("stale approval = %#v", result)
		}
	})

	t.Run("reloaded changed bytes can approve", func(t *testing.T) {
		request, path := p200ReviewRequest(t, "# Initial\n")
		changed := []byte("# Externally edited and reloaded\n")
		if err := os.WriteFile(path, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		result := normalizePlanApprovalDecision(
			request,
			p200TypedApproval(
				request,
				PlanBytesDigest(changed),
				permission.ModeAcceptEdits,
				false,
			),
		)
		if !result.Allowed() ||
			result.PlanApproval == nil ||
			result.PlanApproval.ReviewedPlanDigest != PlanBytesDigest(changed) ||
			result.PlanApproval.TargetMode != permission.ModeAcceptEdits {
			t.Fatalf("reloaded approval = %#v", result)
		}
	})
}

func TestP200TypedOutcomesAndLegacyCompatibility(t *testing.T) {
	t.Run("generic allow is not approval", func(t *testing.T) {
		request, _ := p200ReviewRequest(t, "# Plan\n")
		result := normalizePlanApprovalDecision(
			request,
			PermissionInteractionResult{Decision: PermissionAllowOnce},
		)
		if result.Allowed() ||
			result.PlanApproval == nil ||
			result.PlanApproval.Outcome != PlanApprovalCancel ||
			!strings.Contains(result.Message, "structured") {
			t.Fatalf("generic allow = %#v", result)
		}
	})

	t.Run("revise preserves feedback and stays non-approve", func(t *testing.T) {
		request, _ := p200ReviewRequest(t, "# Plan\n")
		result := normalizePlanApprovalDecision(
			request,
			PermissionInteractionResult{
				Decision: PermissionAllowOnce,
				PlanApproval: &PlanApprovalDecision{
					RequestID:    request.RequestID,
					PlanRevision: request.PlanRevision,
					Outcome:      PlanApprovalRevise,
					Feedback:     "cover rollback",
				},
			},
		)
		if result.Allowed() ||
			result.PlanApproval == nil ||
			result.PlanApproval.Outcome != PlanApprovalRevise ||
			result.PlanApproval.Feedback != "cover rollback" ||
			!strings.Contains(result.Message, "cover rollback") {
			t.Fatalf("revise result = %#v", result)
		}
	})

	t.Run("cancel and timeout remain non-approve", func(t *testing.T) {
		request, _ := p200ReviewRequest(t, "# Plan\n")
		result := normalizePlanApprovalDecision(
			request,
			PermissionInteractionResult{
				Decision: PermissionTimedOut,
				PlanApproval: &PlanApprovalDecision{
					RequestID:    request.RequestID,
					PlanRevision: request.PlanRevision,
					Outcome:      PlanApprovalCancel,
				},
			},
		)
		if result.Decision != PermissionTimedOut ||
			result.PlanApproval == nil ||
			result.PlanApproval.Outcome != PlanApprovalCancel ||
			result.PlanApproval.Approved {
			t.Fatalf("timeout result = %#v", result)
		}
	})

	t.Run("legacy approval only accepts unchanged initial bytes", func(t *testing.T) {
		request, path := p200ReviewRequest(t, "# Initial\n")
		legacy := func() PermissionInteractionResult {
			return PermissionInteractionResult{
				Decision: PermissionAllowOnce,
				PlanApproval: &PlanApprovalDecision{
					RequestID:    request.RequestID,
					PlanRevision: request.PlanRevision,
					Approved:     true,
					TargetMode:   permission.ModeDefault,
				},
			}
		}
		if result := normalizePlanApprovalDecision(request, legacy()); !result.Allowed() {
			t.Fatalf("unchanged legacy approval = %#v", result)
		}
		if err := os.WriteFile(path, []byte("# Changed\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		result := normalizePlanApprovalDecision(request, legacy())
		if result.Allowed() || !strings.Contains(result.Message, "stale") {
			t.Fatalf("changed legacy approval = %#v", result)
		}
	})

	t.Run("bypass requires explicit confirmation", func(t *testing.T) {
		request, _ := p200ReviewRequest(t, "# Plan\n")
		result := normalizePlanApprovalDecision(
			request,
			p200TypedApproval(
				request,
				request.InitialPlanDigest,
				permission.ModeBypassPermissions,
				false,
			),
		)
		if result.Allowed() || !strings.Contains(result.Message, "confirmation") {
			t.Fatalf("unconfirmed bypass = %#v", result)
		}
	})
}

func TestP200ApprovalSupportsEveryNonPlanReturnMode(t *testing.T) {
	modes := []permission.Mode{
		permission.ModeDefault,
		permission.ModeAcceptEdits,
		permission.ModeBypassPermissions,
		permission.ModeDontAsk,
		permission.ModeAuto,
		permission.ModeBubble,
	}
	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			request, _ := p200ReviewRequest(t, "# Plan\n")
			result := normalizePlanApprovalDecision(
				request,
				p200TypedApproval(
					request,
					request.InitialPlanDigest,
					mode,
					mode == permission.ModeBypassPermissions,
				),
			)
			if !result.Allowed() ||
				result.PlanApproval == nil ||
				result.PlanApproval.TargetMode != mode {
				t.Fatalf("target %q result = %#v", mode, result)
			}
		})
	}
}

func TestP200IdlePlanAbandonRestoresExactReturnMode(t *testing.T) {
	modes := []permission.Mode{
		permission.ModeDefault,
		permission.ModeAcceptEdits,
		permission.ModeBypassPermissions,
		permission.ModeDontAsk,
		permission.ModeAuto,
		permission.ModeBubble,
	}
	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			eng := NewQueryEngine(QueryEngineConfig{
				SessionID:      "return-" + string(mode),
				CWD:            t.TempDir(),
				PermissionMode: mode,
			})
			t.Cleanup(eng.Close)
			if err := eng.SetPermissionMode(permission.ModePlan); err != nil {
				t.Fatal(err)
			}
			if state := eng.PlanState(); state.ReturnMode != mode ||
				state.Phase != PlanPhaseActive {
				t.Fatalf("active Plan state = %#v", state)
			}
			if err := eng.SetPermissionMode(permission.ModeDefault); err != nil {
				t.Fatal(err)
			}
			if state := eng.PlanState(); state.Phase != PlanPhaseInactive ||
				state.ReturnMode != mode ||
				eng.PermissionMode() != mode {
				t.Fatalf("abandon restored state=%#v mode=%q", state, eng.PermissionMode())
			}
		})
	}
}

func TestP200UserConfirmedBypassCanLeaveIdlePlan(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "confirmed-bypass",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModeDefault,
	})
	t.Cleanup(eng.Close)

	if err := eng.SetPermissionMode(permission.ModePlan); err != nil {
		t.Fatal(err)
	}
	if err := eng.SetPermissionModeConfirmed(
		permission.ModeBypassPermissions,
		false,
	); err == nil || !strings.Contains(err.Error(), "explicit risk confirmation") {
		t.Fatalf("unconfirmed bypass error = %v", err)
	}
	if state := eng.PlanState(); state.Phase != PlanPhaseActive ||
		eng.PermissionMode() != permission.ModePlan {
		t.Fatalf("unconfirmed bypass mutated state=%#v mode=%q", state, eng.PermissionMode())
	}

	if err := eng.SetPermissionModeConfirmed(
		permission.ModeBypassPermissions,
		true,
	); err != nil {
		t.Fatal(err)
	}
	if state := eng.PlanState(); state.Phase != PlanPhaseInactive ||
		state.ReturnMode != permission.ModeDefault ||
		eng.PermissionMode() != permission.ModeBypassPermissions {
		t.Fatalf("confirmed bypass state=%#v mode=%q", state, eng.PermissionMode())
	}
}

func TestP200UserConfirmedTransitionCannotTargetAnotherMode(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "confirmed-target",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
	})
	t.Cleanup(eng.Close)

	_, changed, err := eng.applyPlanTransition(planTransitionRequest{
		Source:    planTransitionUserConfirmed,
		RequestID: "confirmed-target-request",
		Mode:      permission.ModeDefault,
	})
	if err == nil || !strings.Contains(err.Error(), "cannot target") {
		t.Fatalf("user-confirmed non-bypass error = %v", err)
	}
	if changed || eng.PermissionMode() != permission.ModePlan ||
		eng.PlanState().Phase != PlanPhaseActive {
		t.Fatalf("rejected target mutated mode=%q state=%#v", eng.PermissionMode(), eng.PlanState())
	}
}

func TestP200UserConfirmedBypassStillLosesOwnedPlanBoundaries(t *testing.T) {
	t.Run("active turn", func(t *testing.T) {
		eng := NewQueryEngine(QueryEngineConfig{
			SessionID:      "confirmed-active",
			CWD:            t.TempDir(),
			PermissionMode: permission.ModePlan,
		})
		t.Cleanup(eng.Close)
		if _, err := eng.beginPlanTurn("active-turn"); err != nil {
			t.Fatal(err)
		}
		defer eng.endPlanTurn("active-turn")

		err := eng.SetPermissionModeConfirmed(
			permission.ModeBypassPermissions,
			true,
		)
		if !errors.Is(err, ErrPlanTransitionInFlight) {
			t.Fatalf("active turn confirmed bypass error = %v", err)
		}
	})

	t.Run("awaiting approval", func(t *testing.T) {
		p200PreparePlan(t, "confirmed-approval", "", "# Plan")
		eng := NewQueryEngine(QueryEngineConfig{
			SessionID:      "confirmed-approval",
			CWD:            t.TempDir(),
			PermissionMode: permission.ModePlan,
		})
		t.Cleanup(eng.Close)
		if _, err := eng.beginPlanTurn("approval-turn"); err != nil {
			t.Fatal(err)
		}
		if _, err := eng.beginPlanApproval("approval-request", nil); err != nil {
			t.Fatal(err)
		}
		eng.endPlanTurn("approval-turn")

		err := eng.SetPermissionModeConfirmed(
			permission.ModeBypassPermissions,
			true,
		)
		if !errors.Is(err, ErrPlanTransitionInFlight) {
			t.Fatalf("awaiting approval confirmed bypass error = %v", err)
		}
	})
}

func TestP200ExternalModeChangeCannotBypassActiveOrAwaitingBoundary(t *testing.T) {
	path := p200PreparePlan(t, "boundary-session", "", "# Plan")
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:      "boundary-session",
		CWD:            t.TempDir(),
		PermissionMode: permission.ModePlan,
	})
	t.Cleanup(eng.Close)
	if _, err := eng.beginPlanTurn("boundary-turn"); err != nil {
		t.Fatal(err)
	}
	if err := eng.SetPermissionMode(permission.ModeDefault); !errors.Is(
		err,
		ErrPlanTransitionInFlight,
	) {
		t.Fatalf("active turn external change error = %v", err)
	}
	request, err := eng.beginPlanApproval("boundary-approval", nil)
	if err != nil {
		t.Fatal(err)
	}
	eng.endPlanTurn("boundary-turn")
	if err := eng.SetPermissionMode(permission.ModeDefault); !errors.Is(
		err,
		ErrPlanTransitionInFlight,
	) {
		t.Fatalf("awaiting approval external change error = %v", err)
	}
	state := eng.PlanState()
	if state.Phase != PlanPhaseAwaitingApproval ||
		state.ApprovalRequestID != request.RequestID ||
		state.ApprovalInitialDigest != PlanBytesDigest([]byte("# Plan")) ||
		state.PlanFileIdentity != path ||
		eng.PermissionMode() != permission.ModePlan {
		t.Fatalf("external change mutated awaiting state=%#v mode=%q", state, eng.PermissionMode())
	}
}

func TestP200PersistedPlanReturnModeMatrix(t *testing.T) {
	modes := []permission.Mode{
		permission.ModeDefault,
		permission.ModeAcceptEdits,
		permission.ModeBypassPermissions,
		permission.ModeDontAsk,
		permission.ModeAuto,
		permission.ModeBubble,
	}
	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			state, restoredMode, warnings := restorePersistedPlanState(
				&session.PersistedPlanState{
					Version: session.PersistedPlanStateVersion,
					Phase:   string(PlanPhaseActive),
					PlanFileIdentity: filepath.Join(
						t.TempDir(),
						".claude",
						"plans",
						"persisted.md",
					),
					ReturnMode: string(mode),
					Revision:   3,
				},
				string(permission.ModePlan),
				"persisted",
				"",
				permission.ModeDefault,
				false,
			)
			if state.ReturnMode != mode ||
				state.Phase != PlanPhaseActive ||
				restoredMode != permission.ModePlan ||
				containsSessionWarning(warnings, "return mode") {
				t.Fatalf(
					"restored %q state=%#v mode=%q warnings=%#v",
					mode,
					state,
					restoredMode,
					warnings,
				)
			}
		})
	}
}

func p200ReviewRequest(
	t *testing.T,
	content string,
) (*PlanApprovalRequest, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plan.md")
	data := []byte(content)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return &PlanApprovalRequest{
		RequestID:         "review-request",
		PlanRevision:      7,
		PlanFileIdentity:  path,
		InitialPlanDigest: PlanBytesDigest(data),
		ReturnMode:        permission.ModeDefault,
	}, path
}

func p200TypedApproval(
	request *PlanApprovalRequest,
	reviewedDigest string,
	target permission.Mode,
	confirmed bool,
) PermissionInteractionResult {
	return PermissionInteractionResult{
		Decision: PermissionAllowOnce,
		PlanApproval: &PlanApprovalDecision{
			RequestID:          request.RequestID,
			PlanRevision:       request.PlanRevision,
			Outcome:            PlanApprovalApprove,
			ReviewedPlanDigest: reviewedDigest,
			TargetMode:         target,
			Confirmed:          confirmed,
		},
	}
}
