package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestSelectionDefaultsAndUpdatesPreserveSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"provider":"deepseek"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	selection, err := ReadSelection(path)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Version != 1 || selection.Modules == nil || selection.Packages == nil {
		t.Fatalf("default selection = %#v, want version one with non-nil maps", selection)
	}

	packagePath := filepath.Join(t.TempDir(), "sample-plugin")
	if err := UpdateSelection(path, func(selection *Selection) error {
		selection.Modules["3rd-party.module"] = true
		selection.Packages["sample-plugin"] = SelectedPackage{Path: packagePath, Enabled: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateSelection(path, func(selection *Selection) error {
		selection.Modules["3rd-party.module"] = true
		return nil
	}); err != nil {
		t.Fatalf("repeat update: %v", err)
	}

	selection, err = ReadSelection(path)
	if err != nil {
		t.Fatal(err)
	}
	if !selection.Modules["3rd-party.module"] || selection.Packages["sample-plugin"] != (SelectedPackage{Path: packagePath, Enabled: true}) {
		t.Fatalf("selection = %#v", selection)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(content, &document); err != nil {
		t.Fatal(err)
	}
	if _, ok := document["provider"]; !ok {
		t.Fatalf("updated settings lost unrelated field: %s", content)
	}
}

func TestReadSelectionRejectsInvalidProfiles(t *testing.T) {
	packagePath := filepath.Join(t.TempDir(), "plugin")
	cases := map[string]string{
		"missing version":       `{"plugin_profile":{"modules":{}}}`,
		"null enablement":       `{"plugin_profile":{"version":1,"modules":{"yhc.tools":null}}}`,
		"unsupported version":   `{"plugin_profile":{"version":2}}`,
		"unknown profile field": `{"plugin_profile":{"version":1,"extra":true}}`,
		"invalid module name":   `{"plugin_profile":{"version":1,"modules":{"/bad":true}}}`,
		"invalid package name":  `{"plugin_profile":{"version":1,"packages":{"..":{"path":"/tmp/plugin"}}}}`,
		"relative package path": `{"plugin_profile":{"version":1,"packages":{"ok":{"path":"relative"}}}}`,
		"unclean package path":  `{"plugin_profile":{"version":1,"packages":{"ok":{"path":"/tmp/a/../plugin"}}}}`,
		"unknown package field": `{"plugin_profile":{"version":1,"packages":{"ok":{"path":"/tmp/plugin","extra":true}}}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadSelection(path); err == nil {
				t.Fatalf("ReadSelection(%s) succeeded", content)
			}
		})
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	content := `{"plugin_profile":{"version":1,"packages":{"ok":{"path":` + quoteJSON(packagePath) + `}}}}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	selection, err := ReadSelection(path)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Packages["ok"].Enabled {
		t.Fatalf("missing enabled should default false: %#v", selection.Packages["ok"])
	}
}

func TestUpdateSelectionFailureLeavesDocumentUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := UpdateSelection(path, func(selection *Selection) error {
		selection.Modules["stable"] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := errors.New("stop")
	if err := UpdateSelection(path, func(selection *Selection) error {
		selection.Modules["discarded"] = true
		return want
	}); !errors.Is(err, want) {
		t.Fatalf("UpdateSelection error = %v, want %v", err, want)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("failed update changed document\nbefore: %s\nafter: %s", before, after)
	}
}

func TestUpdateSelectionConcurrentDifferentKeysDoNotLoseUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	start := make(chan struct{})
	errs := make(chan error, 2)
	var group sync.WaitGroup
	for _, name := range []string{"first", "second"} {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			errs <- UpdateSelection(path, func(selection *Selection) error {
				selection.Modules[name] = true
				return nil
			})
		}()
	}
	close(start)
	group.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	selection, err := ReadSelection(path)
	if err != nil {
		t.Fatal(err)
	}
	if !selection.Modules["first"] || !selection.Modules["second"] {
		t.Fatalf("concurrent updates lost data: %#v", selection.Modules)
	}
}

func quoteJSON(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
