package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchTranscriptVisibility(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	for _, name := range []string{".yhc/transcripts/own.jsonl", ".yhc/transcripts/session.workspace-history/revisions.jsonl", ".yhc/other.jsonl", "docs/transcripts/example.jsonl"} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("search-marker\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		label string
		tool  ToolImpl
		args  map[string]string
		want  []string
		hide  bool
	}{
		{"glob broad", GlobTool(), map[string]string{"pattern": "**/*"}, []string{"other.jsonl", "example.jsonl"}, true},
		{"glob relative", GlobTool(), map[string]string{"pattern": ".yhc/transcripts/*.jsonl"}, []string{"own.jsonl"}, false},
		{"glob absolute", GlobTool(), map[string]string{"pattern": filepath.Join(root, ".yhc", "transcripts", "*.jsonl")}, []string{"own.jsonl"}, false},
		{"glob wildcard parent", GlobTool(), map[string]string{"pattern": "**/transcripts/*.jsonl"}, []string{"example.jsonl"}, true},
		{"grep broad", GrepTool(), map[string]string{"pattern": "search-marker", "glob": "*.jsonl"}, []string{"other.jsonl", "example.jsonl"}, true},
		{"grep project metadata", GrepTool(), map[string]string{"pattern": "search-marker", "path": ".yhc"}, []string{"other.jsonl"}, true},
		{"grep content", GrepTool(), map[string]string{"pattern": "search-marker", "output_mode": "content"}, []string{"other.jsonl", "example.jsonl"}, true},
		{"grep explicit directory", GrepTool(), map[string]string{"pattern": "search-marker", "path": ".yhc/transcripts"}, []string{"own.jsonl", "revisions.jsonl"}, false},
		{"grep explicit file", GrepTool(), map[string]string{"pattern": "search-marker", "path": ".yhc/transcripts/own.jsonl", "output_mode": "content"}, []string{"search-marker"}, false},
		{"grep explicit glob", GrepTool(), map[string]string{"pattern": "search-marker", "glob": ".yhc/transcripts/*.jsonl"}, []string{"own.jsonl"}, false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			in, err := json.Marshal(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			out, err := tc.tool.Execute(string(in))
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range tc.want {
				if !strings.Contains(out, s) {
					t.Errorf("missing %s in %q", s, out)
				}
			}
			if tc.hide && (strings.Contains(out, "own.jsonl") || strings.Contains(out, "revisions.jsonl")) {
				t.Errorf("ordinary search returned session data: %q", out)
			}
		})
	}
	t.Run("without ripgrep", func(t *testing.T) {
		original := rgPath
		t.Cleanup(func() { rgPath = original })
		rgPath = filepath.Join(root, "missing-rg")
		for _, pattern := range []string{"**/*", ".yhc/transcripts/*.jsonl"} {
			in, err := json.Marshal(map[string]string{"pattern": pattern})
			if err != nil {
				t.Fatal(err)
			}
			out, err := GlobTool().Execute(string(in))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out, "own.jsonl") != (pattern != "**/*") || strings.Contains(out, "revisions.jsonl") {
				t.Errorf("fallback pattern %s returned %q", pattern, out)
			}
		}
	})

	t.Chdir(".yhc")
	for _, path := range []string{".", ""} {
		in, err := json.Marshal(map[string]string{"pattern": "search-marker", "path": path})
		if err != nil {
			t.Fatal(err)
		}
		out, err := GrepTool().Execute(string(in))
		if err != nil || strings.Contains(out, "own.jsonl") || !strings.Contains(out, "other.jsonl") {
			t.Fatalf("metadata working directory: %q, %v", out, err)
		}
	}
}

func TestTranscriptFilterCannotWidenSearchRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "archive", ".yhc", "transcripts")
	sub := filepath.Join(root, "project")
	for _, dir := range []string{outside, sub} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	patterns := []string{"../archive/.yhc/transcripts/*", "**/.yhc/transcripts/*"}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(sub, ".yhc")); err == nil {
		patterns = append(patterns, ".yhc/transcripts/*")
	}
	for _, pattern := range patterns {
		if dir, rest := explicitTranscriptGlob(sub, pattern); dir != sub || rest != pattern {
			t.Errorf("filter %q changed search root to %q", pattern, dir)
		}
	}
}
