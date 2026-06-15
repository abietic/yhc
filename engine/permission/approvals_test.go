package permission

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApprovalTrackerIgnoresUnscopedApproval(t *testing.T) {
	tracker := NewApprovalTracker()
	tracker.Approve(ApprovalKey{ToolName: "Bash"}, "user", true)
	if tracker.Count() != 0 {
		t.Fatal("tool-wide approval must not be recorded")
	}
}

func TestSessionApprovalsAreNotPersisted(t *testing.T) {
	tracker := NewApprovalTracker()
	tracker.Approve(ApprovalKey{ToolName: "Bash", CommandPattern: "go test ./...", ExactCommand: true}, "user", true)
	path := filepath.Join(t.TempDir(), "approvals.json")
	if err := tracker.SaveTo(path); err != nil {
		t.Fatal(err)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
		return
	}
	if string(data) != "null" {
		t.Fatalf("session approval leaked to disk: %s", data)
	}
}

func TestExactAndRecursiveApprovalMatching(t *testing.T) {
	tracker := NewApprovalTracker()
	tracker.Approve(ApprovalKey{ToolName: "Write", PathPattern: "/tmp/a.txt", ExactPath: true}, "user", true)
	tracker.Approve(ApprovalKey{ToolName: "Read", PathPattern: "/tmp/project", RecursivePath: true}, "user", true)

	if !tracker.IsApprovedInvocation("Write", "", "/tmp/a.txt", "") {
		t.Fatal("exact path should match")
	}
	if tracker.IsApprovedInvocation("Write", "", "/tmp/other.txt", "") {
		t.Fatal("different exact path should not match")
	}
	if !tracker.IsApprovedInvocation("Read", "", "/tmp/project/sub/file.go", "") {
		t.Fatal("recursive path should match child")
	}
}
