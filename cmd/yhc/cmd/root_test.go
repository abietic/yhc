package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/permission"
)

func TestResolvePermissionMode(t *testing.T) {
	tests := []struct {
		name           string
		yolo           bool
		flagMode       string
		configuredMode string
		want           permission.Mode
	}{
		{
			name:           "yolo overrides explicit and configured modes",
			yolo:           true,
			flagMode:       string(permission.ModePlan),
			configuredMode: string(permission.ModeAcceptEdits),
			want:           permission.ModeBypassPermissions,
		},
		{
			name:           "explicit mode overrides configured mode",
			flagMode:       string(permission.ModePlan),
			configuredMode: string(permission.ModeAcceptEdits),
			want:           permission.ModePlan,
		},
		{
			name:           "configured mode is used without flags",
			configuredMode: string(permission.ModeAcceptEdits),
			want:           permission.ModeAcceptEdits,
		},
		{
			name: "default mode is used without configuration",
			want: permission.ModeDefault,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldYolo := yoloFlag
			oldPermissionMode := permissionModeFlag
			t.Cleanup(func() {
				yoloFlag = oldYolo
				permissionModeFlag = oldPermissionMode
			})

			yoloFlag = tt.yolo
			permissionModeFlag = tt.flagMode

			var appConfig *config.Config
			if tt.configuredMode != "" {
				appConfig = &config.Config{PermissionMode: tt.configuredMode}
			}

			if got := resolvePermissionMode(appConfig); got != tt.want {
				t.Fatalf("resolvePermissionMode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrintResumeHintUsesExecutableResumeCommand(t *testing.T) {
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		SessionID: "session-test-123",
		CWD:       t.TempDir(),
	})
	t.Cleanup(eng.Close)

	var output bytes.Buffer
	printResumeHint(&output, eng)
	if !strings.Contains(output.String(), "eino-agent resume session-test-123") {
		t.Fatalf("resume hint = %q", output.String())
	}
}

func TestResumeCommandAcceptsSessionID(t *testing.T) {
	if err := resumeCmd.Args(resumeCmd, []string{"session-test-123"}); err != nil {
		t.Fatalf("resume command rejected session ID: %v", err)
	}
	if err := resumeCmd.Args(resumeCmd, nil); err == nil {
		t.Fatal("resume command accepted missing session ID")
	}
}
