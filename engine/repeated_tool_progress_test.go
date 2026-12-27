package engine

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/tools"
)

func TestRepeatedToolForegroundBashDescription(t *testing.T) {
	registry := tools.NewRegistry()
	registry.Register(tools.BashTool())
	registry.Register(tools.EditTool())
	var executed []string
	params := QueryParams{
		ToolRegistry:      registry,
		repeatedToolGuard: newRepeatedToolCallGuard(),
		ToolExecutor: func(_ context.Context, name, args string) (string, error) {
			executed = append(executed, name+" "+args)
			return "ran", nil
		},
	}
	run := func(name, args string, blocked bool) {
		t.Helper()
		call := repeatedToolTestCall("id", name, args)
		got := executeToolCall(t.Context(), params, nil, nil, call, nil).Result.Content
		if blocked && !strings.Contains(got, "Repeated identical tool call blocked") || !blocked && got != "ran" {
			t.Fatalf("blocked=%v, got %q for %s", blocked, got, args)
		}
	}
	const first = `{"command":"check","description":"first"}`
	run("Bash", first, false)
	run("Bash", `{"command":"check","description":"retry"}`, false)
	run("Bash", `{"command":"check","description":"once more"}`, true)
	if len(executed) != 2 || !strings.Contains(executed[1], "retry") {
		t.Fatalf("executor lost descriptions or ran blocked call: %v", executed)
	}
	run("Edit", `{"file_path":"x","old_string":"a","new_string":"b"}`, false)
	run("Bash", first, false)
	run("Bash", first, false)
	run("Bash", `{"command":"check","timeout":2000}`, false)
	run("Bash", `{"command":"check","timeout":2000}`, false)
	run("Bash", `{"command":"check","timeout":5000}`, false)
	for _, label := range []string{"a", "b", "c"} {
		run("Bash", fmt.Sprintf(`{"command":"check","run_in_background":true,"description":%q}`, label), false)
	}
}

func TestRepeatedToolAlternatingSearchFeedback(t *testing.T) {
	registry := tools.NewRegistry()
	registry.Register(tools.GrepTool())
	registry.Register(tools.GlobTool())
	registry.Register(tools.EditTool())
	var executions atomic.Int32
	grepResult := "Found 1 file\nprivate.txt"
	guard := newRepeatedToolCallGuard()
	params := QueryParams{
		ToolRegistry: registry, repeatedToolGuard: guard,
		ToolExecutor: func(_ context.Context, name, _ string) (string, error) {
			executions.Add(1)
			if name == "Grep" {
				return grepResult, nil
			}
			return "No files found", nil
		},
	}
	step := 0
	run := func(wantHint bool, calls ...*schema.ToolCall) {
		t.Helper()
		step++
		for i, call := range calls {
			call.ID = fmt.Sprintf("round-%d-%d", step, i)
		}
		before := executions.Load()
		round, err := runCanonicalToolRound(t.Context(), canonicalToolRoundInput{params: params, toolCalls: calls})
		if err != nil {
			t.Fatal(err)
		}
		if executions.Load()-before != int32(len(calls)) {
			t.Fatalf("search blocked at %d", step)
		}
		got := round.toolResults
		hints := len(got) - len(calls)
		if (wantHint && hints != 1) || (!wantHint && hints != 0) {
			t.Fatalf("round %d: hints=%d want hint=%v", step, hints, wantHint)
		}
		for i, c := range calls {
			if got[i].Role != schema.Tool || got[i].ToolCallID != c.ID || got[i].Content != round.outcomes[i].Outcome.Result.Content {
				t.Fatalf("changed result %d at round %d", i, step)
			}
		}
		if wantHint {
			last := got[len(got)-1]
			if last.Role != schema.User || last.Extra["is_meta"] != true || !strings.Contains(last.Content, "search") || strings.Contains(last.Content, "private") {
				t.Fatalf("unexpected feedback: %v", last)
			}
		}
	}
	grep := func(pattern string) *schema.ToolCall {
		return repeatedToolTestCall("g", "Grep", fmt.Sprintf(`{"pattern":%q}`, pattern))
	}
	glob := func(pattern string) *schema.ToolCall {
		return repeatedToolTestCall("f", "Glob", fmt.Sprintf(`{"pattern":%q}`, pattern))
	}
	pair := func(want bool, pattern string) { t.Helper(); run(want, grep("private"), glob(pattern)) }
	pair(false, "a")
	pair(false, "b")
	pair(true, "c")
	pair(false, "d")
	run(false, repeatedToolTestCall("edit", "Edit", `{"file_path":"x","old_string":"a","new_string":"b"}`))
	pair(false, "d")
	pair(false, "d")
	grepResult = "Found 2 files\nprivate.txt\nnew.txt"
	pair(false, "d")
	pair(false, "d")
	pair(true, "d")
	guard.reset()
	for _, p := range []string{"a", "b", "c", "d"} {
		run(false, grep(p), glob(p))
	}
	guard.reset()
	for i := range 3 {
		run(false, glob("x"))
		run(i == 2, grep("private"))
	}
	for _, search := range []func(string) *schema.ToolCall{grep, glob} {
		guard.reset()
		// Refining one half of a same-tool batch can legitimately yield
		// the same files. Neither suppress calls nor warn on those refinements.
		for _, p := range []string{"a", "b", "c"} {
			run(false, search("private"), search(p))
		}
		for i := range 4 {
			run(i == 2, search("private"), search("other"))
		}
		guard.reset()
		run(false, search("private"), search("other"))
		run(false, search("private"), search("other"))
		run(false, repeatedToolTestCall("edit", "Edit", `{"file_path":"x","old_string":"a","new_string":"b"}`))
		run(false, search("private"), search("other"))
	}
	guard.reset()
	run(false, grep("first"), grep("second"))
	run(false, grep("first"), grep("second"))
	grepResult = "Found a new match"
	for i := range 3 {
		run(i == 2, grep("first"), grep("second"))
	}
}
