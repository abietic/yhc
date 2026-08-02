package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

type p411PromotionProjectionFixture struct {
	name        string
	profile     DisplayCellProfile
	content     string
	innerWidth  int
	innerOrigin int
	align       string
	directAlign bool
	wantPlain   []string
}

func TestP411PromotionFreezesProfileOwnedInnerProjection(t *testing.T) {
	t.Parallel()

	narrow := DefaultDisplayCellProfile()
	widePolicy := defaultDisplayCellPolicy()
	widePolicy.AmbiguousWidth = "wide"
	wide := newDisplayCellProfile(widePolicy)
	fixtures := []p411PromotionProjectionFixture{
		{
			name:    "tab uses bordered padded origin",
			profile: narrow, content: "\tX",
			innerWidth: 6, innerOrigin: 2,
			wantPlain: []string{"  X   "},
		},
		{
			name:    "combining cluster stays whole",
			profile: narrow, content: "e\u0301X",
			innerWidth: 4, innerOrigin: 1,
			wantPlain: []string{"e\u0301X  "},
		},
		{
			name:    "emoji ZWJ cluster stays whole",
			profile: narrow, content: "👩‍💻X",
			innerWidth: 4, innerOrigin: 2,
			wantPlain: []string{"👩‍💻X "},
		},
		{
			name:    "ambiguous scalar follows narrow profile",
			profile: narrow, content: "·X",
			innerWidth: 3, innerOrigin: 1,
			wantPlain: []string{"·X "},
		},
		{
			name:    "ambiguous scalar follows wide profile",
			profile: wide, content: "·X",
			innerWidth: 3, innerOrigin: 1,
			wantPlain: []string{"·X"},
		},
		{
			name:    "profile owns wrapping and row padding",
			profile: narrow, content: "ab cd",
			innerWidth: 3, innerOrigin: 1,
			wantPlain: []string{"ab ", "cd "},
		},
		{
			name:    "right alignment expands tab at aligned origin",
			profile: narrow, content: "\tX",
			innerWidth: 7, innerOrigin: 1, align: "right", directAlign: true,
			wantPlain: []string{"   X   "},
		},
	}

	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()
			var rows []string
			if fixture.directAlign {
				rows = []string{fixture.profile.padAligned(
					fixture.content,
					fixture.innerWidth,
					fixture.align,
					fixture.innerOrigin,
				)}
			} else {
				rows = contentWrapLines(
					fixture.profile,
					fixture.content,
					fixture.innerWidth,
					fixture.innerOrigin,
				)
				for index := range rows {
					rows[index] = fixture.profile.padAligned(
						rows[index],
						fixture.innerWidth,
						fixture.align,
						fixture.innerOrigin,
					)
				}
			}
			if got := rows; !equalStrings(got, fixture.wantPlain) {
				t.Fatalf("projected rows = %#v, want %#v", got, fixture.wantPlain)
			}
			for index, row := range rows {
				if got := fixture.profile.measure(row, fixture.innerOrigin); got != fixture.innerWidth {
					t.Fatalf("row %d width = %d, want %d: %q", index, got, fixture.innerWidth, row)
				}
			}
		})
	}
}

func TestP411PromotionReproducesNonZeroOriginTabMismatch(t *testing.T) {
	t.Parallel()

	profile := DefaultDisplayCellProfile()
	style := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Padding(0, 1)
	const bodyWidth = 8

	current := stripANSIForTest(contentRenderStyleWidth(
		profile,
		style,
		bodyWidth,
		"\tX",
	))
	currentOriginZero := stripANSIForTest(style.
		Width(bodyWidth + style.GetHorizontalBorderSize()).
		Render(profile.expandTabs("\tX", 0)))
	if current != currentOriginZero {
		t.Fatalf("adapter no longer matches its origin-zero characterization:\n%s", current)
	}

	innerOrigin := style.GetBorderLeftSize() + style.GetPaddingLeft()
	targetOrigin := stripANSIForTest(style.
		Width(bodyWidth + style.GetHorizontalBorderSize()).
		Render(profile.expandTabs("\tX", innerOrigin)))
	if current == targetOrigin {
		t.Fatalf("fixture no longer reproduces the tab-origin mismatch:\n%s", current)
	}
	if !strings.Contains(current, "│     X") || !strings.Contains(targetOrigin, "│   X") {
		t.Fatalf("unexpected differential:\ncurrent=%q\ntarget-origin=%q", current, targetOrigin)
	}
	if got, want := maxProfileLineWidth(profile, current), bodyWidth+style.GetHorizontalBorderSize(); got != want {
		t.Fatalf("current outer width = %d, want %d", got, want)
	}
	if got := maxProfileLineWidth(profile, targetOrigin); got != bodyWidth+style.GetHorizontalBorderSize() {
		t.Fatalf("target-origin outer width = %d, want %d", got, bodyWidth+style.GetHorizontalBorderSize())
	}
}

func TestP411PromotionCurrentAdapterDifferentialBoundaries(t *testing.T) {
	t.Parallel()

	profile := DefaultDisplayCellProfile()
	fixtures := []struct {
		name      string
		style     lipgloss.Style
		bodyWidth int
		content   string
		wantDrift int
	}{
		{name: "plain combining", style: lipgloss.NewStyle(), bodyWidth: 6, content: "e\u0301X"},
		{name: "rounded emoji", style: lipgloss.NewStyle().Border(lipgloss.RoundedBorder()), bodyWidth: 6, content: "👩‍💻X"},
		{name: "Indic conjunct exposes width drift", style: lipgloss.NewStyle().Padding(0, 2, 0, 1), bodyWidth: 8, content: "क्ष X", wantDrift: 1},
		{name: "centered wrap", style: lipgloss.NewStyle().AlignHorizontal(lipgloss.Center), bodyWidth: 5, content: "ab cd"},
		{name: "SGR and OSC8", style: lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Padding(0, 1), bodyWidth: 10, content: "\x1b[31m赤\x1b[0m \x1b]8;;https://example.test\x1b\\link\x1b]8;;\x1b\\"},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()
			rendered := contentRenderStyleWidth(profile, fixture.style, fixture.bodyWidth, fixture.content)
			plain := stripANSIForTest(rendered)
			wantOuter := fixture.bodyWidth + fixture.style.GetHorizontalBorderSize()
			for row, line := range strings.Split(plain, "\n") {
				got := profile.measure(line, 0)
				if fixture.wantDrift == 0 && got != wantOuter {
					t.Fatalf("row %d outer width = %d, want %d: %q", row, got, wantOuter, line)
				}
				if fixture.wantDrift != 0 && got != wantOuter+fixture.wantDrift {
					t.Fatalf("row %d reproduced drift = %d, want %d: width=%d outer=%d line=%q", row, got-wantOuter, fixture.wantDrift, got, wantOuter, line)
				}
			}
		})
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func maxProfileLineWidth(profile DisplayCellProfile, value string) int {
	width := 0
	for _, line := range strings.Split(value, "\n") {
		width = max(width, profile.measure(line, 0))
	}
	return width
}
