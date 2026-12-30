package commands

import (
	"fmt"
	"strings"
	"testing"
)

func TestFormatWorkspaceDiffLineLimit(t *testing.T) {
	const header = "Full diff (git diff HEAD):\n\n"
	prefix := strings.Repeat("+一\r\n", maxDiffLines-1)
	for _, tc := range []struct {
		name, rest, want string
	}{
		{"empty last line", "", ""},
		{"exactly at limit", "+end", "+end"},
		{"trailing newline", "+end\n", "+end\n\n... truncated (1 more lines)"},
		{"CRLF", "+end\r\n+more", "+end\r\n\n... truncated (1 more lines)"},
		{"empty retained line", "\n\n+more", "\n\n... truncated (2 more lines)"},
		{"large", "+end" + strings.Repeat("\n+", 50000), "+end\n\n... truncated (50000 more lines)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diff := WorkspaceDiffSnapshot{Mode: WorkspaceDiffFull, HasHead: true, Patch: prefix + tc.rest}
			if got := formatWorkspaceDiff(diff).Output; got != header+prefix+tc.want {
				t.Fatalf("unexpected diff ending %q, want %q", strings.TrimPrefix(got, header+prefix), tc.want)
			}
		})
	}
}

func TestFormatWorkspaceDiffStatRecords(t *testing.T) {
	diff := WorkspaceDiffSnapshot{
		Mode:      WorkspaceDiffStat,
		Numstat:   "bad\n1\t2\n-\t-\tfile\tname\n12\t3\tother\n",
		Untracked: "one\n \ntwo\n",
	}
	want := "Changes before the initial commit:\n\n" +
		fmt.Sprintf("  %-50s +bin    -bin\n  %-50s +12     -3\n", "file\tname", "other") +
		"\nUntracked files:\n  one\n  two\n\n4 file(s), +12 -3"
	if got := formatWorkspaceDiff(diff).Output; got != want {
		t.Fatalf("stat = %q, want %q", got, want)
	}
}

func BenchmarkFormatWorkspaceDiff(b *testing.B) {
	for _, diff := range []WorkspaceDiffSnapshot{
		{Mode: WorkspaceDiffFull, Patch: strings.Repeat("+ var example = 42 // some text\n", 50000)},
		{Mode: WorkspaceDiffStat, Numstat: strings.Repeat("12\t1\tpath/to/file.go\n", 5000), Untracked: strings.Repeat("docs/example.md\n", 5000)},
	} {
		b.Run(string(diff.Mode), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				formatWorkspaceDiff(diff)
			}
		})
	}
}
