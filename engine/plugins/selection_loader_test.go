package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoaderSelectionPrefersInstalledPackageAndIgnoresAutomaticDuplicate(t *testing.T) {
	automatic := t.TempDir()
	installed := t.TempDir()
	writePluginManifest(t, filepath.Join(automatic, "sample"), `{"name":"sample","version":"automatic"}`)
	writePluginManifest(t, installed, `{"name":"sample","version":"installed"}`)

	loader := NewLoaderWithOptions(LoaderOptions{Dirs: []string{automatic}, Selection: Selection{
		Packages: map[string]SelectedPackage{"sample": {Path: installed, Enabled: true}},
	}})
	if err := loader.Load(); err != nil {
		t.Fatal(err)
	}
	plugin, ok := loader.Get("sample")
	if !ok || plugin.Directory != installed || plugin.Version != "installed" {
		t.Fatalf("selected package did not win: %#v", plugin)
	}
}

func TestLoaderSelectionDisabledDoesNotReadTrackedPackageAndSuppressesAutomatic(t *testing.T) {
	root := t.TempDir()
	disabled := filepath.Join(root, "sample")
	writePluginManifest(t, disabled, `{not-json`)

	loader := NewLoaderWithOptions(LoaderOptions{Dirs: []string{root}, Selection: Selection{
		Packages: map[string]SelectedPackage{"sample": {Path: disabled, Enabled: false}},
	}})
	if err := loader.Load(); err != nil {
		t.Fatalf("disabled tracked package should not be read: %v", err)
	}
	if _, ok := loader.Get("sample"); ok {
		t.Fatal("disabled package was activated")
	}
}

func TestLoaderSelectionRejectsBrokenInstalledPackageAndKeepsPreviousSnapshot(t *testing.T) {
	installed := t.TempDir()
	writePluginManifest(t, installed, `{"name":"sample","version":"one"}`)
	loader := NewLoaderWithOptions(LoaderOptions{Selection: Selection{
		Packages: map[string]SelectedPackage{"sample": {Path: installed, Enabled: true}},
	}})
	if err := loader.Load(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(`{not-json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := loader.Load(); err == nil {
		t.Fatal("broken selected package was accepted")
	}
	plugin, ok := loader.Get("sample")
	if !ok || plugin.Version != "one" {
		t.Fatalf("failed selection reload changed snapshot: %#v", plugin)
	}
}

func TestInspectLocalPackageUsesRuntimeValidation(t *testing.T) {
	installed := t.TempDir()
	writePluginManifest(t, installed, `{"name":"Sample","commands":[{"name":"broken","filePath":"missing.md"}]}`)
	if _, err := InspectLocalPackage(installed); err == nil {
		t.Fatal("invalid command was accepted")
	}
	writePluginManifest(t, installed, `{"name":"Sample","commands":[{"name":"ready","description":"ready"}]}`)
	name, err := InspectLocalPackage(installed)
	if err != nil || name != "sample" {
		t.Fatalf("InspectLocalPackage = %q, %v", name, err)
	}
}

func TestLoaderSelectionCopiesMapsAndCanDisableBundledWorkflows(t *testing.T) {
	selection := Selection{Modules: map[string]bool{"yhc.workflows": false}}
	loader := NewLoaderWithOptions(LoaderOptions{Selection: selection})
	selection.Modules["yhc.workflows"] = true
	candidate, err := loader.BuildCommandGeneration()
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range candidate.Sources {
		if source.Name == "yhc-workflows" {
			t.Fatal("bundled workflows were loaded")
		}
	}
}

func TestLoaderSelectionRejectsNameMismatch(t *testing.T) {
	installed := t.TempDir()
	writePluginManifest(t, installed, `{"name":"actual"}`)
	loader := NewLoaderWithOptions(LoaderOptions{Selection: Selection{
		Packages: map[string]SelectedPackage{"expected": {Path: installed, Enabled: true}},
	}})
	if err := loader.Load(); err == nil {
		t.Fatal("selected package name mismatch was accepted")
	} else if !strings.Contains(err.Error(), "declares plugin name") {
		t.Fatalf("unexpected error: %v", err)
	}
}
