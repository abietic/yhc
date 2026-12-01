package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestWorkbenchPanelsOrderSelectionAndCopies(t *testing.T) {
	fields := []string{"session_id"}
	profile, err := NewRuntimeProfile(
		RuntimeModule{Name: "consumer", Requires: []string{"provider"}, WorkbenchPanels: []WorkbenchPanel{{ID: "details", Title: "Details", Fields: fields}}},
		RuntimeModule{Name: "provider", WorkbenchPanels: []WorkbenchPanel{{Owner: "forged", ID: "details", Title: "Provider", Fields: []string{"status"}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	fields[0] = "model"
	got := profile.WorkbenchPanels()
	want := []WorkbenchPanel{{Owner: "module.provider", ID: "details", Title: "Provider", Fields: []string{"status"}}, {Owner: "module.consumer", ID: "details", Title: "Details", Fields: []string{"session_id"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("panels = %#v, want %#v", got, want)
	}
	got[0].Fields[0] = "model"
	if fresh := profile.WorkbenchPanels(); fresh[0].Fields[0] != "status" {
		t.Fatalf("panel fields leaked mutation: %#v", fresh)
	}
	off, err := profile.WithModules(map[string]bool{"consumer": false})
	if err != nil || len(off.WorkbenchPanels()) != 1 {
		t.Fatalf("selection = %#v, %v", off.WorkbenchPanels(), err)
	}
}

func TestWorkbenchPanelsRejectMalformedDescriptors(t *testing.T) {
	for _, panel := range []WorkbenchPanel{
		{ID: "Bad", Title: "Title", Fields: []string{"status"}},
		{ID: "okay", Title: " title", Fields: []string{"status"}},
		{ID: "okay", Title: "bad\u202etitle", Fields: []string{"status"}},
		{ID: "okay", Title: "Title", Fields: []string{"status", "status"}},
	} {
		if _, err := NewRuntimeProfile(RuntimeModule{Name: "bad", WorkbenchPanels: []WorkbenchPanel{panel}}); err == nil {
			t.Fatalf("accepted %#v", panel)
		}
	}
}

func TestManifestWorkbenchPanelValidation(t *testing.T) {
	for _, raw := range []string{
		`null`,
		`[{}]`,
		`[{"owner":"","id":"okay","title":"Okay","fields":["status"]}]`,
		`[{"id":"okay","title":"Okay","fields":["status"],"unexpected":true}]`,
		`[{"id":"okay","title":"Okay","fields":[]}]`,
		`[{"id":"info","title":"A","fields":["status"]},{"id":"info","title":"B","fields":["model"]}]`,
	} {
		if _, err := parseManifestWorkbenchPanels([]byte(raw)); err == nil {
			t.Fatalf("accepted malformed descriptor %s", raw)
		}
	}
	panels := make([]WorkbenchPanel, 33)
	for i := range panels {
		panels[i] = WorkbenchPanel{ID: "panel" + strconv.Itoa(i), Title: "Panel", Fields: []string{"status"}}
	}
	if _, err := composeWorkbenchPanels([]RuntimeModule{{Name: "many", WorkbenchPanels: panels}}, map[string]bool{"many": true}, nil); err == nil {
		t.Fatal("accepted more than 32 panels")
	}
}

func TestInstalledWorkbenchPanelsOrderingAndManifestValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	selection := Selection{Version: 1, Packages: map[string]SelectedPackage{}}
	write := func(name string, requires []string, panels any) {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(map[string]any{"name": name, "requiresPackages": requires, "workbenchPanels": panels})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		selection.Packages[name] = SelectedPackage{Path: dir, Enabled: true}
	}
	write("consumer", []string{"provider"}, []map[string]any{{"id": "info", "title": "Consumer", "fields": []string{"model"}}})
	write("provider", nil, []map[string]any{{"id": "info", "title": "Provider", "fields": []string{"workspace"}}})
	var base *RuntimeProfile
	profile, err := base.ConfigureInstalled("", selection)
	if err != nil {
		t.Fatal(err)
	}
	got := profile.WorkbenchPanels()
	if len(got) != 2 || got[0].Owner != "package.provider" || got[1].Owner != "package.consumer" {
		t.Fatalf("package ordering/owners = %#v", got)
	}
	write("broken", nil, []map[string]any{{"owner": "", "id": "oops", "title": "Oops", "fields": []string{"status"}}})
	if _, err := base.ConfigureInstalled("", selection); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Fatalf("owner manifest error = %v", err)
	}
	selection.Packages["broken"] = SelectedPackage{Path: filepath.Join(root, "broken"), Enabled: false}
	if _, err := base.ConfigureInstalled("", selection); err != nil {
		t.Fatalf("disabling malformed package did not recover: %v", err)
	}
}

func TestWorkbenchPanelsEmptyDefault(t *testing.T) {
	var profile *RuntimeProfile
	if got := profile.WorkbenchPanels(); len(got) != 0 {
		t.Fatalf("default panels = %#v", got)
	}
}

func TestDiscoveredCommandsIgnoreUninstalledWorkbenchPanels(t *testing.T) {
	root := t.TempDir()
	writePluginManifest(t, filepath.Join(root, "local"), `{"name":"local","workbenchPanels":null,"commands":[{"name":"hello","description":"Hello"}]}`)
	loader := NewLoader(root)
	if err := loader.Load(); err != nil {
		t.Fatal(err)
	}
	pkg, ok := loader.Get("local")
	if !ok || len(pkg.Commands) != 1 || len(pkg.workbenchPanels) != 0 {
		t.Fatalf("uninstalled package should contribute its command only: %+v", pkg)
	}
}
