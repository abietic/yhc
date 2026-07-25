package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	xansi "github.com/charmbracelet/x/ansi"
)

func TestWidthProfile(t *testing.T) {
	profile := defaultWidthProfile()
	if profile.id != defaultWidthProfileID {
		t.Fatalf("profile ID = %q, want %q", profile.id, defaultWidthProfileID)
	}
	if profile.options.EastAsianWidth || !profile.options.ControlSequences {
		t.Fatalf("unexpected profile options: %+v", profile.options)
	}
	if got := profile.width("\x1b[31mA\x1b[0m"); got != 1 {
		t.Fatalf("ANSI width = %d, want 1", got)
	}
}

func TestTerminalLayoutSafetyWidthPreservesConservativeNonTableContract(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  int
	}{
		{name: "plain ASCII", input: "hello", want: 5},
		{name: "ANSI", input: "\x1b[31mA\x1b[0m", want: 1},
		{name: "bare tag emoji", input: "🏷", want: 2},
		{name: "tag with VS16", input: "🏷️", want: 2},
		{name: "warning bare", input: "⚠", want: 2},
		{name: "checkmark", input: "✅", want: 2},
		{name: "lone regional indicator", input: "🇺", want: 2},
		{name: "flag", input: "🇺🇸", want: 2},
		{name: "mixed", input: "hi🏷ok", want: 6},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := terminalLayoutSafetyWidth(test.input); got != test.want {
				t.Fatalf(
					"terminalLayoutSafetyWidth(%q) = %d, want %d",
					test.input,
					got,
					test.want,
				)
			}
		})
	}

	if got := defaultWidthProfile().width("🇺"); got != 1 {
		t.Fatalf(
			"default table WidthProfile lone regional indicator = %d, want 1",
			got,
		)
	}
}

func TestWidthProfileMatchesIndependentG9Oracle(t *testing.T) {
	profile := defaultWidthProfile()
	oracle := newG9EvidenceWidthProfile()
	for name, cluster := range map[string]string{
		"ascii":        "A",
		"cjk":          "中",
		"nfc":          "é",
		"nfd":          "é",
		"hangul-nfc":   "가",
		"hangul-jamo":  "가",
		"indic":        "क्ष",
		"text-heart":   "❤︎",
		"emoji-heart":  "❤️",
		"modifier-zwj": "👩🏽‍💻",
		"family-zwj":   "👨‍👩‍👧‍👦",
		"lone-ri":      "🇺",
		"flag":         "🇺🇸",
		"keycap":       "1️⃣",
		"bare-tag":     "🏷",
	} {
		if got, want := profile.width(cluster), oracle.cells(cluster); got != want {
			t.Errorf(
				"profile %q case=%q cluster=%q width=%d, independent oracle=%d",
				profile.id,
				name,
				cluster,
				got,
				want,
			)
		}
	}
}

func TestWidthProfileWrapProperties(t *testing.T) {
	profile := defaultWidthProfile()
	cases := []string{
		"plain ASCII text",
		"e\u0301cole",
		"👨‍👩‍👧‍👦 family",
		"क्\u200dष",
		"\x1b[31mred\x1b[0m and \x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\",
	}
	for _, input := range cases {
		for width := 1; width <= 12; width++ {
			lines := profile.wrap(input, width, true)
			if got := xansi.Strip(strings.Join(lines, "")); got != xansi.Strip(input) {
				t.Fatalf("wrap(%q, %d) changed visible bytes: got %q", input, width, got)
			}
			for _, line := range lines {
				if got := profile.width(line); got > width &&
					visibleClusterCount(profile, line) != 1 {
					t.Fatalf(
						"wrap(%q, %d) line width=%d with multiple visible clusters",
						input,
						width,
						got,
					)
				}
			}
		}
	}
}

func TestWidthProfileWordWrapUsesProfileBoundaries(t *testing.T) {
	profile := defaultWidthProfile()
	input := "\x1b[31malpha beta 👩🏽‍💻\x1b[0m"
	lines := profile.wrap(input, 7, false)
	for _, line := range lines {
		if got := profile.width(line); got > 7 &&
			visibleClusterCount(profile, line) != 1 {
			t.Fatalf("word-wrapped line width=%d, want <=7: %q", got, line)
		}
	}
	gotBytes := strings.ReplaceAll(xansi.Strip(strings.Join(lines, "")), " ", "")
	wantBytes := strings.ReplaceAll(xansi.Strip(input), " ", "")
	if gotBytes != wantBytes {
		t.Fatalf("word wrap changed non-break bytes: got %q, want %q", gotBytes, wantBytes)
	}
}

func TestWidthProfileWrapBalancesSGRAndOSC8PerLine(t *testing.T) {
	profile := defaultWidthProfile()
	for name, input := range map[string]string{
		"sgr":  "\x1b[31mabcdef\x1b[0m",
		"osc8": "\x1b]8;;https://example.com\x1b\\abcdef\x1b]8;;\x1b\\",
		"both": "\x1b]8;;https://example.com\x1b\\\x1b[31mabcdef\x1b[0m\x1b]8;;\x1b\\",
	} {
		t.Run(name, func(t *testing.T) {
			lines := profile.wrap(input, 3, true)
			if len(lines) != 2 {
				t.Fatalf("wrapped lines=%d, want 2: %#v", len(lines), lines)
			}
			if got := xansi.Strip(strings.Join(lines, "")); got != "abcdef" {
				t.Fatalf("visible wrapped content=%q, want abcdef", got)
			}
			for index, line := range lines {
				assertWidthProfileControlStateClosed(t, profile, line)
				if got := profile.width(line); got != 3 {
					t.Fatalf("line %d width=%d, want 3: %q", index, got, line)
				}
			}
		})
	}
}

func TestRenderedTableClosesCellControlsBeforeBorders(t *testing.T) {
	profile := defaultWidthProfile()
	for name, value := range map[string]string{
		"sgr":  "\x1b[31mabcdef\x1b[0m",
		"osc8": "\x1b]8;;https://example.com\x1b\\abcdef\x1b]8;;\x1b\\",
	} {
		t.Run(name, func(t *testing.T) {
			table := &parsedTable{
				headers: []tableCell{{raw: "Key"}},
				aligns:  []string{"left"},
				rows:    [][]tableCell{{{raw: value}}},
			}
			rendered := renderTableWithProfile(table, 12, profile)
			if !strings.Contains(xansi.Strip(rendered), "abcd") {
				t.Fatalf("rendered table lost wrapped content: %q", rendered)
			}
			for index, line := range strings.Split(rendered, "\n") {
				assertWidthProfileControlStateClosed(t, profile, line)
				if got := profile.width(line); got > 8 {
					t.Fatalf("line %d width=%d, want <=8: %q", index, got, line)
				}
			}
		})
	}
}

func TestWidthProfileTruncatePreservesClustersAndControls(t *testing.T) {
	profile := defaultWidthProfile()
	input := "\x1b[31m👩🏽‍💻red\x1b[0m " +
		"\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\"
	truncated := profile.truncate(input, 2)
	if !utf8.ValidString(truncated) {
		t.Fatalf("truncate returned invalid UTF-8: %q", truncated)
	}
	if got := profile.width(truncated); got != 2 {
		t.Fatalf("truncate width=%d, want 2: %q", got, truncated)
	}
	for _, control := range []string{
		"\x1b[31m",
		"\x1b[0m",
		"\x1b]8;;https://example.com\x1b\\",
		"\x1b]8;;\x1b\\",
	} {
		if !strings.Contains(truncated, control) {
			t.Fatalf("truncate lost ANSI/OSC control %q: %q", control, truncated)
		}
	}
	if !strings.Contains(truncated, "👩🏽‍💻") {
		t.Fatalf("truncate split the leading grapheme cluster: %q", truncated)
	}
}

func FuzzWidthProfileClusterAndControlPreservation(f *testing.F) {
	for _, seed := range []string{
		"e\u0301", "👩🏽\u200d💻", "🇺🇳", "क्\u200dष", "\x1b[31mred\x1b[0m", "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\",
	} {
		f.Add(seed, uint8(4))
	}
	f.Fuzz(func(t *testing.T, input string, width uint8) {
		if !utf8.ValidString(input) {
			t.Skip()
		}
		profile := defaultWidthProfile()
		if !supportedWidthProfileControls(profile, input) {
			t.Skip()
		}
		limit := int(width%32) + 1
		lines := profile.wrap(input, limit, true)
		want := strings.ReplaceAll(input, "\n", "")
		got := strings.ReplaceAll(xansi.Strip(strings.Join(lines, "")), "\n", "")
		want = xansi.Strip(want)
		if got != want {
			t.Fatalf("wrap changed bytes: got %q, want %q", got, want)
		}
		for _, line := range lines {
			assertWidthProfileControlStateClosed(t, profile, line)
			lineWidth := profile.width(line)
			if lineWidth > limit && visibleClusterCount(profile, line) != 1 {
				t.Fatalf(
					"line width %d exceeds limit %d with multiple visible clusters for %q",
					lineWidth,
					limit,
					line,
				)
			}
		}
		truncated := profile.truncate(input, limit)
		if !utf8.ValidString(truncated) {
			t.Fatalf("truncate returned invalid UTF-8: %q", truncated)
		}
		if got := profile.width(truncated); got > limit {
			t.Fatalf("truncate width %d exceeds limit %d for %q", got, limit, truncated)
		}
	})
}

func supportedWidthProfileControls(
	profile widthProfile,
	input string,
) bool {
	iter := profile.options.StringGraphemes(input)
	for iter.Next() {
		cluster := iter.Value()
		if strings.Contains(cluster, "\x1b") &&
			!isSGRSequence(cluster) &&
			!isOSC8Sequence(cluster) {
			return false
		}
	}
	return true
}

func visibleClusterCount(profile widthProfile, input string) int {
	iter := profile.options.StringGraphemes(input)
	count := 0
	for iter.Next() {
		if profile.clusterWidth(iter.Value(), iter.Width()) > 0 {
			count++
		}
	}
	return count
}

func assertWidthProfileControlStateClosed(
	t *testing.T,
	profile widthProfile,
	line string,
) {
	t.Helper()
	state := widthProfileControlState{}
	state.observe(profile, line)
	if state.sgrReplay != "" || state.osc8Open != "" {
		t.Fatalf(
			"line leaked control state: sgr=%q osc8=%q line=%q",
			state.sgrReplay,
			state.osc8Open,
			line,
		)
	}
}
