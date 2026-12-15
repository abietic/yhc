package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/internal/identity"
)

func prepareConfiguredSessionResume(
	ctx context.Context,
	profile *plugins.RuntimeProfile,
	resumeID string,
	confirmLegacyStopped bool,
) (*session.SessionInfo, error) {
	resumeID = strings.TrimSpace(resumeID)
	if resumeID == "" {
		return nil, nil
	}
	cwd, cwdErr := os.Getwd()
	if cwdErr != nil {
		return nil, fmt.Errorf("resume session %s: resolve current directory: %w", resumeID, cwdErr)
	}
	storage := profile.StorageProvider()
	info, err := session.AdmitDefaultSessionResumeWithStorage(ctx, storage, cwd, resumeID)
	if err == nil {
		return &info, nil
	}
	if !errors.Is(err, session.ErrLegacySessionImportRequired) ||
		!confirmLegacyStopped {
		return nil, fmt.Errorf("resume session %s: %w", resumeID, err)
	}
	target, ok := session.LegacySessionImportTarget(err)
	if !ok {
		return nil, fmt.Errorf("resume session %s: %w", resumeID, err)
	}
	userRoots, rootsErr := session.DefaultSessionImportUserRoots()
	if rootsErr != nil {
		return nil, fmt.Errorf("resume session %s: %w", resumeID, rootsErr)
	}
	_, importErr := session.ImportSessionForResume(ctx, session.ImportRequest{
		Target:               target,
		UserRoots:            userRoots,
		ConfirmLegacyStopped: true,
	})
	if importErr != nil && !errors.Is(
		importErr,
		session.ErrSessionImportAlreadyCommitted,
	) {
		return nil, fmt.Errorf("resume session %s: %w", resumeID, importErr)
	}
	info, err = session.AdmitDefaultSessionResumeWithStorage(ctx, storage, cwd, resumeID)
	if err != nil {
		return nil, fmt.Errorf("resume session %s after import: %w", resumeID, err)
	}
	return &info, nil
}

func resumeConfiguredSession(
	ctx context.Context,
	eng *engine.QueryEngine,
	resumeSource *session.SessionInfo,
	stderr io.Writer,
) error {
	if resumeSource == nil {
		return nil
	}
	resumed, err := eng.SessionService().ResumeInfo(ctx, *resumeSource)
	if err != nil {
		return fmt.Errorf("resume session %s: %w", resumeSource.SessionID, err)
	}
	if stderr != nil {
		fmt.Fprintf(stderr, "Resumed session %s (%d messages)\n", resumed.SessionID, len(resumed.Messages))
	}
	return nil
}

func printResumeHint(w io.Writer, eng *engine.QueryEngine) {
	if w == nil || eng == nil || eng.SessionID() == "" {
		return
	}
	_, _ = fmt.Fprintf(w, "\nResume this session with:\n  %s resume %s\n", identity.CommandName, eng.SessionID())
}
