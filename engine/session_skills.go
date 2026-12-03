package engine

import (
	"github.com/abietic/yhc/engine/skills"
)

// A partial load still contributes its valid skills. An empty target must
// clear the previous project's commands and model-visible capabilities.
func (e *QueryEngine) loadProjectSkills(cwd string) (*skills.SkillRegistry, error) {
	registry, err := e.config.RuntimeProfile.Factories().LoadSkills(cwd)
	if registry == nil {
		registry = skills.NewSkillRegistry()
	}
	return registry, err
}

func (e *QueryEngine) bindSessionSkills(registry *skills.SkillRegistry, borrowedTool bool) {
	e.mu.Lock()
	e.skillRegistry = registry
	if e.commandRegistry != nil {
		e.commandRegistry.SetSkillRegistry(registry)
	}
	e.mu.Unlock()
	// Register can call back into the engine. Child engines only project their
	// catalog onto the shared Skill tool and never overwrite the parent's row.
	if build := e.config.RuntimeProfile.Factories().SkillTool; !borrowedTool && registry != nil && e.toolRegistry != nil && build != nil {
		e.toolRegistry.Register(build(registry))
	}
}
