package cmd

import (
	"testing"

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
