package cmd

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/permission"
)

func TestConfigureHeadlessPermissionsNeverInstallsInteractivePrompt(t *testing.T) {
	for _, mode := range []permission.Mode{permission.ModeDefault, permission.ModeBypassPermissions} {
		var stderr bytes.Buffer
		cfg := engine.QueryEngineConfig{
			PermissionMode: mode,
			PermissionPrompt: func(context.Context, engine.PermissionPromptRequest) engine.PermissionInteractionResult {
				return engine.PermissionInteractionResult{Decision: engine.PermissionAllowAlways}
			},
		}
		configureHeadlessPermissions(&cfg, &stderr)
		if cfg.PermissionPrompt != nil {
			t.Fatalf("mode %q retained an interactive permission prompt", mode)
		}

		allowed, reason := cfg.CanUseTool(context.Background(), "Bash", nil, nil)
		if mode == permission.ModeBypassPermissions {
			if !allowed || reason != "" || stderr.Len() != 0 {
				t.Fatalf("bypass result = (%v, %q), stderr %q", allowed, reason, stderr.String())
			}
			continue
		}
		if allowed || !strings.Contains(reason, "no interactive permission prompt") {
			t.Fatalf("default result = (%v, %q)", allowed, reason)
		}
		if !strings.Contains(stderr.String(), "permission denied: Bash") {
			t.Fatalf("missing diagnostic denial: %q", stderr.String())
		}
	}
}
