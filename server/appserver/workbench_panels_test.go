package appserver

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/plugins"
)

func TestWorkbenchPanelCatalogSharesReadsAndRetainsLastValid(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	calls := 0
	catalog := workbenchPanelCatalog{
		last: workbenchPanelSnapshot{LiveUpdates: true},
		read: func() ([]plugins.WorkbenchPanel, error) {
			calls++
			switch calls {
			case 1:
				return []plugins.WorkbenchPanel{{Title: "Facts"}}, nil
			case 2:
				return nil, errors.New("invalid package")
			default:
				return nil, nil
			}
		},
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			reply := catalog.snapshot(clock)
			if !reply.LiveUpdates || reply.Stale || len(reply.Panels) != 1 || reply.Panels[0].Title != "Facts" {
				t.Errorf("initial catalog = %+v", reply)
			}
		})
	}
	wg.Wait()
	if calls != 1 {
		t.Fatalf("concurrent reads loaded catalog %d times", calls)
	}
	now = now.Add(time.Second)
	if got := catalog.snapshot(clock); !got.Stale || len(got.Panels) != 1 || got.Panels[0].Title != "Facts" {
		t.Fatalf("invalid update dropped last valid panel: %+v", got)
	}
	if got := catalog.snapshot(clock); !got.Stale || calls != 2 {
		t.Fatal("failed read bypassed refresh interval")
	}
	now = now.Add(time.Second)
	if got := catalog.snapshot(clock); got.Stale || got.Panels == nil || len(got.Panels) != 0 {
		t.Fatalf("valid empty catalog did not clear stale state: %+v", got)
	}
}
