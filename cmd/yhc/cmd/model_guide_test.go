package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/memdir"
	"github.com/abietic/yhc/engine/model"
)

func readModelGuide(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../../docs/guides/models.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestModelGuideDefaults(t *testing.T) {
	guide := readModelGuide(t)
	prepareInspectionCLIProject(t)
	settings := executeConfigSettingsCLI(t, "settings", "--scope", "project")
	for key, field := range settings.Fields {
		row := "| `" + key + "` | `" + string(field.Default) + "` |"
		if !strings.Contains(guide, row) {
			t.Errorf("missing settings default %s", row)
		}
	}

	for name, cfg := range model.AllProviderEnvConfigs() {
		var keys []string
		for _, key := range cfg.APIKeyEnvVars {
			if key != "PROV_API_KEY" {
				keys = append(keys, key)
			}
		}
		row := "| `" + string(name) + "` · `" + cfg.DefaultModel + "` | `" +
			strings.Join(keys, "`、`") + "` | `" + cfg.BaseURLEnvVar + "` |"
		if !strings.Contains(guide, row) {
			t.Errorf("missing provider defaults %s", row)
		}
	}
}

func TestModelGuideRuntimeExamples(t *testing.T) {
	guide := readModelGuide(t)
	for _, tc := range []struct {
		name, key, want string
	}{
		{"project", "model_aliases", "gpt-4o"},
		{"user", "model_profiles", "gpt-4o-mini"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := prepareInspectionCLIProject(t)
			for _, key := range []string{
				"PROV_MODEL_PROFILE", "PROV_FALLBACK_MODEL", "OPENAI_BASE_URL",
				"YHC_PROVIDER_PREFLIGHT", "YHC_DISABLE_AUTO_MEMORY", "CLAUDE_MAX_TURNS",
			} {
				t.Setenv(key, "")
			}
			t.Setenv("OPENAI_API_KEY", "example-only")
			path := config.ProjectConfigPath(project)
			if tc.name == "user" {
				path = config.UserConfigPath()
				t.Setenv("PROV_MODEL_PROFILE", "fast")
			}
			var example string
			for _, block := range regexp.MustCompile("(?ms)^```json\\n(.*?)^```$").FindAllStringSubmatch(guide, -1) {
				if strings.Contains(block[1], `"`+tc.key+`"`) {
					example = block[1]
				}
			}
			var cfg config.Config
			decoder := json.NewDecoder(strings.NewReader(example))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&cfg); err != nil {
				t.Fatalf("invalid or missing %s example: %v", tc.key, err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(example), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("YHC_SIMPLE", "on")
			ec, resolved, _, err := buildEngineConfig(t.Context(), runtimeFlags{}, nil)
			if err != nil || resolved.Model != tc.want {
				t.Fatalf("startup model = %q, err = %v", resolved.Model, err)
			}
			if !ec.SimpleTools || ec.EnablePersistentMemory || !memdir.IsAutoMemoryEnabled() {
				t.Fatal("on should enable CLI simple mode but is not a memdir truth value")
			}
			if tc.name == "project" {
				if cfg.APIBaseURL != "" {
					t.Error("project starter pins a service endpoint across provider changes")
				}
				return
			}
			var output bytes.Buffer
			root := newRootCommand()
			root.SetIn(strings.NewReader(""))
			root.SetOut(&output)
			root.SetArgs([]string{"exec", "/config"})
			if err := root.ExecuteContext(t.Context()); err != nil {
				t.Fatalf("exec /config: %v", err)
			}
			for _, want := range []string{tc.want, "agenticopenai", "portfolio:profile:fast", "portfolio:account:main"} {
				if !strings.Contains(output.String(), want) {
					t.Errorf("exec /config missing %q", want)
				}
			}

			// The standalone diagnostics can succeed even when startup fails.
			t.Setenv("PROV", "openai")
			for _, args := range [][]string{{"config", "show", "--output-format", "json"}, {"doctor", "--output-format", "json"}} {
				stdout, _, err := executeSessionCLI(t.Context(), t, args...)
				if err != nil {
					t.Fatalf("%v: %v", args, err)
				}
				if result := decodeInspectionEnvelope(t, stdout); result.Status != "completed" || result.ExitCode != 0 {
					t.Errorf("%v: status %q, exit %d", args, result.Status, result.ExitCode)
				}
			}
			_, _, _, err = buildEngineConfig(t.Context(), runtimeFlags{}, nil)
			if err == nil || !strings.Contains(err.Error(), "PROV_MODEL_PROFILE cannot be combined with PROV") {
				t.Fatalf("expected conflicting sources at startup, got %v", err)
			}
		})
	}
}
