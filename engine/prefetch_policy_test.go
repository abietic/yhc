package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

type prefetchTestContext struct {
	compact.StandardContext
	skipMemory bool
	skipSkill  bool
}

type previewPrefetchTestContext struct {
	compact.OldestPreviewFirstContext
}

func (previewPrefetchTestContext) AllowsPrefetch(compact.PrefetchKind) bool { return true }

func (c prefetchTestContext) AllowsPrefetch(kind compact.PrefetchKind) bool {
	return (kind != compact.PrefetchMemory || !c.skipMemory) &&
		(kind != compact.PrefetchSkill || !c.skipSkill)
}

func prefetchTestProfile(t *testing.T, skipMemory, skipSkill bool) *plugins.RuntimeProfile {
	t.Helper()
	module := plugins.NewContextModule("test.prefetch", prefetchTestContext{skipMemory: skipMemory, skipSkill: skipSkill})
	profile, err := plugins.NewRuntimeProfile(module)
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Context: module.Name})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestAutomaticPrefetchPolicyLeavesKindsIndependent(t *testing.T) {
	profile := prefetchTestProfile(t, true, false)
	params := QueryParams{RuntimeProfile: profile, SkillRegistry: skills.NewSkillRegistry()}
	if got := startAutomaticMemoryPrefetch(params); got != nil {
		t.Fatal("disabled automatic memory prefetch started")
	}
	if got := startAutomaticSkillPrefetch(params, nil); got == nil {
		t.Fatal("enabled automatic skill prefetch did not start")
	}
	if !automaticPrefetchEnabled(QueryParams{}, compact.PrefetchMemory) ||
		!automaticPrefetchEnabled(QueryParams{}, compact.PrefetchSkill) {
		t.Fatal("default prefetch behavior changed")
	}
}

func TestTrustedContextRetainsPreviewAndPrefetchPolicies(t *testing.T) {
	module := plugins.NewContextModule("test.preview-and-prefetch", previewPrefetchTestContext{})
	profile, err := plugins.NewRuntimeProfile(module)
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Context: module.Name})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := profile.ContextProvider().(compact.PrefetchPolicy); !ok {
		t.Fatal("trusted context lost prefetch policy")
	}
	if _, ok := profile.ContextProvider().(compact.ToolResultPreviewPolicy); !ok {
		t.Fatal("trusted context lost preview policy")
	}
}

func TestConfiguredSkillPrefetchSkipsAutomaticAttachmentButKeepsMemoryAndSkillTool(t *testing.T) {
	cwd := t.TempDir()
	path := filepath.Join(cwd, "fixture.txt")
	if err := os.WriteFile(path, []byte("prefetch policy read fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	const memoryContent = "prefetch policy memory remains enabled"
	const skillContent = "automatic skill must stay absent"
	registry := skills.NewSkillRegistry()
	registry.Register(&skills.Skill{Name: "trace-lens", Content: skillContent})
	toolRegistry := tools.NewRegistry()
	tools.RegisterDefaults(toolRegistry)
	model := &memoryPrefetchFixtureModel{path: path, readContent: "prefetch policy read fixture", memoryContent: memoryContent}
	engine := NewQueryEngine(QueryEngineConfig{
		CWD: cwd, TranscriptDir: t.TempDir(), ChatModel: model,
		RuntimeProfile: prefetchTestProfile(t, false, true),
		ToolRegistry:   toolRegistry, SkillRegistry: registry,
		PermissionMode: permission.ModeBypassPermissions,
	})
	t.Cleanup(engine.Close)
	if err := engine.memoryStore.Add(compact.MemoryEntry{Category: "fact", Content: memoryContent, CreatedAt: time.Unix(1, 0)}); err != nil {
		t.Fatal(err)
	}
	events, admission := engine.SubmitMessage(context.Background(), "Inspect trace-lens with the fixture.")
	if admission.Err != nil {
		t.Fatal(admission.Err)
	}
	memoryAttachments, skillAttachments := 0, 0
	for event := range events {
		if event.Type != EventAttachment || event.AttachmentMessage == nil {
			continue
		}
		switch event.AttachmentMessage.Extra["attachment_kind"] {
		case "memory_prefetch":
			memoryAttachments++
		case "skill_prefetch":
			skillAttachments++
		}
	}
	if memoryAttachments != 1 || skillAttachments != 0 {
		t.Fatalf("attachments memory=%d skill=%d", memoryAttachments, skillAttachments)
	}
	if len(model.copies) != 4 || model.copies[1] != 1 {
		t.Fatalf("memory was not delivered to the following round: %v", model.copies)
	}
	skill, ok := engine.toolRegistry.Get("Skill")
	if !ok {
		t.Fatal("explicit Skill tool missing from the configured session")
	}
	result, err := skill.Execute(`{"skill":"trace-lens"}`)
	if err != nil || !strings.Contains(result, skillContent) {
		t.Fatalf("explicit Skill call = %q, %v", result, err)
	}
}

func TestPrefetchPolicyPropagatesThroughMediaAndGraphResumePaths(t *testing.T) {
	for _, skipSkill := range []bool{false, true} {
		t.Run(map[bool]string{false: "enabled", true: "disabled"}[skipSkill], func(t *testing.T) {
			params := QueryParams{RuntimeProfile: prefetchTestProfile(t, false, skipSkill), SkillRegistry: skills.NewSkillRegistry()}
			media := prepareMediaRecoveryRound(context.Background(), canonicalRoundPreparationInput{
				params: params,
				state:  &QueryState{MediaRecovery: MediaRecoveryState{CanonicalMessages: []*schema.Message{{Role: schema.User, Content: "trace"}}}},
			})
			if (media.skillPrefetch != nil) == skipSkill {
				t.Fatalf("media skill prefetch disabled=%t got=%t", skipSkill, media.skillPrefetch != nil)
			}
			runtime := newCanonicalQueryRuntime(params, nil, nil, nil)
			restoreProjectGraphRuntimeForToolResume(runtime, projectGraphRound{Number: 1})
			if (runtime.prepared.skillPrefetch != nil) == skipSkill {
				t.Fatalf("resume skill prefetch disabled=%t got=%t", skipSkill, runtime.prepared.skillPrefetch != nil)
			}
			runtime.prepared.skillPrefetch = nil
			ensureProjectGraphAfterToolRuntime(runtime)
			if (runtime.prepared.skillPrefetch != nil) == skipSkill {
				t.Fatalf("after-tool skill prefetch disabled=%t got=%t", skipSkill, runtime.prepared.skillPrefetch != nil)
			}
		})
	}
}
