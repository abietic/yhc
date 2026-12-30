package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestGoFixPreview(t *testing.T) {
	root := formattingFixture(t)
	const source = "package good\n\nfunc count() { for i := 0; i < 10; i++ { println(i) } }\n"
	writeFormattingFixture(t, root, "go.mod", "module example.test/preview\n\ngo 1.27.0\n")
	writeFormattingFixture(t, root, "good/good.go", source)
	writeFormattingFixture(t, root, "broken/broken.go", "package broken\nvar _ = missingName\n")

	for _, tc := range []struct {
		name, rules, packages string
		wantHint, wantError   bool
	}{
		{"suggestion", "rangeint mapsloop", "./good", true, false},
		{"no matching rules", "mapsloop", "./good", false, false},
		{"broken package", "rangeint", "./...", true, true},
		{"no rules", "", "./good", false, true},
		{"no packages", "rangeint", "", false, true},
		{"write flag", "fix", "./good", false, true},
		{"flag in packages", "rangeint", "./good -fix", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("make", "--no-print-directory", "go-fix-preview", "GO_FIX_RULES="+tc.rules, "GO_FIX_PACKAGES="+tc.packages)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOFLAGS=")
			out, err := cmd.CombinedOutput()
			assertFormattingFixture(t, root, "good/good.go", source)
			if (err != nil) != tc.wantError || strings.Contains(string(out), "\"rangeint\"") != tc.wantHint {
				t.Fatalf("preview returned %v and output %s", err, out)
			}
		})
	}
}
