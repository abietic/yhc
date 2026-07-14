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

func TestSessionApprovalsRequireMatchingRootSession(t *testing.T) {
	tracker := NewApprovalTracker()
	sessionKey := ApprovalKey{ToolName: "Bash", CommandPattern: "go test ./...", ExactCommand: true}
	tracker.ApproveForRootSession(sessionKey, "user", "root-a")

	if !tracker.IsApprovedInvocationForRootSession("Bash", "go test ./...", "", "", "root-a") {
		t.Fatal("matching root session did not see its approval")
	}
	if tracker.IsApprovedInvocationForRootSession("Bash", "go test ./...", "", "", "root-b") {
		t.Fatal("session approval crossed root-session lineage")
	}
	if tracker.IsApprovedInvocation("Bash", "go test ./...", "", "") {
		t.Fatal("lineage-scoped approval leaked through the legacy unscoped lookup")
	}

	persistentKey := ApprovalKey{ToolName: "Bash", CommandPattern: "go vet ./...", ExactCommand: true}
	tracker.Approve(persistentKey, "user", false)
	for _, root := range []string{"root-a", "root-b"} {
		if !tracker.IsApprovedInvocationForRootSession("Bash", "go vet ./...", "", "", root) {
			t.Fatalf("persistent approval was hidden from %s", root)
		}
	}
}

func TestApprovalKeyMatchesInvocation(t *testing.T) {
	tests := []struct {
		name             string
		key              ApprovalKey
		toolName         string
		command          string
		path             string
		inputFingerprint string
		want             bool
	}{
		{
			name:     "exact command positive",
			key:      ApprovalKey{ToolName: "Bash", CommandPattern: "go test ./...", ExactCommand: true},
			toolName: "Bash",
			command:  "go test ./...",
			want:     true,
		},
		{
			name:     "exact command near-miss with extra args",
			key:      ApprovalKey{ToolName: "Bash", CommandPattern: "go test ./...", ExactCommand: true},
			toolName: "Bash",
			command:  "go test ./... -v",
			want:     false,
		},
		{
			name:     "recursive path positive child file",
			key:      ApprovalKey{ToolName: "Read", PathPattern: "/tmp/project", RecursivePath: true},
			toolName: "Read",
			path:     "/tmp/project/sub/file.go",
			want:     true,
		},
		{
			name:     "recursive path sibling-prefix near-miss",
			key:      ApprovalKey{ToolName: "Read", PathPattern: "/tmp/project", RecursivePath: true},
			toolName: "Read",
			path:     "/tmp/project-sibling/file.go",
			want:     false,
		},
		{
			name:     "exact path positive",
			key:      ApprovalKey{ToolName: "Write", PathPattern: "/tmp/a.txt", ExactPath: true},
			toolName: "Write",
			path:     "/tmp/a.txt",
			want:     true,
		},
		{
			name:     "exact path canonical positive",
			key:      ApprovalKey{ToolName: "Write", PathPattern: "/tmp/a.txt", ExactPath: true},
			toolName: "Write",
			path:     "/tmp//foo/../a.txt",
			want:     true,
		},
		{
			name:     "exact path near-miss",
			key:      ApprovalKey{ToolName: "Write", PathPattern: "/tmp/a.txt", ExactPath: true},
			toolName: "Write",
			path:     "/tmp/b.txt",
			want:     false,
		},
		{
			name:             "input fingerprint positive",
			key:              ApprovalKey{ToolName: "Edit", InputFingerprint: "fp-abc"},
			toolName:         "Edit",
			inputFingerprint: "fp-abc",
			want:             true,
		},
		{
			name:             "input fingerprint near-miss",
			key:              ApprovalKey{ToolName: "Edit", InputFingerprint: "fp-abc"},
			toolName:         "Edit",
			inputFingerprint: "fp-abd",
			want:             false,
		},
		{
			name:     "tool-name mismatch",
			key:      ApprovalKey{ToolName: "Bash", CommandPattern: "go test ./...", ExactCommand: true},
			toolName: "Read",
			command:  "go test ./...",
			want:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.key.MatchesInvocation(tt.toolName, tt.command, tt.path, tt.inputFingerprint)
			if got != tt.want {
				t.Fatalf("MatchesInvocation() = %v, want %v", got, tt.want)
			}
		})
	}
}
