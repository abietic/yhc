package plugins

import (
	"testing"

	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestScopedContributionRequiresAnActiveDirectDependency(t *testing.T) {
	reg := tools.NewRegistry()
	tool := tools.ToolImpl{Info: &schema.ToolInfo{Name: "Sample"}, Execute: func(string) (string, error) { return "ok", nil }}
	var retained *ModuleScope
	var calls int
	listen := func(string, tools.ToolImpl) { calls++ }
	scope, err := OpenScope(
		ScopeModule{Name: "engine.tools", Start: func(s *ModuleScope) error { return ProvideSessionTools(s, reg, false) }},
		ScopeModule{Name: "direct", Requires: []string{"engine.tools"}, Start: func(s *ModuleScope) error {
			retained = s
			return s.OnToolRegistered(listen)
		}},
		ScopeModule{Name: "indirect", Requires: []string{"direct"}, Start: func(s *ModuleScope) error {
			if s.OnToolRegistered(listen) == nil || s.RegisterTools(tool) == nil {
				t.Fatal("undeclared dependency granted registry access")
			}
			return nil
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer scope.Close()
	if retained.OnToolRegistered(listen) == nil || retained.RegisterTools(tool) == nil || reg.Resolve("Sample").Registered {
		t.Fatal("retained startup scope published resources")
	}
	reg.Register(tool)
	scope.Close()
	reg.Register(tool)
	if calls != 1 {
		t.Fatalf("got %d notifications, want 1", calls)
	}
}
