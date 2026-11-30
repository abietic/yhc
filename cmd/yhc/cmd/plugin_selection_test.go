package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/plugins"
)

func TestPluginSelectionCLIInstallDisableAndRollback(t *testing.T) {
	prepareInspectionCLIProject(t)
	path := filepath.Join(t.TempDir(), "plugin.json")
	valid := []byte(`{"name":"example","commands":[{"name":"inspect","description":"test package"}]}`)
	if err := os.WriteFile(path, valid, 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) inspectionTestEnvelope {
		t.Helper()
		args = append(append([]string{"plugins"}, args...), "--output-format", "json")
		stdout, stderr, err := executeSessionCLI(context.Background(), t, args...)
		if err != nil || stderr != "" {
			t.Fatalf("%v: %v %s", args, err, stderr)
		}
		return decodeInspectionEnvelope(t, stdout)
	}
	list := func() pluginInspectionOutput {
		t.Helper()
		var result pluginInspectionOutput
		if err := json.Unmarshal(run("list").Result, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	run("install", filepath.Dir(path))
	if got := list(); !got.Packages["example"].Enabled || got.Candidate.EnabledPlugins != 1 {
		t.Fatalf("after install: %#v", got)
	}
	run("disable", "example")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := executeSessionCLI(context.Background(), t, "plugins", "enable", "example")
	if err == nil {
		t.Fatal("broken package was enabled")
	}
	if got := list(); got.Packages["example"].Enabled || got.Candidate.EnabledPlugins != 0 {
		t.Fatalf("after failed enable: %#v", got)
	}
	run("disable", "yhc.workflows")
	if got := list(); got.Modules["yhc.workflows"] || got.Candidate.BundledPacks != 0 {
		t.Fatalf("after disabling workflows: %#v", got)
	}
	if err := os.WriteFile(path, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	run("enable", "example")
	run("uninstall", "example")
	selection, err := plugins.ReadSelection(config.UserPluginProfilePath())
	if err != nil || len(selection.Packages) != 0 || selection.Modules["yhc.workflows"] {
		t.Fatalf("persisted profile: %#v, %v", selection, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("uninstall removed the source: %v", err)
	}
	if _, err := os.Stat(config.UserConfigPath()); !os.IsNotExist(err) {
		t.Fatalf("unexpected model settings write: %v", err)
	}
}

func TestPluginSelectionRejectsRemovingInstalledDependency(t *testing.T) {
	prepareInspectionCLIProject(t)
	root := t.TempDir()
	ctx := t.Context()
	for _, manifest := range []plugins.PluginManifest{{Name: "base"}, {Name: "review", RequiresPackages: []string{"base"}}} {
		dir := filepath.Join(root, manifest.Name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := executeSessionCLI(ctx, t, "plugins", "install", dir); err != nil {
			t.Fatal(err)
		}
	}
	path := config.UserPluginProfilePath()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"disable", "uninstall"} {
		if _, _, err := executeSessionCLI(ctx, t, "plugins", verb, "base"); err == nil {
			t.Fatalf("%s removed a required package", verb)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("%s changed the saved selection: %v", verb, err)
		}
	}
	if _, _, err := executeSessionCLI(ctx, t, "plugins", "disable", "review"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := executeSessionCLI(ctx, t, "plugins", "uninstall", "base"); err != nil {
		t.Fatal(err)
	}
}
