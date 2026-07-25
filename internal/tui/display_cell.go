package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	xansi "github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/displaywidth"
)

const defaultWidthProfileID = "unicode-17-uax29-v2.7-displaywidth-v0.11-ambiguous-narrow-ansi7"

// widthProfile is the immutable display-cell policy for table geometry. Its
// value semantics make the selected policy explicit at every layout boundary.
type widthProfile struct {
	id      string
	options displaywidth.Options
}

func defaultWidthProfile() widthProfile {
	return widthProfile{
		id: defaultWidthProfileID,
		options: displaywidth.Options{
			EastAsianWidth:   false,
			ControlSequences: true,
		},
	}
}

// terminalLayoutSafetyWidth is a conservative overflow guard for non-table
// terminal chrome such as chat lines and the status bar. It deliberately keeps
// the historical assumption that broad emoji ranges occupy two cells even
// without an emoji variation selector. Markdown table geometry must use
// widthProfile directly instead of this terminal-variability boundary.
func terminalLayoutSafetyWidth(s string) int {
	stripped := xansi.Strip(s)
	width := 0
	for len(stripped) > 0 {
		cluster, clusterWidth := xansi.FirstGraphemeCluster(
			stripped,
			xansi.GraphemeWidth,
		)
		if clusterWidth < 2 {
			r, _ := utf8.DecodeRuneInString(cluster)
			if isTerminalLayoutSafetyWideRune(r) {
				clusterWidth = 2
			}
		}
		width += clusterWidth
		stripped = stripped[len(cluster):]
	}
	return width
}

func isTerminalLayoutSafetyWideRune(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FFFF:
		return true
	case r >= 0x2600 && r <= 0x26FF:
		return true
	case r >= 0x2700 && r <= 0x27BF:
		return true
	case r >= 0x2300 && r <= 0x23FF:
		return true
	case r >= 0x1F1E0 && r <= 0x1F1FF:
		return true
	default:
		return false
	}
}

func (p widthProfile) width(s string) int {
	iter := p.options.StringGraphemes(s)
	width := 0
	for iter.Next() {
		width += p.clusterWidth(iter.Value(), iter.Width())
	}
	return width
}

func (p widthProfile) truncate(s string, width int) string {
	if width < 0 {
		return ""
	}
	if p.width(s) <= width {
		return s
	}

	var result strings.Builder
	iter := p.options.StringGraphemes(s)
	used := 0
	truncated := false
	for iter.Next() {
		cluster := iter.Value()
		clusterWidth := p.clusterWidth(cluster, iter.Width())
		if !truncated && used+clusterWidth <= width {
			result.WriteString(cluster)
			used += clusterWidth
			continue
		}
		truncated = true
		if isANSIControlCluster(cluster, clusterWidth) &&
			p.options.String(cluster) == 0 {
			// Keep trailing resets and OSC terminators so truncation cannot
			// leak style or hyperlink state into the following table cell.
			// Re-measure the sequence on its own: a zero-width fragment in
			// parser context can become a visible incomplete escape after
			// surrounding omitted bytes are removed.
			result.WriteString(cluster)
		}
	}
	return p.balanceControlLines([]string{result.String()})[0]
}

// wrap returns display-cell bounded lines without splitting an extended
// grapheme cluster or discarding ANSI SGR/OSC bytes. Word wrapping prefers the
// last ASCII whitespace that fits; hard wrapping uses the same cluster walk.
func (p widthProfile) wrap(s string, width int, hardWrap bool) []string {
	if width <= 0 {
		return p.balanceControlLines([]string{s})
	}
	if p.width(s) <= width {
		return p.balanceControlLines([]string{s})
	}

	var lines []string
	for len(s) > 0 {
		line, rest := p.wrapLine(s, width, hardWrap)
		lines = append(lines, line)
		if rest == s { // defensive progress guard for malformed input.
			break
		}
		s = rest
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return p.balanceControlLines(lines)
}

func (p widthProfile) wrapLine(s string, width int, hardWrap bool) (string, string) {
	it := p.options.StringGraphemes(s)
	used, end := 0, 0
	lastSpaceEnd := -1

	for it.Next() {
		cluster := it.Value()
		clusterWidth := p.clusterWidth(cluster, it.Width())
		if cluster == "\n" {
			return s[:end], s[end+len(cluster):]
		}
		if used+clusterWidth > width {
			if !hardWrap && lastSpaceEnd >= 0 {
				return strings.TrimRight(s[:lastSpaceEnd], " \t"), strings.TrimLeft(s[lastSpaceEnd:], " \t")
			}
			if used == 0 {
				// A single wide cluster cannot fit. Keep it intact so callers
				// never emit an invalid partial grapheme. Zero-width control
				// prefixes remain attached to that first visible cluster.
				clusterEnd := end + len(cluster)
				return s[:clusterEnd], s[clusterEnd:]
			}
			return s[:end], s[end:]
		}
		used += clusterWidth
		end += len(cluster)
		if cluster == " " || cluster == "\t" {
			lastSpaceEnd = end
		}
	}
	return s, ""
}

func (p widthProfile) clusterWidth(cluster string, measured int) int {
	if cluster == "" || isANSIControlCluster(cluster, measured) {
		return measured
	}

	// The deterministic project profile deliberately treats an unpaired
	// regional indicator as text. A paired flag remains the displaywidth
	// stack's two-cell grapheme.
	if runeCount := utf8.RuneCountInString(cluster); runeCount == 1 {
		r, _ := utf8.DecodeRuneInString(cluster)
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			return 1
		}
		// U+1F3F7 has text presentation in Unicode data but is rendered as a
		// two-cell label glyph by the terminals covered by the G9 contract.
		if r == 0x1F3F7 {
			return 2
		}
	}

	// Indic conjuncts joined by a script virama occupy the two-cell geometry
	// selected by the G9 terminal profile. Count letters instead of matching
	// fixture strings so the policy applies to the supported Indic scripts.
	letters := 0
	hasLinker := false
	for _, r := range cluster {
		if unicode.IsLetter(r) {
			letters++
		}
		if isIndicLinker(r) {
			hasLinker = true
		}
	}
	if hasLinker && letters >= 2 && measured < 2 {
		return 2
	}
	return measured
}

func isANSIControlCluster(cluster string, width int) bool {
	return width == 0 && len(cluster) > 0 && cluster[0] == '\x1b'
}

func isIndicLinker(r rune) bool {
	switch r {
	case 0x094D, // Devanagari
		0x09CD, // Bengali
		0x0A4D, // Gurmukhi
		0x0ACD, // Gujarati
		0x0B4D, // Oriya
		0x0BCD, // Tamil
		0x0C4D, // Telugu
		0x0CCD, // Kannada
		0x0D4D, // Malayalam
		0x0DCA: // Sinhala
		return true
	default:
		return false
	}
}

type widthProfileControlState struct {
	sgrReplay string
	osc8Open  string
}

func (p widthProfile) balanceControlLines(lines []string) []string {
	state := widthProfileControlState{}
	balanced := make([]string, len(lines))
	for index, line := range lines {
		prefix := state.replay()
		state.observe(p, line)
		balanced[index] = prefix + line + state.close()
	}
	return balanced
}

func (s *widthProfileControlState) observe(
	profile widthProfile,
	line string,
) {
	iter := profile.options.StringGraphemes(line)
	for iter.Next() {
		sequence := iter.Value()
		if !isANSIControlCluster(sequence, iter.Width()) {
			continue
		}
		switch {
		case isSGRSequence(sequence):
			if isFullSGRReset(sequence) {
				s.sgrReplay = ""
			} else {
				// Replaying the ordered SGR delta preserves partial resets,
				// extended colors, and later overrides without constructing a
				// second style model.
				s.sgrReplay += sequence
			}
		case isOSC8Sequence(sequence):
			if isOSC8Close(sequence) {
				s.osc8Open = ""
			} else {
				s.osc8Open = sequence
			}
		}
	}
}

func (s widthProfileControlState) replay() string {
	return s.osc8Open + s.sgrReplay
}

func (s widthProfileControlState) close() string {
	var close strings.Builder
	if s.sgrReplay != "" {
		close.WriteString("\x1b[0m")
	}
	if s.osc8Open != "" {
		close.WriteString("\x1b]8;;\x1b\\")
	}
	return close.String()
}

func isSGRSequence(sequence string) bool {
	return len(sequence) >= 3 &&
		strings.HasPrefix(sequence, "\x1b[") &&
		strings.HasSuffix(sequence, "m")
}

func isFullSGRReset(sequence string) bool {
	return sequence == "\x1b[m" || sequence == "\x1b[0m"
}

func isOSC8Sequence(sequence string) bool {
	if !strings.HasPrefix(sequence, "\x1b]8;") ||
		(!strings.HasSuffix(sequence, "\a") &&
			!strings.HasSuffix(sequence, "\x1b\\")) {
		return false
	}
	body := strings.TrimPrefix(sequence, "\x1b]8;")
	body = strings.TrimSuffix(body, "\a")
	body = strings.TrimSuffix(body, "\x1b\\")
	return strings.Contains(body, ";")
}

func isOSC8Close(sequence string) bool {
	if !isOSC8Sequence(sequence) {
		return false
	}
	body := strings.TrimPrefix(sequence, "\x1b]8;")
	body = strings.TrimSuffix(body, "\a")
	body = strings.TrimSuffix(body, "\x1b\\")
	parts := strings.SplitN(body, ";", 2)
	return len(parts) == 2 && parts[1] == ""
}
