package scopedcontributions

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
)

func TestCatalogModuleSelection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, "settings.json")
	for _, enabled := range []bool{true, false, true} {
		settings := fmt.Sprintf(`{"plugin_profile":{"version":1,"modules":{"example.catalog-status":%t}}}`, enabled)
		if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		sel, err := plugins.ReadSelection(path)
		if err != nil {
			t.Fatal(err)
		}
		var events []string
		profile, err := Profile(sel, func(action, name string) {
			if name == "CatalogStatus" {
				events = append(events, action)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		reg, err := profile.NewToolRegistry()
		if err != nil {
			t.Fatal(err)
		}
		root, err := engine.OpenQueryEngine(engine.QueryEngineConfig{
			RuntimeProfile: profile, ToolRegistry: reg, CWD: home, TranscriptDir: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(root.Close)
		r := root.GetCommandRegistry()
		if (r.Get("catalog-check") != nil) != enabled || reg.Resolve("CatalogStatus").Enabled != enabled || !reg.Resolve("Read").Enabled {
			t.Fatalf("wrong catalog or defaults with enabled=%t", enabled)
		}
		if enabled {
			answer, err := r.Dispatch(t.Context(), commands.EntrypointPlain, nil, "/catalog-check")
			if err != nil || answer.Output != "ready" {
				t.Fatalf("command: %+v %v", answer, err)
			}
			if result, err := reg.Resolve("CatalogStatus").Implementation.Execute("{}"); err != nil || result != "ready" {
				t.Fatalf("tool: %q %v", result, err)
			}
		}
		root.Close()
		if reg.Resolve("CatalogStatus").Registered || r.Get("catalog-check") != nil || r.Get("catalog-status") != nil {
			t.Fatal("contributions survived shutdown")
		}
		if (enabled && !slices.Equal(events, []string{"added", "removed"})) || (!enabled && len(events) != 0) {
			t.Fatalf("enabled=%t, events=%v", enabled, events)
		}
	}
}
