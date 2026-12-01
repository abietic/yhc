package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	engineconfig "github.com/abietic/yhc/engine/config"
)

const selectionSettingsField = "plugin_profile"

// Selection is the persisted enablement profile for runtime modules and plugin
// packages. It deliberately does not validate IDs against installed manifests:
// configuration can be prepared before a package is installed.
type Selection struct {
	Core         CoreSelection              `json:"core,omitzero"`
	Version      int                        `json:"version"`
	Modules      map[string]bool            `json:"modules,omitempty"`
	Packages     map[string]SelectedPackage `json:"packages,omitempty"`
	NativePanels *[]string                  `json:"nativePanels,omitempty"`
}

var defaultNativePanels = []string{"activity", "tasks", "changes"}

// NativePanelIDs returns the configured host-owned panel order. A missing
// field retains the complete default; an explicitly empty array hides all
// host-owned panels.
func (s Selection) NativePanelIDs() []string {
	if s.NativePanels == nil {
		return slices.Clone(defaultNativePanels)
	}
	return slices.Clone(*s.NativePanels)
}

// Clone returns an independent copy suitable for a proposed settings change.
// It preserves the distinction between an omitted nativePanels field and an
// explicitly empty one.
func (s Selection) Clone() Selection {
	s.Modules = maps.Clone(s.Modules)
	s.Packages = maps.Clone(s.Packages)
	if s.NativePanels != nil {
		panels := slices.Clone(*s.NativePanels)
		s.NativePanels = &panels
	}
	return s
}

// SelectedPackage identifies an installed plugin package and whether it is
// enabled. Path must be an absolute, cleaned filesystem path.
type SelectedPackage struct {
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
}

// ReadSelection reads the plugin profile from a user settings document. A
// document without a profile has the default empty version-one profile.
func ReadSelection(path string) (Selection, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return defaultSelection(), nil
	}
	fields, _, err := engineconfig.ReadSettingsDocument(path)
	if err != nil {
		return Selection{}, err
	}

	return decodeSelection(fields[selectionSettingsField])
}

// UpdateSelection applies edit while holding the settings document write lock.
// It preserves every top-level field other than plugin_profile.
func UpdateSelection(path string, edit func(*Selection) error) error {
	if edit == nil {
		return errors.New("plugins: selection edit must not be nil")
	}

	return engineconfig.UpdateSettingsDocument(path, func(fields map[string]json.RawMessage) (bool, error) {
		selection, err := decodeSelection(fields[selectionSettingsField])
		if err != nil {
			return false, err
		}
		if err := edit(&selection); err != nil {
			return false, err
		}
		if err := validateSelection(&selection); err != nil {
			return false, err
		}

		raw, err := json.Marshal(selection)
		if err != nil {
			return false, fmt.Errorf("plugins: encode plugin profile: %w", err)
		}
		fields[selectionSettingsField] = raw
		return true, nil
	})
}

func decodeSelection(raw json.RawMessage) (Selection, error) {
	if len(raw) == 0 {
		return defaultSelection(), nil
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return Selection{}, fmt.Errorf("plugins: decode plugin profile: %w", err)
	}
	if fields == nil {
		return Selection{}, errors.New("plugins: plugin profile must be an object")
	}
	for field := range fields {
		switch field {
		case "version", "modules", "packages", "core", "nativePanels":
		default:
			return Selection{}, fmt.Errorf("plugins: unknown plugin profile field %q", field)
		}
	}

	rawVersion, ok := fields["version"]
	if !ok {
		return Selection{}, errors.New("plugins: plugin profile version is required")
	}
	var version int
	if err := json.Unmarshal(rawVersion, &version); err != nil {
		return Selection{}, fmt.Errorf("plugins: decode plugin profile version: %w", err)
	}
	selection := Selection{Version: version, Modules: make(map[string]bool), Packages: make(map[string]SelectedPackage)}

	if rawCore, ok := fields["core"]; ok {
		var roles map[string]string
		if err := json.Unmarshal(rawCore, &roles); err != nil || roles == nil {
			return Selection{}, errors.New("plugins: core must be an object mapping roles to module names")
		}
		for role, name := range roles {
			if err := selection.Core.Set(role, name); err != nil {
				return Selection{}, err
			}
		}
	}
	if rawModules, ok := fields["modules"]; ok {
		var flags map[string]*bool
		if err := json.Unmarshal(rawModules, &flags); err != nil {
			return Selection{}, fmt.Errorf("plugins: decode plugin profile modules: %w", err)
		}
		if flags == nil {
			return Selection{}, errors.New("plugins: plugin profile modules must be an object")
		}
		for name, value := range flags {
			if value == nil {
				return Selection{}, fmt.Errorf("plugins: selection for module %q requires a boolean", name)
			}
			selection.Modules[name] = *value
		}
	}
	if rawPackages, ok := fields["packages"]; ok {
		packages, err := decodePackages(rawPackages)
		if err != nil {
			return Selection{}, err
		}
		selection.Packages = packages
	}
	if rawNativePanels, ok := fields["nativePanels"]; ok {
		if string(rawNativePanels) == "null" {
			return Selection{}, errors.New("plugins: nativePanels must be an array")
		}
		var panels []string
		if err := json.Unmarshal(rawNativePanels, &panels); err != nil || panels == nil {
			return Selection{}, errors.New("plugins: nativePanels must be an array")
		}
		selection.NativePanels = &panels
	}
	if err := validateSelection(&selection); err != nil {
		return Selection{}, err
	}
	return selection, nil
}

func decodePackages(raw json.RawMessage) (map[string]SelectedPackage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("plugins: decode plugin profile packages: %w", err)
	}
	if fields == nil {
		return nil, errors.New("plugins: plugin profile packages must be an object")
	}

	packages := make(map[string]SelectedPackage, len(fields))
	for name, rawPackage := range fields {
		var packageFields map[string]json.RawMessage
		if err := json.Unmarshal(rawPackage, &packageFields); err != nil {
			return nil, fmt.Errorf("plugins: decode plugin package %q: %w", name, err)
		}
		if packageFields == nil {
			return nil, fmt.Errorf("plugins: plugin package %q must be an object", name)
		}
		for field := range packageFields {
			switch field {
			case "path", "enabled":
			default:
				return nil, fmt.Errorf("plugins: unknown plugin package field %q for %q", field, name)
			}
		}

		rawPath, ok := packageFields["path"]
		if !ok {
			return nil, fmt.Errorf("plugins: plugin package %q path is required", name)
		}
		var selected SelectedPackage
		if err := json.Unmarshal(rawPath, &selected.Path); err != nil {
			return nil, fmt.Errorf("plugins: decode plugin package %q path: %w", name, err)
		}
		if rawEnabled, ok := packageFields["enabled"]; ok {
			if string(rawEnabled) == "null" {
				return nil, fmt.Errorf("plugins: package %q enabled requires a boolean", name)
			}
			if err := json.Unmarshal(rawEnabled, &selected.Enabled); err != nil {
				return nil, fmt.Errorf("plugins: decode plugin package %q enabled: %w", name, err)
			}
		}
		packages[name] = selected
	}
	return packages, nil
}

func defaultSelection() Selection {
	return Selection{Version: 1, Modules: make(map[string]bool), Packages: make(map[string]SelectedPackage)}
}

func validateSelection(selection *Selection) error {
	if selection.Version != 1 {
		return fmt.Errorf("plugins: unsupported plugin profile version %d", selection.Version)
	}
	for _, name := range selection.Core.names() {
		if name != "" {
			if err := validateSelectionName(name); err != nil {
				return fmt.Errorf("plugins: invalid core provider %q: %w", name, err)
			}
		}
	}
	if selection.Modules == nil {
		selection.Modules = make(map[string]bool)
	}
	if selection.Packages == nil {
		selection.Packages = make(map[string]SelectedPackage)
	}
	if selection.NativePanels != nil {
		seen := make(map[string]bool, len(*selection.NativePanels))
		for _, panel := range *selection.NativePanels {
			if panel != "activity" && panel != "tasks" && panel != "changes" {
				return fmt.Errorf("plugins: unknown native panel %q", panel)
			}
			if seen[panel] {
				return fmt.Errorf("plugins: duplicate native panel %q", panel)
			}
			seen[panel] = true
		}
	}
	for name := range selection.Modules {
		if err := validateSelectionName(name); err != nil {
			return fmt.Errorf("plugins: invalid module name %q: %w", name, err)
		}
	}
	for name, selected := range selection.Packages {
		if err := validateSelectionName(name); err != nil {
			return fmt.Errorf("plugins: invalid package name %q: %w", name, err)
		}
		if strings.ToLower(name) != name {
			return fmt.Errorf("plugins: package key %q must be lowercase", name)
		}
		if strings.ContainsRune(selected.Path, 0) || !filepath.IsAbs(selected.Path) || filepath.Clean(selected.Path) != selected.Path {
			return fmt.Errorf("plugins: package %q path must be a clean absolute path", name)
		}
	}
	return nil
}

func validateSelectionName(name string) error {
	if name == "" || name == "." || name == ".." {
		return errors.New("must be a non-empty plugin name")
	}
	for _, r := range name {
		if ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return errors.New("must use only ASCII letters, digits, '.', '_' or '-'")
	}
	return nil
}
