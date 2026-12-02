package plugins

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// WorkbenchPanel is a declarative, host-owned workbench descriptor. It has no
// executable behavior; its owner is assigned by the runtime composition layer.
type WorkbenchPanel struct {
	Owner  string   `json:"owner,omitempty"`
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Fields []string `json:"fields"`
}

// WorkbenchPanelCatalog is the atomic workbench projection. NativePanels
// orders host-owned panels, while Panels describes contributed plugin panels.
type WorkbenchPanelCatalog struct {
	NativePanels []string
	Panels       []WorkbenchPanel
}

const maxWorkbenchPanels = 32

var workbenchPanelFields = map[string]bool{
	"session_id": true,
	"workspace":  true,
	"status":     true,
	"model":      true,
}

func (p *RuntimeProfile) WorkbenchPanels() []WorkbenchPanel {
	return cloneWorkbenchPanels(p.compiled().panels)
}

// NativePanels returns the configured host-owned workbench panel order.
func (p *RuntimeProfile) NativePanels() []string {
	if p == nil {
		return slices.Clone(defaultNativePanels)
	}
	return p.selection.NativePanelIDs()
}

// WorkbenchPanelCatalogReader is the atomic reader used by hosts that support
// live panel updates. WorkbenchPanelReader remains available for old hosts.
func (p *RuntimeProfile) WorkbenchPanelCatalogReader() func() (WorkbenchPanelCatalog, error) {
	if p == nil || p.settingsPath == "" {
		return nil
	}
	base := p.base
	if base == nil {
		base = p
	}
	return func() (WorkbenchPanelCatalog, error) {
		return base.readWorkbenchPanelCatalog(p.settingsPath)
	}
}

// WorkbenchPanelReader returns a side-effect-free reader for a profile bound
// to plugin settings. Each call reads the current package selection and panel
// descriptors without rebuilding factories or opening runtime services.
func (p *RuntimeProfile) WorkbenchPanelReader() func() ([]WorkbenchPanel, error) {
	if p == nil || p.settingsPath == "" {
		return nil
	}
	read := p.WorkbenchPanelCatalogReader()
	return func() ([]WorkbenchPanel, error) {
		catalog, err := read()
		return catalog.Panels, err
	}
}

func (p *RuntimeProfile) readWorkbenchPanelCatalog(path string) (WorkbenchPanelCatalog, error) {
	selection, err := ReadSelection(path)
	if err != nil {
		return WorkbenchPanelCatalog{}, err
	}
	packages, err := readInstalledPackages(selection, readWorkbenchPackage)
	if err != nil {
		return WorkbenchPanelCatalog{}, err
	}
	source, err := p.withPackageCore(packages, "")
	if err != nil {
		return WorkbenchPanelCatalog{}, err
	}
	profile := source.compiled()
	enabled, err := profile.selectModules(profile.localModuleFlags(selection))
	if err != nil {
		return WorkbenchPanelCatalog{}, err
	}
	core := profile.core.overlay(selection.Core)
	if _, err := resolveCore(profile.modules, enabled, core); err != nil {
		return WorkbenchPanelCatalog{}, err
	}
	active, err := activeRuntimeModules(profile.modules, enabled, core)
	if err != nil {
		return WorkbenchPanelCatalog{}, err
	}
	panels, err := composeWorkbenchPanels(profile.modules, active, packages)
	if err != nil {
		return WorkbenchPanelCatalog{}, err
	}
	return WorkbenchPanelCatalog{NativePanels: selection.NativePanelIDs(), Panels: panels}, nil
}

func cloneWorkbenchPanels(panels []WorkbenchPanel) []WorkbenchPanel {
	cloned := make([]WorkbenchPanel, len(panels))
	for i, panel := range panels {
		cloned[i] = panel
		cloned[i].Fields = slices.Clone(panel.Fields)
	}
	return cloned
}

func composeWorkbenchPanels(modules []RuntimeModule, active map[string]bool, packages []*Plugin) ([]WorkbenchPanel, error) {
	var panels []WorkbenchPanel
	appendOwner := func(owner string, batch []WorkbenchPanel) error {
		if len(panels)+len(batch) > maxWorkbenchPanels {
			return fmt.Errorf("workbench panels exceed the maximum of %d", maxWorkbenchPanels)
		}
		for _, panel := range batch {
			panel.Owner = owner
			panel.Fields = slices.Clone(panel.Fields)
			panels = append(panels, panel)
		}
		return nil
	}
	for _, module := range modules {
		if active[module.Name] {
			if err := appendOwner("module."+module.Name, module.WorkbenchPanels); err != nil {
				return nil, err
			}
		}
	}
	for _, pkg := range packages {
		if err := appendOwner("package."+pluginKey(pkg.Name), pkg.workbenchPanels); err != nil {
			return nil, err
		}
	}
	return panels, nil
}

func validateOwnerPanels(panels []WorkbenchPanel) error {
	if len(panels) > maxWorkbenchPanels {
		return fmt.Errorf("workbench panels exceed the maximum of %d", maxWorkbenchPanels)
	}
	seen := make(map[string]bool, len(panels))
	for _, panel := range panels {
		if err := validateWorkbenchPanel(panel); err != nil {
			return err
		}
		if seen[panel.ID] {
			return fmt.Errorf("duplicate workbench panel id %q", panel.ID)
		}
		seen[panel.ID] = true
	}
	return nil
}

func validateWorkbenchPanel(panel WorkbenchPanel) error {
	if !validWorkbenchPanelID(panel.ID) {
		return fmt.Errorf("panel id %q must match [a-z][a-z0-9-]{0,39}", panel.ID)
	}
	if panel.Title == "" || panel.Title != strings.TrimSpace(panel.Title) || utf8.RuneCountInString(panel.Title) > 48 {
		return fmt.Errorf("panel %q has an invalid title", panel.ID)
	}
	for _, r := range panel.Title {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return fmt.Errorf("panel %q title contains a control or bidi format character", panel.ID)
		}
	}
	if len(panel.Fields) == 0 {
		return fmt.Errorf("panel %q requires at least one field", panel.ID)
	}
	fields := make(map[string]bool, len(panel.Fields))
	for _, field := range panel.Fields {
		if !workbenchPanelFields[field] || fields[field] {
			return fmt.Errorf("panel %q has an invalid or repeated field %q", panel.ID, field)
		}
		fields[field] = true
	}
	return nil
}

func validWorkbenchPanelID(id string) bool {
	if len(id) == 0 || len(id) > 40 || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for _, c := range id[1:] {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func parseManifestWorkbenchPanels(raw json.RawMessage) ([]WorkbenchPanel, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil || entries == nil {
		return nil, fmt.Errorf("must be an array")
	}
	panels := make([]WorkbenchPanel, 0, len(entries))
	for i, rawEntry := range entries {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(rawEntry, &fields); err != nil || fields == nil {
			return nil, fmt.Errorf("entry %d must be an object", i)
		}
		for key := range fields {
			switch key {
			case "id", "title", "fields":
			case "owner":
				return nil, fmt.Errorf("entry %d must not supply owner", i)
			default:
				return nil, fmt.Errorf("entry %d has an unknown field %q", i, key)
			}
		}
		var panel WorkbenchPanel
		if err := json.Unmarshal(rawEntry, &panel); err != nil {
			return nil, fmt.Errorf("entry %d is malformed: %w", i, err)
		}
		panels = append(panels, panel)
	}
	if err := validateOwnerPanels(panels); err != nil {
		return nil, err
	}
	return panels, nil
}
