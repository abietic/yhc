package appserver

import (
	"net/http"
	"sync"
	"time"

	"github.com/abietic/yhc/engine/plugins"
)

type workbenchPanelSnapshot struct {
	NativePanels []string                 `json:"native_panels"`
	Panels       []plugins.WorkbenchPanel `json:"panels"`
	LiveUpdates  bool                     `json:"live_updates,omitempty"`
	Stale        bool                     `json:"stale,omitempty"`
}

// A catalog serializes reads across windows without taking the session lock.
// Published slices are immutable. A failed read retains the previous full catalog.
type workbenchPanelCatalog struct {
	mu       sync.Mutex
	read     func() (plugins.WorkbenchPanelCatalog, error)
	nextRead time.Time
	last     workbenchPanelSnapshot
}

func newWorkbenchPanelCatalog(profile *plugins.RuntimeProfile) workbenchPanelCatalog {
	read := profile.WorkbenchPanelCatalogReader()
	return workbenchPanelCatalog{
		read: read,
		last: workbenchPanelSnapshot{NativePanels: profile.NativePanels(), Panels: profile.WorkbenchPanels(), LiveUpdates: read != nil},
	}
}

func (c *workbenchPanelCatalog) snapshot(now func() time.Time) workbenchPanelSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.read == nil || now().Before(c.nextRead) {
		return c.last
	}
	catalog, err := c.read()
	c.nextRead = now().Add(time.Second)
	c.last.Stale = err != nil
	if err == nil {
		if catalog.NativePanels == nil {
			catalog.NativePanels = []string{}
		}
		if catalog.Panels == nil {
			catalog.Panels = []plugins.WorkbenchPanel{}
		}
		c.last.NativePanels = catalog.NativePanels
		c.last.Panels = catalog.Panels
	}
	return c.last
}

func (s *Server) handleWorkbenchPanels(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.workbenchPanels.snapshot(s.now))
}
