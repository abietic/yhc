package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/abietic/yhc/engine"
)

func emitExecutionContainmentStartupDiagnostic(stderr io.Writer, eng *engine.QueryEngine) {
	if stderr == nil || eng == nil {
		return
	}
	code, message := eng.ExecutionContainmentStartupDiagnostic()
	if code == "" || message == "" {
		return
	}
	fmt.Fprintf(stderr, "Warning [%s]: %s\n", code, message)
}

func permissionReviewDiagnostic(review *engine.PermissionReviewEvent) string {
	if review == nil {
		return ""
	}
	tool := permissionReviewDiagnosticToken(review.CanonicalTool, "tool")
	switch review.Phase {
	case engine.PermissionReviewChecking:
		return fmt.Sprintf("permission review shadow checking: %s", tool)
	case engine.PermissionReviewCompleted:
		decision := permissionReviewDiagnosticToken(review.Decision, "unknown")
		reason := permissionReviewDiagnosticToken(review.ReasonCode, "unknown")
		return fmt.Sprintf(
			"permission review shadow completed: %s %s/%s",
			tool,
			decision,
			reason,
		)
	case engine.PermissionReviewUnavailable:
		reason := permissionReviewDiagnosticToken(review.ReasonCode, "unavailable")
		return fmt.Sprintf(
			"permission review shadow unavailable: %s %s",
			tool,
			reason,
		)
	default:
		return ""
	}
}

func permissionReviewDiagnosticToken(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 64 {
		return fallback
	}
	for _, character := range value {
		if character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' ||
			character == '_' || character == '-' || character == '.' {
			continue
		}
		return fallback
	}
	return value
}

func modelFallbackNotice(attempt *engine.ModelAttemptEvent) string {
	if attempt == nil ||
		attempt.Phase != engine.ModelAttemptStarted ||
		attempt.AttemptIndex <= 0 ||
		attempt.SwitchCount <= 0 ||
		!isSafeModelProfileID(attempt.Profile) {
		return ""
	}
	return fmt.Sprintf(
		"Model fallback: profile %s after overload (switch %d)",
		attempt.Profile,
		attempt.SwitchCount,
	)
}

func isSafeModelProfileID(profile string) bool {
	if len(profile) == 0 || len(profile) > 64 ||
		profile[0] < 'a' || profile[0] > 'z' {
		return false
	}
	for index := 1; index < len(profile); index++ {
		character := profile[index]
		if character >= 'a' && character <= 'z' ||
			character >= '0' && character <= '9' ||
			character == '.' || character == '_' || character == '-' {
			continue
		}
		return false
	}
	return true
}
