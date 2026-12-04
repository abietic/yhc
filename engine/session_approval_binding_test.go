package engine

import (
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/permission"
)

func TestSessionApprovalBindingInitialLoadHonorsTrackerOwnership(t *testing.T) {
	project := t.TempDir()
	path, err := permission.ApprovalStorePath(project)
	if err != nil {
		t.Fatal(err)
	}
	key := permission.ApprovalKey{
		ToolName:       "Bash",
		CommandPattern: "go test",
		ExactCommand:   true,
	}
	persisted := permission.NewApprovalTracker()
	if err := persisted.ApproveAndSave(key, "test", path); err != nil {
		t.Fatal(err)
	}

	owned := newSessionApprovalBinding(nil)
	owned.loadInitial(project, false)
	if !owned.approvalTracker.IsApproved("Bash", "go test", "") {
		t.Fatal("engine-owned tracker did not load the project approval")
	}

	injected := permission.NewApprovalTracker()
	borrowed := newSessionApprovalBinding(injected)
	borrowed.loadInitial(project, false)
	if borrowed.approvalTracker != injected || injected.Count() != 0 {
		t.Fatal("injected tracker was replaced or loaded during initial construction")
	}

	administration := newSessionApprovalBinding(nil)
	administration.loadInitial(project, true)
	if administration.approvalTracker.Count() != 0 {
		t.Fatal("administration tracker loaded project approvals")
	}
}

func TestSessionApprovalBindingDefersInjectedProjectReloadUntilStagingCommit(t *testing.T) {
	transcripts := filepath.Join(t.TempDir(), "transcripts")
	projectA := t.TempDir()
	projectB := t.TempDir()
	writeP234aRestoreSource(t, transcripts, "approval-target", projectB)

	persistedKey := permission.ApprovalKey{
		ToolName:       "Bash",
		CommandPattern: "go test",
		ExactCommand:   true,
	}
	persistedPath, err := permission.ApprovalStorePath(projectB)
	if err != nil {
		t.Fatal(err)
	}
	persisted := permission.NewApprovalTracker()
	if err := persisted.ApproveAndSave(persistedKey, "test", persistedPath); err != nil {
		t.Fatal(err)
	}

	oldKey := permission.ApprovalKey{
		ToolName:       "Bash",
		CommandPattern: "go vet",
		ExactCommand:   true,
	}
	injected := permission.NewApprovalTracker()
	injected.ApproveForRootSession(oldKey, "test", "approval-host")
	newConfig := func() QueryEngineConfig {
		config := p234aEngineConfig(t, transcripts, "approval-host")
		config.CWD = projectA
		config.PermissionProjectRoot = projectA
		config.ApprovalTracker = injected
		return config
	}

	aborted := NewRestoreStagingQueryEngine(newConfig())
	if _, err := aborted.ResumeSession(t.Context(), "approval-target"); err != nil {
		t.Fatal(err)
	}
	if !injected.IsApprovedInvocationForRootSession("Bash", "go vet", "", "", "approval-host") ||
		injected.IsApproved("Bash", "go test", "") {
		t.Fatal("staged restore changed injected approvals before commit")
	}
	if err := aborted.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if !injected.IsApprovedInvocationForRootSession("Bash", "go vet", "", "", "approval-host") {
		t.Fatal("aborted staging restore revoked the active root approval")
	}

	committed := NewRestoreStagingQueryEngine(newConfig())
	t.Cleanup(committed.Close)
	if _, err := committed.ResumeSession(t.Context(), "approval-target"); err != nil {
		t.Fatal(err)
	}
	if err := committed.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if committed.approvalTracker != injected {
		t.Fatal("committed restore replaced the injected tracker")
	}
	if injected.IsApprovedInvocationForRootSession("Bash", "go vet", "", "", "approval-host") ||
		!injected.IsApproved("Bash", "go test", "") {
		t.Fatal("committed cross-project restore did not replace approvals from the target project")
	}
}
