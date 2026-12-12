package commands

import (
	"context"
	"testing"
)

func TestModuleCommandIdentityAndConflict(t *testing.T) {
	r := NewRegistry()
	cmd := &Command{
		Name: "Catalog", Aliases: []string{"/check"}, Trust: CommandTrustCore,
		Execute: func(context.Context, *CommandContext) (*CommandResult, error) { return &CommandResult{}, nil },
	}
	if err := r.RegisterRemoved(&RemovedCommand{Name: "retired", Reason: "obsolete", RemovedIn: "test"}); err != nil {
		t.Fatal(err)
	}
	release, err := r.RegisterModuleCommand("sample", cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	first, ok := r.DescribeOperation(t.Context(), EntrypointPlain, nil, "check", nil)
	if !ok || first.Command.Trust != CommandTrustConfigured || first.Command.Source != "module:sample" || cmd.Trust != CommandTrustCore {
		t.Fatalf("wrong provenance: %+v", first)
	}
	for _, alias := range []string{"CATALOG", "check", "retired", "skill:reserved"} {
		other := *cmd
		other.Name, other.Aliases = "other", []string{alias}
		if _, err := r.RegisterModuleCommand("second", &other); err == nil || r.Get("other") != nil {
			t.Fatalf("published conflicting alias %q", alias)
		}
	}
	release()
	if r.Get("catalog") != nil || r.Get("check") != nil || len(r.DescribeOperations(t.Context(), EntrypointPlain, nil)) != 0 {
		t.Fatal("stale command or alias")
	}
	closeNext, err := r.RegisterModuleCommand("sample", cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer closeNext()
	release()
	next, ok := r.DescribeOperation(t.Context(), EntrypointPlain, nil, "check", nil)
	if !ok || next.Token == first.Token {
		t.Fatal("operation did not acquire a new identity")
	}
}
