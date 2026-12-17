// Acceptance-only host. Added to cmd/yhc/cmd via go build -overlay.
// No IPC endpoints, production flags or profile mutation. The private mailbox
// is inside the throwaway project parent, and accepts only a fixed self-test.
package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	turns "github.com/abietic/yhc/examples/plugins/project-turns"
	catalog "github.com/abietic/yhc/examples/plugins/scoped-contributions"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

var (
	turnCount, added, removed atomic.Int32
	projectCheck              func(*engine.QueryEngine, string) map[string]any
)

// FixtureProfile is linked only by the private acceptance overlay.
func FixtureProfile() *plugins.RuntimeProfile {
	a := turns.Module("fixture.turns", func(_ plugins.SessionIdentity, _ int, _ string) { turnCount.Add(1) })
	b := catalog.Module(func(action, name string) {
		if name == "FixtureProbe" {
			switch action {
			case "added":
				added.Add(1)
			case "removed":
				removed.Add(1)
			}
		}
	})
	a.SessionRevocable = true
	b.SessionRevocable = true
	p, err := plugins.NewRuntimeProfile(a, b)
	if err != nil {
		panic(err)
	}
	return p
}

func fixtureProbe(e *engine.QueryEngine, r *tools.Registry, cwd string) {
	dir := filepath.Dir(cwd)
	if filepath.Base(cwd) != "project" || os.Getenv("HOME") != filepath.Join(dir, "home") {
		return
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return
	}
	id := sha256.Sum256([]byte(e.SessionID()))
	base := filepath.Join(dir, "plugin-"+hex.EncodeToString(id[:8]))
	var project map[string]any
	cancel := time.After(180 * time.Second)
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-cancel:
			return
		case <-tick.C:
		}
		data, err := os.ReadFile(base + ".req")
		if err != nil {
			continue
		}
		op := string(data)
		if os.Remove(base+".req") != nil {
			return
		}
		report := map[string]any{"op": op, "turns": turnCount.Load()}
		switch op {
		case "check":
			if projectCheck != nil {
				if project == nil {
					project = projectCheck(e, dir)
				}
				report["projects"] = project
			}
		case "fixture.turns", "example.catalog-status":
			for i := 0; i < 2; i++ {
				if err := e.RevokeSessionModule(op); err != nil {
					report["rejected"] = true
					break
				}
			}
		default:
			return
		}
		reg := e.GetCommandRegistry()
		for _, name := range []string{"catalog-status", "catalog-check"} {
			if reg.Get(name) == nil {
				report[name] = "absent"
				continue
			}
			v, err := reg.Dispatch(context.Background(), commands.EntrypointPlain, nil, "/"+name)
			if err == nil && v != nil && v.Output == "ready" {
				report[name] = "ready"
			} else {
				report[name] = "failure"
			}
		}
		report["tool"] = "absent"
		if x := r.Resolve("CatalogStatus"); x.Registered {
			report["tool"] = "failure"
			if x.Enabled && x.Implementation.Execute != nil {
				if output, err := x.Implementation.Execute("{}"); err == nil && output == "ready" {
					report["tool"] = "ready"
				}
			}
		}
		a, b := added.Load(), removed.Load()
		r.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "FixtureProbe"}})
		r.Unregister("FixtureProbe")
		report["registered"] = added.Load() - a
		report["unregistered"] = removed.Load() - b
		report["builtin"] = r.Resolve("Read").Enabled
		resp, _ := json.Marshal(report)
		if os.WriteFile(base+".tmp", resp, 0600) != nil || os.Rename(base+".tmp", base+".res") != nil {
			return
		}
	}
}
