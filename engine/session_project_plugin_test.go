package engine

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
)

func TestProjectPluginFollowsPublishedSession(t *testing.T) {
	dir, targetCWD := t.TempDir(), t.TempDir()
	writeP234aRestoreSource(t, dir, "target", targetCWD)
	target := session.SessionInfo{SessionID: "target", TranscriptDir: dir, CWD: targetCWD}
	var events []string
	reject := errors.New("reject one scope")
	var rejectNext, rejectBinding bool
	var observed []string
	consumer := plugins.RuntimeModule{
		Name: "test.consumer", SessionRequires: []string{"engine.session", "test.watcher"},
		Session: func(s *plugins.ModuleScope) error {
			return plugins.OnSessionProject(s, func(id plugins.SessionIdentity) (func(), error) {
				observed = append(observed, id.SessionID)
				return nil, nil
			})
		},
	}
	profile, err := plugins.NewRuntimeProfile(consumer, plugins.RuntimeModule{Name: "test.watcher", SessionRequires: []string{"engine.session"}, Session: func(s *plugins.ModuleScope) error {
		identity, err := plugins.SessionIdentityService.Get(s)
		if err != nil {
			return err
		}
		if err := plugins.OnSessionProject(s, func(project plugins.SessionIdentity) (func(), error) {
			if project != identity() || (project.SessionID == "target" && project.CWD != targetCWD) {
				t.Fatalf("wrong published project: %+v current=%+v", project, identity())
			}
			events = append(events, "open:"+project.SessionID)
			stop := func() { events = append(events, "close:"+project.SessionID) }
			if rejectBinding {
				rejectBinding = false
				return stop, reject
			}
			return stop, nil
		}); err != nil {
			return err
		}
		if rejectNext {
			rejectNext = false
			return reject
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	config := func(id string) QueryEngineConfig {
		c := p234aEngineConfig(t, dir, id)
		c.RuntimeProfile = profile
		return c
	}
	check := func(want ...string) {
		t.Helper()
		if !slices.Equal(events, want) {
			t.Fatalf("project events = %v, want %v", events, want)
		}
		events = nil
	}
	rejectBinding = true
	if cold, err := OpenQueryEngine(config("cold")); cold != nil || !errors.Is(err, reject) {
		t.Fatalf("cold binding failure = %p %v", cold, err)
	}
	check("open:cold", "close:cold")
	active, err := OpenQueryEngine(config("source"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(active.Close)
	check("open:source")
	if _, err := active.ResumeSession(t.Context(), "missing"); err == nil {
		t.Fatal("missing target admitted")
	}
	check()
	rejectBinding = true
	restored, err := active.ResumeSessionInfo(t.Context(), target)
	if err != nil || active.SessionID() != "target" || !slices.ContainsFunc(restored.Warnings, func(s string) bool { return strings.Contains(s, reject.Error()) }) {
		t.Fatalf("ordinary post-publication failure: result=%v err=%v", restored, err)
	}
	check("close:source", "open:target", "close:target")
	if !slices.Equal(observed, []string{"source"}) {
		t.Fatalf("consumer started without its watcher: %v", observed)
	}
	if _, err := active.ResumeSessionInfo(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	check("open:target")
	if !slices.Equal(observed, []string{"source", "target"}) {
		t.Fatalf("consumer did not follow watcher retry: %v", observed)
	}
	if _, err := active.ResumeSessionInfo(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	check()
	c := config("child")
	c.AgentID = "child-agent"
	child, err := openQueryEngineWithOptions(c, queryEngineConstructionOptions{foregroundChild: true})
	if err != nil {
		t.Fatal(err)
	}
	child.Close()
	check("open:child", "close:child")
	for _, abort := range []bool{true, false} {
		observed = nil
		staged := NewRestoreStagingQueryEngine(config("staging"))
		t.Cleanup(staged.Close)
		if _, err := staged.ResumeSessionInfo(t.Context(), target); err != nil {
			t.Fatal(err)
		}
		check()
		if abort {
			if err := staged.AbortRestoreStaging(); err != nil {
				t.Fatal(err)
			}
			check()
			continue
		}
		rejectNext = true
		if err := staged.CommitRestoreStaging(); !errors.Is(err, reject) {
			t.Fatalf("first commit = %v", err)
		}
		check()
		rejectBinding = true
		if err := staged.CommitRestoreStaging(); !errors.Is(err, reject) {
			t.Fatalf("staged project failure = %v", err)
		}
		check("open:target", "close:target")
		if len(observed) != 0 {
			t.Fatalf("staged consumer started before retry: %v", observed)
		}
		worktree := staged.WorktreeLifecycleService()
		if err := staged.AbortRestoreStaging(); !errors.Is(err, ErrRestoreStagingTransition) {
			t.Fatalf("partly committed abort = %v", err)
		}
		if err := staged.CommitRestoreStaging(); err != nil {
			t.Fatal(err)
		}
		check("open:target")
		if worktree != staged.WorktreeLifecycleService() {
			t.Fatal("staged binding retry republished native worktree")
		}
		if err := staged.CommitRestoreStaging(); err != nil {
			t.Fatal(err)
		}
		staged.Close()
		check("close:target")
		if !slices.Equal(observed, []string{"target"}) {
			t.Fatalf("staged consumer activation: %v", observed)
		}
	}
	active.Close()
	check("close:target")
}
