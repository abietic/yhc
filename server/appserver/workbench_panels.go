package appserver

import (
	"net/http"
	"sync"
	"time"

	"github.com/abietic/yhc/engine/plugins"
)

type workbenchPanelSnapshot struct {
	Panels      []plugins.WorkbenchPanel `json:"panels"`
	LiveUpdates bool                     `json:"live_updates,omitempty"`
	Stale       bool                     `json:"stale,omitempty"`
}

// A catalog serializes reads across windows without taking the session lock.
// Published slices are immutable. A failed read retains the previous full catalog.
type workbenchPanelCatalog struct {
	mu       sync.Mutex
	read     func() ([]plugins.WorkbenchPanel, error)
	nextRead time.Time
	last     workbenchPanelSnapshot
}

func newWorkbenchPanelCatalog(profile *plugins.RuntimeProfile) workbenchPanelCatalog {
	read := profile.WorkbenchPanelReader()
	return workbenchPanelCatalog{
		read: read,
		last: workbenchPanelSnapshot{Panels: profile.WorkbenchPanels(), LiveUpdates: read != nil},
	}
}

func (c *workbenchPanelCatalog) snapshot(now func() time.Time) workbenchPanelSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.read == nil || now().Before(c.nextRead) {
		return c.last
	}
	panels, err := c.read()
	c.nextRead = now().Add(time.Second)
	c.last.Stale = err != nil
	if err == nil {
		if panels == nil {
			panels = []plugins.WorkbenchPanel{}
		}
		c.last.Panels = panels
	}
	return c.last
}

func (s *Server) handleWorkbenchPanels(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.workbenchPanels.snapshot(s.now))
}
