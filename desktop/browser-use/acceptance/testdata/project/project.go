// Acceptance only. Keep the appserver's engine A mounted. Use a separate
// staging engine in the same host for B and its return to A's project.
// The appserver must never have its session ID silently changed underneath it.
package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func FixtureProjectCheck(a *QueryEngine, dir string) (result map[string]any) {
	result = map[string]any{"step": "start"}
	defer func() {
		if recover() != nil {
			result["failure"] = true
		}
	}()
	check := func(ok bool) {
		if !ok {
			panic("condition")
		}
	}
	must := func(e error) { check(e == nil) }
	step := func(s string) { result["step"] = s }
	orig := a.SessionID()
	inspect := func(b *QueryEngine) {
		check(a.SessionID() == orig)
		for _, n := range []string{"yhc-chat-browser", "yhc-computer-use"} {
			st, err := a.GetMCPManager().ServerStatus(n)
			must(err)
			check(st == "connected")
			if b != nil {
				_, err = b.GetMCPManager().ServerStatus(n)
				check(err != nil)
			}
		}
	}
	inspect(nil)
	step("seed")
	cwd := a.GetCWD()
	workspace, td := filepath.Join(dir, "projectB"), filepath.Join(dir, "restore")
	must(os.Mkdir(workspace, 0700))
	must(os.Mkdir(td, 0700))
	seed := func(id, path string) session.SessionInfo {
		r := transcript.NewRecorder(id, td)
		must(r.Record([]*schema.Message{{Role: schema.User, Content: "hello"}, {Role: schema.Assistant, Content: "ok"}}, false))
		must(session.WriteSessionMetadata(r, &session.SessionMetadataFull{SessionID: id, ThreadID: id, QueryKernelVersion: queryKernelVersionProjectGraph, QueryKernelStage: string(queryKernelStageFull), CreatedAt: time.Now().UTC(), CWD: path}))
		must(r.Flush())
		must(r.Close())
		return session.SessionInfo{SessionID: id, TranscriptDir: td, CWD: path}
	}
	target, back := seed("project-b", workspace), seed("project-a2", cwd)
	var ev []string
	var reject bool
	injected := errors.New("fixture prior binding unavailable")
	recipe := func(name string, requires ...string) plugins.RuntimeModule {
		return plugins.RuntimeModule{Name: name, SessionRevocable: true, SessionRequires: append([]string{"engine.session"}, requires...), Session: func(m *plugins.ModuleScope) error {
			return plugins.OnSessionProject(m, func(id plugins.SessionIdentity) (func(), error) {
				key := name + ":" + id.SessionID
				ev = append(ev, "+"+key)
				closeFn := func() { ev = append(ev, "-"+key) }
				if reject && name == "owner" && id.SessionID == "project-b" {
					reject = false
					return closeFn, injected
				}
				return closeFn, nil
			})
		}}
	}
	profile, err := plugins.NewRuntimeProfile(recipe("subscriber", "owner"), recipe("owner"))
	must(err)
	cfg := func(id string) QueryEngineConfig {
		runner := tools.NewAgentRunner(1)
		runner.SetOutputDir(filepath.Join(dir, "output-"+id))
		return QueryEngineConfig{SessionID: id, ThreadID: id, CWD: cwd, TranscriptDir: td, MCPManager: tools.NewMCPToolManager(), SkillRegistry: skills.NewSkillRegistry(), AgentRunner: runner, RuntimeProfile: profile}
	}
	record := func(want ...string) {
		result["trace"] = slices.Clone(ev)
		check(slices.Equal(ev, want))
		ev = nil
		delete(result, "trace")
		inspect(nil)
	}
	ctx := context.Background()
	step("abort")
	b := NewRestoreStagingQueryEngine(cfg("passive"))
	defer b.Close()
	_, err = b.ResumeSessionInfo(ctx, target)
	must(err)
	record()
	must(b.AbortRestoreStaging())
	b.Close()
	record()
	result["abortedBeforeCommit"] = true

	// Durable owners may have committed already. A failed project binding
	// permits retry or Close, never a rollback via AbortRestoreStaging.
	failBinding := func(staged *QueryEngine) {
		_, err := staged.ResumeSessionInfo(ctx, target)
		must(err)
		record()
		reject = true
		check(errors.Is(staged.CommitRestoreStaging(), injected))
		record("+owner:project-b", "-owner:project-b")
		check(errors.Is(staged.AbortRestoreStaging(), ErrRestoreStagingTransition))
		record()
	}
	step("close-after-failure")
	b = NewRestoreStagingQueryEngine(cfg("closing"))
	defer b.Close()
	failBinding(b)
	b.Close()
	record()
	result["closedAfterFailure"] = true
	step("publish-failure")
	b = NewRestoreStagingQueryEngine(cfg("pending"))
	defer b.Close()
	failBinding(b)
	result["rollbackRejected"] = true
	step("retry")
	must(b.CommitRestoreStaging())
	must(b.CommitRestoreStaging())
	inspect(b)
	record("+owner:project-b", "+subscriber:project-b")
	check(b.GetCWD() == workspace)
	result["retryOnce"] = true
	step("live-consumer")
	err = b.RevokeSessionModule("owner")
	check(err != nil && strings.Contains(err.Error(), "required by"))
	record()
	result["providerRetained"] = true
	step("child")
	c := cfg("child")
	c.AgentID = "fixture-child"
	c.CWD = workspace
	child, err := openQueryEngineWithOptions(c, queryEngineConstructionOptions{foregroundChild: true})
	must(err)
	defer child.Close()
	inspect(child)
	child.Close()
	inspect(b)
	record("+owner:child", "+subscriber:child", "-subscriber:child", "-owner:child")
	result["childExit"] = true
	step("back")
	_, err = b.ResumeSessionInfo(ctx, back)
	must(err)
	inspect(b)
	check(b.GetCWD() == cwd)
	record("-subscriber:project-b", "-owner:project-b", "+owner:project-a2", "+subscriber:project-a2")
	b.Close()
	record("-subscriber:project-a2", "-owner:project-a2")
	result["switchAndClose"] = true
	step("cold")
	b = NewRestoreStagingQueryEngine(cfg("fresh"))
	defer b.Close()
	_, err = b.ResumeSessionInfo(ctx, target)
	must(err)
	record()
	must(b.CommitRestoreStaging())
	inspect(b)
	check(b.GetCWD() == workspace)
	record("+owner:project-b", "+subscriber:project-b")
	b.Close()
	record("-subscriber:project-b", "-owner:project-b")
	result["cold"] = true
	step("ordinary")
	b, err = OpenQueryEngine(cfg("ordinary"))
	must(err)
	defer b.Close()
	record("+owner:ordinary", "+subscriber:ordinary")
	reject = true
	report, err := b.ResumeSessionInfo(ctx, target)
	must(err)
	check(slices.ContainsFunc(report.Warnings, func(w string) bool { return strings.Contains(w, injected.Error()) }))
	record("-subscriber:ordinary", "-owner:ordinary", "+owner:project-b", "-owner:project-b")
	_, err = b.ResumeSessionInfo(ctx, target)
	must(err)
	inspect(b)
	_, err = b.ResumeSessionInfo(ctx, target)
	must(err)
	record("+owner:project-b", "+subscriber:project-b")
	b.Close()
	record("-subscriber:project-b", "-owner:project-b")
	result["liveRetryOnce"] = true
	step("done")
	result["passed"] = true
	return result
}
