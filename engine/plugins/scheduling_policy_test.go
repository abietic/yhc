package plugins

import (
	"encoding/json"
	"testing"

	"github.com/abietic/yhc/engine/scheduling"
)

func TestSchedulingRecipeBoundsAndDefaults(t *testing.T) {
	for _, raw := range []string{
		`{"scheduling":{}}`, `{"scheduling":{"maxConcurrentAgents":0}}`, `{"scheduling":{"maxConcurrentAgents":5}}`,
		`{"scheduling":{"queueOrder":"lifo"}}`, `{"scheduling":{"reserveResumeSlots":-1}}`, `{"scheduling":{"maxConcurrentAgents":1,"reserveResumeSlots":1}}`,
		`{"scheduling":{"queueOrder":null,"maxConcurrentAgents":2}}`,
		`{"scheduling":{"reserveResumeSlots":null,"maxConcurrentAgents":2}}`,
		`{"scheduling":{"skipActivities":["shell"]}}`, `{"scheduling":{"skipActivities":["wakeup","wakeup"]}}`,
	} {
		pkg := Plugin{Name: "ops", coreProviders: json.RawMessage(raw)}
		if _, err := pkg.coreModules(false); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if _, err := NewRuntimeProfile(NewSchedulingModule("wide", scheduling.Policy{MaxConcurrentAgents: 5})); err == nil {
		t.Fatal("linked module exceeded the host concurrency bound")
	}
	var base *RuntimeProfile
	pkg := Plugin{Name: "ops", coreProviders: json.RawMessage(`{"scheduling":{"maxConcurrentAgents":2,"reserveResumeSlots":1,"queueOrder":"user-first","skipActivities":["extraction"]}}`)}
	host, err := base.withPackageCore([]*Plugin{&pkg}, "")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := host.WithCore(CoreSelection{Scheduling: "package.ops.scheduling"})
	if err != nil {
		t.Fatal(err)
	}
	policy := selected.SchedulingProvider()
	if policy.AgentLimit() != 2 || policy.NewAgentLimit() != 1 || policy.InputQueueOrder() != scheduling.QueueOrderUserFirst || policy.Allows(scheduling.Extraction) || !policy.Allows(scheduling.MemoryUpdate) ||
		base.SchedulingProvider().AgentLimit() != 4 || !base.SchedulingProvider().Allows(scheduling.Extraction) {
		t.Fatal("policy escaped its configured host or changed unrelated activities")
	}
}
