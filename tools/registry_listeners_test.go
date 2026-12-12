package tools

import (
	"errors"
	"slices"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func scopedTool(name string, aliases ...string) ToolImpl {
	return ToolImpl{Info: &schema.ToolInfo{Name: name}, Aliases: aliases, Execute: func(string) (string, error) { return "ok", nil }}
}

func TestModuleToolsOwnEachBatchAndListener(t *testing.T) {
	r := NewRegistry()
	var got []string
	var stop func()
	stop = r.SubscribeRegister(func(name string, _ ToolImpl) {
		got = append(got, "self:"+name)
		stop()
	})
	added := func(name string, _ ToolImpl) { got = append(got, "+"+name) }
	r.OnRegister(added)
	cancel := r.SubscribeRegister(added)
	cancel()
	cancel()
	r.OnUnregister(func(name string, _ ToolImpl) { got = append(got, "-"+name) })
	tool := scopedTool("First", "One")
	drop, err := r.RegisterModuleTools("sample", tool, scopedTool("Second"))
	if err != nil {
		t.Fatal(err)
	}
	tool.Info.Name, tool.Aliases[0] = "Changed", "ChangedAlias"
	if _, err := r.RegisterModuleTools("sample", scopedTool("Other"), scopedTool("Third", "One")); !errors.Is(err, ErrRegistryNameCollision) || r.Resolve("Other").Registered {
		t.Fatalf("non-atomic registration: %v", err)
	}
	if _, err := r.RegisterModuleTools("sample", scopedTool("Read")); !errors.Is(err, ErrRegistryNameCollision) {
		t.Fatalf("reserved builtin name: %v", err)
	}
	dropOther, err := r.RegisterModuleTools("sample", scopedTool("Other"))
	if err != nil {
		t.Fatal(err)
	}
	defer dropOther()
	drop()
	drop()
	if !r.Resolve("Other").Enabled || r.Resolve("One").Registered || r.Resolve("First").Registered || r.Resolve("Second").Registered {
		t.Fatal("release was not limited to the original registration")
	}
	if want := []string{"self:First", "+First", "self:Second", "+Second", "+Other", "-First", "-Second"}; !slices.Equal(got, want) {
		t.Fatalf("event order: got %v, want %v", got, want)
	}
}

func TestModuleToolsRollbackOnRegistrationPanic(t *testing.T) {
	r := NewRegistry()
	r.OnRegister(func(string, ToolImpl) { panic("bad listener") })
	defer func() {
		if recover() != "bad listener" || r.Resolve("Check").Registered || r.Resolve("Alias").Registered {
			t.Fatal("failed activation must revoke the batch and propagate the panic")
		}
	}()
	_, _ = r.RegisterModuleTools("sample", scopedTool("Check", "Alias"))
}
