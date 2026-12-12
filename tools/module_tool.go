package tools

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

var moduleToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// RegisterModuleTools publishes one atomic session contribution. The commit
// generation distinguishes batches from the same module on a shared registry.
func (r *Registry) RegisterModuleTools(module string, impls ...ToolImpl) (func(), error) {
	if r == nil || len(impls) == 0 {
		return nil, errors.New("module tools require a registry and at least one tool")
	}
	batch := make([]ToolImpl, len(impls))
	for i, impl := range impls {
		bound, err := BindModuleTool(module, impl)
		if err != nil {
			return nil, err
		}
		batch[i] = bound
	}
	for {
		generation := r.Generation()
		owner := fmt.Sprintf("session:%d:%s", generation, module)
		for i := range batch {
			batch[i].RegistrationOwner = owner
		}
		_, notify, err := r.replaceOwnedToolsDeferred(generation, nil, batch)
		if errors.Is(err, ErrRegistryGenerationChanged) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return r.deliverModuleRegistration(owner, notify), nil
	}
}

// The batch is already visible if a listener panics before the caller can
// take ownership. Roll it back unless all notifications returned normally.
func (r *Registry) deliverModuleRegistration(owner string, notify func()) func() {
	release := sync.OnceFunc(func() { r.RemoveOwnedTools(owner) })
	delivered := false
	defer func() {
		if !delivered {
			release()
		}
	}()
	notify()
	delivered = true
	return release
}

// BindModuleTool attaches host provenance before registry publication. The
// compiled implementation supplies its own schema and declared effects. A
// package's MCP descriptions and annotations never pass through this path.
func BindModuleTool(module string, impl ToolImpl) (ToolImpl, error) {
	if module == "" || impl.Info == nil || (impl.Execute == nil && impl.ExecuteCtx == nil) {
		return ToolImpl{}, errors.New("a module tool requires an owner, schema and handler")
	}
	if impl.RegistrationOwner != "" || (impl.Capabilities.Origin != ToolOriginUnknown && impl.Capabilities.Origin != ToolOriginApp) ||
		impl.RequiresQueryEngine || impl.IsPlanModeTransition || impl.DefaultPermissionAllowed {
		return ToolImpl{}, fmt.Errorf("%q declares host-reserved metadata", impl.Info.Name)
	}
	for _, name := range append([]string{impl.Info.Name}, impl.Aliases...) {
		if !moduleToolName.MatchString(name) {
			return ToolImpl{}, fmt.Errorf("invalid tool name or alias %q", name)
		}
		if reservedModuleToolName(name) {
			return ToolImpl{}, fmt.Errorf("%w: reserved name %q", ErrRegistryNameCollision, name)
		}
	}
	// Keep registry identity independent of edits to the recipe's name or aliases.
	info := *impl.Info
	impl.Info = &info
	impl.Aliases = slices.Clone(impl.Aliases)
	impl.RegistrationOwner = "module:" + module
	impl.Capabilities.Origin = ToolOriginApp
	return impl, nil
}

func reservedModuleToolName(name string) bool {
	if IsMCPToolName(strings.ToLower(name)) || strings.EqualFold(name, "SyntheticOutput") ||
		strings.EqualFold(name, "EnterWorktree") || strings.EqualFold(name, "ExitWorktree") {
		return true
	}
	for builtin := range builtInToolCapabilities {
		if strings.EqualFold(builtin, name) {
			return true
		}
	}
	return false
}
