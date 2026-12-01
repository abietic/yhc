package cmd

import (
	"context"
	"errors"
	"testing"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
)

type rejectingSessionAdmissionStorage struct {
	session.Storage
	err   error
	calls int
}

func (s *rejectingSessionAdmissionStorage) AdmitResume(
	_ context.Context,
	_ session.ResumeAdmissionRequest,
) (session.SessionInfo, error) {
	s.calls++
	return session.SessionInfo{}, s.err
}

func TestPrepareConfiguredSessionResumeUsesProfileStorage(t *testing.T) {
	prepareInspectionCLIProject(t)
	want := errors.New("selected storage rejected admission")
	storage := &rejectingSessionAdmissionStorage{err: want}
	profile, err := plugins.NewRuntimeProfile(
		plugins.NewSessionStorageModule("test.rejecting-storage", storage),
	)
	if err != nil {
		t.Fatalf("new runtime profile: %v", err)
	}
	if err := plugins.UpdateSelection(config.UserPluginProfilePath(), func(s *plugins.Selection) error {
		return s.Core.Set("persistence", "test.rejecting-storage")
	}); err != nil {
		t.Fatal(err)
	}
	command := newRootCommand()
	command.SetContext(context.WithValue(t.Context(), runtimeProfileKey{}, profile))
	command.SetArgs([]string{"--resume", "saved-session"})
	err = command.Execute()
	if !errors.Is(err, want) {
		t.Fatalf("prepare resume error = %v, want selected storage error", err)
	}
	if storage.calls != 1 {
		t.Fatalf("selected storage admission calls = %d, want 1", storage.calls)
	}
}
