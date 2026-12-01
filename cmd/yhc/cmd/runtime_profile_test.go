package cmd

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/provider"
)

func TestRuntimeProfileReachesExecAndSkipsModelForInspection(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	failure := errors.New("offline test provider")
	modelCalls, commandCalls := 0, 0
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "offline", Configure: func(f *plugins.RuntimeFactories) error {
		f.NewModelRuntime = func(context.Context, provider.ConfiguredRuntimeOptions) (*provider.Runtime, error) {
			modelCalls++
			return nil, failure
		}
		base := f.NewCommands
		f.NewCommands = func() *commands.Registry { commandCalls++; return base() }
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })
	os.Args = []string{"yhc", "plugins", "validate"}
	if err := ExecuteWithProfile(t.Context(), profile); err != nil {
		t.Fatal(err)
	}
	if modelCalls != 0 || commandCalls != 1 {
		t.Fatalf("inspection called models=%d commands=%d", modelCalls, commandCalls)
	}
	os.Args = []string{"yhc", "exec", "hello"}
	if err := ExecuteWithProfile(t.Context(), profile); err == nil || modelCalls != 1 {
		t.Fatalf("exec returned %v after %d model calls", err, modelCalls)
	}
}
