package prefetch

import (
	"slices"
	"testing"

	"github.com/abietic/yhc/engine/skills"
	"github.com/cloudwego/eino/schema"
)

func TestSkillPrefetchPrioritizesNamedSkillsBeforeApplyingLimit(t *testing.T) {
	catalog := []*skills.Skill{
		{Name: "alpha", Description: "Inspect workspace", Content: "alpha body"},
		{Name: "beta", Tags: []string{"workspace"}, Content: "beta body"},
		{Name: "deploy", Content: "short name"},
		{Name: "deploy-check", Content: "full name"},
		{Name: "zebra", Content: "zebra body"},
		{Name: "manual", Content: "manual body", DisableModelInvocation: true},
		{Name: "empty", Content: "  "},
	}
	for _, tc := range []struct {
		message string
		want    []string
	}{
		{"For the workspace use ZEBRA, then /deploy-check and alpha.", []string{"zebra", "deploy-check"}},
		{"Use deploy-check, then zebra for this workspace.", []string{"deploy-check", "zebra"}},
		{"检查 workspace，先用 `zebra`，再用 /deploy-check。", []string{"zebra", "deploy-check"}},
		{"workspace zebra zebra deploy-check", []string{"zebra", "deploy-check"}},
		{"manual empty zebra workspace", []string{"zebra", "alpha"}},
		{"workspace", []string{"alpha", "beta"}},
		{"unrelated", nil},
	} {
		t.Run(tc.message, func(t *testing.T) {
			for offset := range catalog {
				registry := skills.NewSkillRegistry()
				for i := range catalog {
					registry.Register(catalog[(offset+i)%len(catalog)])
				}
				p := NewSkillPrefetch(registry)
				p.Start([]*schema.Message{{Role: schema.User, Content: tc.message}})
				var got []string
				for _, m := range p.Collect() {
					got = append(got, m.Extra["skill_name"].(string))
				}
				if !slices.Equal(got, tc.want) {
					t.Fatalf("registration offset %d got %v, want %v", offset, got, tc.want)
				}
			}
		})
	}
}
