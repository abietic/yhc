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

func TestWorkbenchPanelReaderRefreshesOnlyPanelMetadata(t *testing.T) {
	root := t.TempDir()
	settingsPath := filepath.Join(root, "settings.json")
	packageDir := filepath.Join(root, "facts")
	writeManifest := func(panels string, extra string) {
		t.Helper()
		if err := os.MkdirAll(packageDir, 0o700); err != nil {
			t.Fatal(err)
		}
		content := `{"name":"facts","workbenchPanels":` + panels + extra + `}`
		if err := os.WriteFile(filepath.Join(packageDir, "plugin.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(`[{"id":"info","title":"Info","fields":["workspace"]}]`, "")
	selection := Selection{Version: 1, Packages: map[string]SelectedPackage{
		"facts": {Path: packageDir, Enabled: true},
	}}
	if err := UpdateSelection(settingsPath, func(current *Selection) error {
		*current = selection
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	configured := 0
	base, err := NewRuntimeProfile(RuntimeModule{
		Name: "linked-panels",
		Configure: func(*RuntimeFactories) error {
			configured++
			return nil
		},
		WorkbenchPanels: []WorkbenchPanel{{ID: "linked", Title: "Linked", Fields: []string{"status"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := base.ConfigureInstalled(settingsPath, selection)
	if err != nil {
		t.Fatal(err)
	}
	beforeRead := configured
	reader := profile.WorkbenchPanelReader()
	if reader == nil {
		t.Fatal("bound profile has no panel reader")
	}
	read := func(want []WorkbenchPanel) {
		t.Helper()
		got, err := reader()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("panels = %#v, want %#v", got, want)
		}
		if configured != beforeRead {
			t.Fatalf("panel reader reran Configure: %d, want %d", configured, beforeRead)
		}
	}
	read([]WorkbenchPanel{
		{Owner: "module.linked-panels", ID: "linked", Title: "Linked", Fields: []string{"status"}},
		{Owner: "package.facts", ID: "info", Title: "Info", Fields: []string{"workspace"}},
	})
	catalogReader := profile.WorkbenchPanelCatalogReader()
	if catalogReader == nil {
		t.Fatal("bound profile has no catalog reader")
	}
	catalog, err := catalogReader()
	if err != nil || !reflect.DeepEqual(catalog.NativePanels, []string{"activity", "tasks", "changes"}) {
		t.Fatalf("default catalog = %#v, %v", catalog, err)
	}
	empty := []string{}
	if err := UpdateSelection(settingsPath, func(current *Selection) error {
		current.NativePanels = &empty
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	catalog, err = catalogReader()
	if err != nil || catalog.NativePanels == nil || len(catalog.NativePanels) != 0 {
		t.Fatalf("empty native catalog = %#v, %v", catalog, err)
	}
	if err := UpdateSelection(settingsPath, func(current *Selection) error {
		current.Packages["facts"] = SelectedPackage{Path: packageDir, Enabled: false}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	read([]WorkbenchPanel{{Owner: "module.linked-panels", ID: "linked", Title: "Linked", Fields: []string{"status"}}})
	if err := UpdateSelection(settingsPath, func(current *Selection) error {
		current.Packages["facts"] = SelectedPackage{Path: packageDir, Enabled: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	writeManifest(`[{"id":"info","title":"Changed","fields":["model"]}]`, `,"commands":"not an array"`)
	read([]WorkbenchPanel{
		{Owner: "module.linked-panels", ID: "linked", Title: "Linked", Fields: []string{"status"}},
		{Owner: "package.facts", ID: "info", Title: "Changed", Fields: []string{"model"}},
	})
	if err := UpdateSelection(settingsPath, func(current *Selection) error {
		current.Modules["linked-panels"] = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	read([]WorkbenchPanel{{Owner: "package.facts", ID: "info", Title: "Changed", Fields: []string{"model"}}})
	writeManifest(`[{"id":"Bad","title":"Broken","fields":["model"]}]`, "")
	if got, err := reader(); err == nil || got != nil {
		t.Fatalf("broken refreshed manifest = %#v, %v", got, err)
	}
	if configured != beforeRead {
		t.Fatalf("failed panel reader reran Configure: %d, want %d", configured, beforeRead)
	}
}

func TestWorkbenchPanelReaderIsOnlyAvailableForBoundProfiles(t *testing.T) {
	var nilProfile *RuntimeProfile
	if nilProfile.WorkbenchPanelReader() != nil {
		t.Fatal("nil profile exposes a panel reader")
	}
	profile, err := NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	if profile.WorkbenchPanelReader() != nil {
		t.Fatal("unbound profile exposes a panel reader")
	}
}

func TestWorkbenchPanelReaderRejectsDirectoryManifestWithoutOpeningIt(t *testing.T) {
	root := t.TempDir()
	settingsPath := filepath.Join(root, "settings.json")
	profile, err := NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	bound, err := profile.ConfigureInstalled(settingsPath, defaultSelection())
	if err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(root, "facts")
	if err := os.MkdirAll(filepath.Join(pluginDir, "plugin.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := UpdateSelection(settingsPath, func(selection *Selection) error {
		selection.Packages["facts"] = SelectedPackage{Path: pluginDir, Enabled: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reader := bound.WorkbenchPanelReader()
	if got, err := reader(); err == nil || got != nil {
		t.Fatalf("directory manifest = %#v, %v", got, err)
	}
}

func TestWorkbenchPanelReaderPreservesHostCoreDefaults(t *testing.T) {
	const name = "custom.renderer"
	mod := NewDesktopRendererModule(name, DesktopRendererSessions)
	mod.WorkbenchPanels = []WorkbenchPanel{{ID: "details", Title: "Details", Fields: []string{"status"}}}
	base, err := NewRuntimeProfile(mod)
	if err != nil {
		t.Fatal(err)
	}
	base, err = base.WithCore(CoreSelection{DesktopRenderer: name})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	bound, err := base.ConfigureInstalled(path, defaultSelection())
	if err != nil {
		t.Fatal(err)
	}
	read := bound.WorkbenchPanelReader()
	if got, err := read(); err != nil || len(got) != 1 || got[0].Owner != "module."+name {
		t.Fatalf("inherited renderer panel = %+v, %v", got, err)
	}
	if err := UpdateSelection(path, func(sel *Selection) error {
		sel.Core.DesktopRenderer = "yhc.workbench"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := read(); err != nil || len(got) != 0 {
		t.Fatalf("panel from inactive linked renderer = %+v, %v", got, err)
	}
	if len(bound.WorkbenchPanels()) != 1 {
		t.Fatal("refresh changed the running host profile")
	}
}

func TestLiveManifestSizeLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plugin.json")
	if err := os.WriteFile(path, []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	auth, err := openStandalonePluginAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.Close()
	if _, err := auth.readStableRegularFile("plugin.json", 3); err == nil {
		t.Fatal("accepted manifest over the limit")
	}
	if data, err := auth.readStableRegularFile("plugin.json", 4); err != nil || string(data) != "1234" {
		t.Fatalf("read at limit: %q, %v", data, err)
	}
}
