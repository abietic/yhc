package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/internal/workboard"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

func TestStagedRestoreRevalidatesWorkBoardBeforePublishingAndRetriesProfile(t *testing.T) {
	dir := p311bPrivateDir(t)
	source := NewQueryEngine(QueryEngineConfig{
		SessionID: "source", ThreadID: "source", TranscriptDir: dir, CWD: dir,
	})
	if _, err := source.GetTaskManager().CreateWithError("source task", "", "", nil); err != nil {
		t.Fatal(err)
	}
	p311bWriteTranscript(t, source.GetTranscript(), "source")
	source.Close()

	marker := filepath.Join(dir, "source"+workboard.AuthorityMarkerSuffix)
	original, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	reject := errors.New("reject first profile activation")
	starts := 0
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name: "test.workboard.retry",
		Session: func(*plugins.ModuleScope) error {
			starts++
			if starts == 1 {
				return reject
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	staging, err := OpenRestoreStagingQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "host",
		ThreadID:       "host",
		TranscriptDir:  dir,
		CWD:            dir,
		ChatModel:      &fixedResponseModel{response: "unused"},
		ToolRegistry:   tools.NewBuiltinRegistry(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(staging.Close)
	if _, err := staging.ResumeSession(t.Context(), "source"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("corrupt marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := staging.CommitRestoreStaging(); err == nil {
		t.Fatal("corrupt prepared WorkBoard committed")
	}
	if staging.taskManager.AuthorityBound() || staging.logicalWorkAdapter != nil ||
		(staging.subagentExecutor != nil && staging.subagentExecutor.logicalWorkAdapter != nil) {
		t.Fatal("failed WorkBoard revalidation published root or child authority")
	}
	if err := os.WriteFile(marker, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := staging.CommitRestoreStaging(); !errors.Is(err, reject) {
		t.Fatalf("repaired board did not reach the rejecting plugin: %v", err)
	}
	adapter := staging.logicalWorkAdapter
	if adapter == nil || staging.subagentExecutor != nil || staging.agentRunner.HasExecutor() {
		t.Fatal("profile failure must retain the board and keep the pending executor private")
	}
	if authority, bound := staging.taskManager.BoundAuthority(); !bound || authority != adapter {
		t.Fatalf("TaskManager authority = %T, bound=%v, want active adapter", authority, bound)
	}
	if err := staging.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if staging.logicalWorkAdapter != adapter || staging.subagentExecutor == nil || staging.subagentExecutor.logicalWorkAdapter != adapter {
		t.Fatal("retry replaced the published WorkBoard authority")
	}
	if err := staging.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if starts != 2 || !bytes.Equal(after, original) {
		t.Fatal("retry rewrote the restored WorkBoard marker")
	}
}

func TestResumeSwitchesWorkBoardProjectionWithoutReplacingRootAuthority(t *testing.T) {
	dir := p311bPrivateDir(t)
	write := func(id, subject string) {
		t.Helper()
		source := NewQueryEngine(QueryEngineConfig{
			SessionID: id, ThreadID: id, TranscriptDir: dir, CWD: dir,
		})
		if _, err := source.GetTaskManager().CreateWithError(subject, "", "", nil); err != nil {
			t.Fatal(err)
		}
		p311bWriteTranscript(t, source.GetTranscript(), id)
		source.Close()
	}
	write("first", "first task")
	write("second", "second task")

	host := NewQueryEngine(QueryEngineConfig{
		SessionID: "host", ThreadID: "host", TranscriptDir: dir, CWD: dir,
		ChatModel: &fixedResponseModel{response: "unused"}, ToolRegistry: tools.NewBuiltinRegistry(),
	})
	t.Cleanup(host.Close)
	adapter := host.logicalWorkAdapter
	if _, err := host.ResumeSession(t.Context(), "first"); err != nil {
		t.Fatal(err)
	}
	if host.logicalWorkAdapter != adapter {
		t.Fatal("first resume replaced root WorkBoard authority")
	}
	if task, found := host.taskManager.Get("1"); !found || task.Subject != "first task" {
		t.Fatalf("first WorkBoard projection = %#v, found=%v", task, found)
	}
	firstRecord := filepath.Join(dir, "first"+workboard.AuthorityRecordSuffix)
	before, err := os.ReadFile(firstRecord)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.ResumeSession(t.Context(), "second"); err != nil {
		t.Fatal(err)
	}
	if host.logicalWorkAdapter != adapter {
		t.Fatal("second resume replaced root WorkBoard authority")
	}
	if task, found := host.taskManager.Get("1"); !found || task.Subject != "second task" {
		t.Fatalf("second WorkBoard projection = %#v, found=%v", task, found)
	}
	if host.subagentExecutor.logicalWorkAdapter != adapter || host.subagentExecutor.TaskManager != host.taskManager {
		t.Fatal("child executor lost the switched task binding")
	}
	if _, err := host.subagentExecutor.TaskManager.CreateWithError("after resume", "", "", nil); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(firstRecord)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("second resume continued the first Session WorkBoard record")
	}
}
