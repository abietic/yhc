package tools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func lspWorkspace(t *testing.T, files map[string]string) context.Context {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return WithExecutionCWD(t.Context(), dir)
}

func TestLSPHoverDoesNotPickAReceiver(t *testing.T) {
	ctx := lspWorkspace(t, map[string]string{
		"east.go": "// east-only context\nfunc (East) Quote() {}\n",
		"west.go": "// west-only context\nfunc (West) Quote() {}\n",
		"use.go":  "east.Quote()\n",
	})
	out, err := LSPTool().ExecuteCtx(ctx, `{"action":"hover","file_path":"use.go","line":1,"character":5}`)
	if err != nil || strings.Contains(out, "Defined in:") || strings.Contains(out, "-only context") {
		t.Fatalf("picked a definition: %q, %v", out, err)
	}
	for _, want := range []string{"Quote", "text", "ambiguous", "east.go:2", "west.go:2"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}

func TestLSPUnicodeCoordinatesAndCandidateContext(t *testing.T) {
	ctx := lspWorkspace(t, map[string]string{
		"source.go": "// source context\nfunc 报价单() {}\n",
		"use.go":    "// 🙂.报价单()\n",
	})
	for _, action := range []string{"definition", "references", "hover", "symbols"} {
		input := fileToolInput(t, map[string]any{"action": action, "file_path": "use.go", "line": 1, "character": 6, "query": "报价"})
		out, err := LSPTool().ExecuteCtx(ctx, input)
		if err != nil || !strings.Contains(out, "source.go:2") || !strings.Contains(out, "报价单") || !strings.Contains(out, "text") || strings.Contains(out, "Defined in:") {
			t.Errorf("%s: %q, %v", action, out, err)
		}
		if action == "hover" && !strings.Contains(out, "source context") || action == "references" && !strings.Contains(out, "use.go:1") {
			t.Errorf("missing %s evidence: %q", action, out)
		}
	}
}

func TestLSPRejectsInvalidPositionsAndQueries(t *testing.T) {
	ctx := lspWorkspace(t, map[string]string{
		"use.go":  "a.值\n\n",
		"long.go": strings.Repeat("x", bufio.MaxScanTokenSize+1),
		"bad.go":  "abc\xff",
	})
	for _, test := range []struct{ input, want string }{
		{`{"action":"definition","file_path":"use.go","line":1,"character":1}`, "no symbol"},
		{`{"action":"references","file_path":"use.go","line":1,"character":3}`, "character"},
		{`{"action":"hover","file_path":"use.go","line":2,"character":0}`, "character"},
		{`{"action":"hover","file_path":"use.go","line":3,"character":0}`, "line 3"},
		{`{"action":"hover","file_path":"absent","line":0,"character":0}`, "line"},
		{`{"action":"hover","file_path":"long.go","line":1,"character":0}`, "too long"},
		{`{"action":"hover","file_path":"bad.go","line":1,"character":0}`, "UTF-8"},
		{`{"action":"symbols","query":"  "}`, "query"},
		{`{"action":"symbols","query":"A\nB"}`, "query"},
		{`{"action":"symbols","query":"A\u0000B"}`, "query"},
		{`{"action":"definition","file_path":"use.go","line":1,"character":-1}`, "character"},
	} {
		t.Run(test.input, func(t *testing.T) {
			out, err := LSPTool().ExecuteCtx(ctx, test.input)
			if out != "" || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %q, %v; want error containing %q", out, err, test.want)
			}
		})
	}
}

func TestLSPNoMatchDoesNotHideErrorsOrCancellation(t *testing.T) {
	ctx := lspWorkspace(t, map[string]string{"use.go": "Unknown()\n"})
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	tool := LSPTool()
	out, err := tool.ExecuteCtx(ctx, `{"action":"symbols","query":"Unknown"}`)
	if err != nil || !strings.Contains(out, "No symbol") {
		t.Fatalf("no match: %q, %v", out, err)
	}
	out, err = tool.ExecuteCtx(ctx, `{"action":"hover","file_path":"use.go","line":1,"character":0}`)
	if err != nil || !strings.Contains(out, "No definition") || !strings.Contains(out, "Unknown()") {
		t.Errorf("unresolved hover: %q, %v", out, err)
	}
	original := rgPath
	t.Cleanup(func() { rgPath = original })
	rgPath = filepath.Join(t.TempDir(), "missing-rg")
	for _, action := range []string{"definition", "references", "hover", "symbols"} {
		input := fileToolInput(t, map[string]any{"action": action, "file_path": "use.go", "line": 1, "character": 0, "query": "Unknown"})
		for _, test := range []struct {
			ctx  context.Context
			want error
		}{{canceled, context.Canceled}, {ctx, os.ErrNotExist}} {
			out, err := tool.ExecuteCtx(test.ctx, input)
			if out != "" || !errors.Is(err, test.want) {
				t.Errorf("%s: got %q, %v; want %v", action, out, err, test.want)
			}
		}
	}
}

func TestLSPReportsTruncatedResults(t *testing.T) {
	ctx := lspWorkspace(t, map[string]string{"use.go": strings.Repeat("Quote() // "+strings.Repeat("值", 80)+"\n", 105)})
	out, err := LSPTool().ExecuteCtx(ctx, `{"action":"references","file_path":"use.go","line":1,"character":0}`)
	if err != nil || !utf8.ValidString(out) || strings.Count(out, "use.go:") != 50 || !strings.Contains(out, "truncated") {
		t.Fatalf("unexpected results: %.180q, %v", out, err)
	}
}

func TestLSPNavigationDoesNotAuthorizeEdit(t *testing.T) {
	ctx := WithFileReadGuards(lspWorkspace(t, map[string]string{"source.go": "func Quote() {}\n"}), NewFileReadGuards())
	for _, action := range []string{"definition", "references", "hover", "symbols"} {
		out, err := LSPTool().ExecuteCtx(ctx, fmt.Sprintf(`{"action":%q,"file_path":"source.go","line":1,"character":5,"query":"Quote"}`, action))
		if err != nil || !strings.Contains(out, "Quote") {
			t.Fatalf("%s: %q, %v", action, out, err)
		}
	}
	_, err := EditTool().ExecuteCtx(ctx, `{"file_path":"source.go","old_string":"Quote","new_string":"Other"}`)
	if err == nil || !strings.Contains(err.Error(), "not been fully read") {
		t.Fatalf("edit after navigation: %v", err)
	}
}

func TestLSPPreservesMixedSymbolCandidates(t *testing.T) {
	ctx := lspWorkspace(t, map[string]string{
		"source.js": "function QuoteA() {}\nfunction\u00a0QuoteB() {}\n",
	})
	out, err := LSPTool().ExecuteCtx(ctx, `{"action":"symbols","query":"Quo"}`)
	if err != nil || !strings.Contains(out, "source.js:1") || !strings.Contains(out, "source.js:2") || !strings.Contains(out, "QuoteB") {
		t.Fatalf("missing symbol: %q, %v", out, err)
	}
}

func TestLSPTokenBoundaries(t *testing.T) {
	for _, test := range []struct {
		text   string
		column int
		want   string
	}{
		{"x := 123", 5, ""},
		{"\u0301", 0, ""},
		{"变量.e\u03012()", 4, "e\u03012"},
		{"_id2", 3, "_id2"},
	} {
		got, err := lspIdentifier(test.text, 1, test.column)
		if got != test.want || (err != nil) != (test.want == "") {
			t.Errorf("identifier at %q[%d] = %q, %v", test.text, test.column, got, err)
		}
	}
}

func TestLSPPartialCaptureDoesNotSelectOneCandidate(t *testing.T) {
	matches, err := parseLSPMatches("C:\\source.go\x001:func Quote() {} // \xff\nother.go\x002:func Q", true)
	if err != nil || !matches.truncated || len(matches.locations) != 1 || matches.locations[0].File != `C:\source.go` {
		t.Fatalf("partial output: %+v, %v", matches, err)
	}
	out, err := lspHover(t.Context(), "Quote", "use.go", 1, matches)
	if err != nil || !strings.Contains(out, "truncated") || !utf8.ValidString(out) {
		t.Fatalf("truncated hover: %q, %v", out, err)
	}
	if _, err := parseLSPMatches("bad location\n", false); err == nil {
		t.Fatal("accepted malformed output")
	}
}
