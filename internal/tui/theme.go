package tui

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/abietic/yhc/internal/tui/terminalcap"
)

// ThemeName identifies a color theme.
type ThemeName string

const (
	ThemeDark      ThemeName = "dark"
	ThemeLight     ThemeName = "light"
	ThemeDarkAnsi  ThemeName = "dark-ansi"
	ThemeLightAnsi ThemeName = "light-ansi"
	ThemeSnowy     ThemeName = "snowy"     // high-contrast light
	ThemeAubergine ThemeName = "aubergine" // muted dark purple
)

func normalizeThemeName(name string) ThemeName {
	return ThemeName(strings.ToLower(strings.TrimSpace(name)))
}

func isSupportedTheme(name ThemeName) bool {
	switch name {
	case ThemeDark, ThemeLight, ThemeDarkAnsi, ThemeLightAnsi, ThemeSnowy, ThemeAubergine:
		return true
	default:
		return false
	}
}

// colorPalette holds all the semantic color values for a theme.
type colorPalette struct {
	brand       lipgloss.Color
	permission  lipgloss.Color
	border      lipgloss.Color
	green       lipgloss.Color
	red         lipgloss.Color
	warning     lipgloss.Color
	subtle      lipgloss.Color
	inactive    lipgloss.Color
	hintBorder  lipgloss.Color
	placeholder lipgloss.Color
	userMsgBg   lipgloss.Color
	shimmer     lipgloss.Color
	stalled     lipgloss.Color
	clawdBody   lipgloss.Color
	clawdBg     lipgloss.Color

	// Revontuli schema fields. P19.0.1 maps them from existing palette values;
	// P19.0.2 owns their project-native values.
	auroraSky  lipgloss.Color
	selection  lipgloss.Color
	enoBody    lipgloss.Color
	enoOutline lipgloss.Color

	// Diff
	diffAddedBg      lipgloss.Color
	diffRemovedBg    lipgloss.Color
	diffAddedDimBg   lipgloss.Color
	diffRemovedDimBg lipgloss.Color
	diffAddedWord    lipgloss.Color
	diffRemovedWord  lipgloss.Color
}

// withRevontuliSchema supplies the zero-diff P19.0.1 token aliases. ANSI
// themes have no user-message background, so their selection surface reuses
// the existing border color rather than introducing a truecolor value.
func withRevontuliSchema(p colorPalette) colorPalette {
	p.auroraSky = p.permission
	p.selection = p.userMsgBg
	if p.selection == "" {
		p.selection = p.border
	}
	p.enoBody = p.clawdBody
	p.enoOutline = p.border
	return p
}

// darkPalette is the default dark theme (truecolor).
var darkPalette = withRevontuliSchema(colorPalette{
	brand:       lipgloss.Color("#D77757"),
	permission:  lipgloss.Color("#B1B9F9"),
	border:      lipgloss.Color("#888888"),
	green:       lipgloss.Color("#67C27E"),
	red:         lipgloss.Color("#ED6971"),
	warning:     lipgloss.Color("#E4B35C"),
	subtle:      lipgloss.Color("#646464"),
	inactive:    lipgloss.Color("#999999"),
	hintBorder:  lipgloss.Color("#525252"),
	placeholder: lipgloss.Color("#6B7280"),
	userMsgBg:   lipgloss.Color("#373737"),
	shimmer:     lipgloss.Color("#FFA078"),
	stalled:     lipgloss.Color("#AB2B3F"),
	clawdBody:   lipgloss.Color("#D77757"),
	clawdBg:     lipgloss.Color("#000000"),

	diffAddedBg:      lipgloss.Color("#225C2B"),
	diffRemovedBg:    lipgloss.Color("#7A2936"),
	diffAddedDimBg:   lipgloss.Color("#47584A"),
	diffRemovedDimBg: lipgloss.Color("#69484D"),
	diffAddedWord:    lipgloss.Color("#38A660"),
	diffRemovedWord:  lipgloss.Color("#B3596B"),
})

// lightPalette is for light terminal backgrounds (truecolor).
var lightPalette = withRevontuliSchema(colorPalette{
	brand:       lipgloss.Color("#B8553D"),
	permission:  lipgloss.Color("#6366B8"),
	border:      lipgloss.Color("#AAAAAA"),
	green:       lipgloss.Color("#2E8B57"),
	red:         lipgloss.Color("#CC3333"),
	warning:     lipgloss.Color("#B8860B"),
	subtle:      lipgloss.Color("#888888"),
	inactive:    lipgloss.Color("#666666"),
	hintBorder:  lipgloss.Color("#CCCCCC"),
	placeholder: lipgloss.Color("#9CA3AF"),
	userMsgBg:   lipgloss.Color("#F0F0F0"),
	shimmer:     lipgloss.Color("#E07040"),
	stalled:     lipgloss.Color("#CC2244"),
	clawdBody:   lipgloss.Color("#D77757"),
	clawdBg:     lipgloss.Color("#FFFFFF"),

	diffAddedBg:      lipgloss.Color("#DCFCE7"),
	diffRemovedBg:    lipgloss.Color("#FEE2E2"),
	diffAddedDimBg:   lipgloss.Color("#E8F5E9"),
	diffRemovedDimBg: lipgloss.Color("#FFEBEE"),
	diffAddedWord:    lipgloss.Color("#166534"),
	diffRemovedWord:  lipgloss.Color("#991B1B"),
})

// darkAnsiPalette uses ANSI-16 colors for terminals without truecolor.
var darkAnsiPalette = withRevontuliSchema(colorPalette{
	brand:       lipgloss.Color("3"),  // yellow
	permission:  lipgloss.Color("12"), // bright blue
	border:      lipgloss.Color("8"),  // bright black (gray)
	green:       lipgloss.Color("2"),  // green
	red:         lipgloss.Color("1"),  // red
	warning:     lipgloss.Color("3"),  // yellow
	subtle:      lipgloss.Color("8"),  // bright black
	inactive:    lipgloss.Color("7"),  // white (dim on dark bg)
	hintBorder:  lipgloss.Color("8"),  // bright black
	placeholder: lipgloss.Color("8"),  // bright black
	userMsgBg:   lipgloss.Color(""),   // no background in ANSI mode
	shimmer:     lipgloss.Color("11"), // bright yellow
	stalled:     lipgloss.Color("9"),  // bright red
	clawdBody:   lipgloss.Color("9"),  // bright red
	clawdBg:     lipgloss.Color("0"),  // black

	diffAddedBg:      lipgloss.Color(""),
	diffRemovedBg:    lipgloss.Color(""),
	diffAddedDimBg:   lipgloss.Color(""),
	diffRemovedDimBg: lipgloss.Color(""),
	diffAddedWord:    lipgloss.Color("2"), // green
	diffRemovedWord:  lipgloss.Color("1"), // red
})

// lightAnsiPalette uses ANSI-16 colors for light-background terminals.
var lightAnsiPalette = withRevontuliSchema(colorPalette{
	brand:       lipgloss.Color("1"), // red (warm on light bg)
	permission:  lipgloss.Color("4"), // blue
	border:      lipgloss.Color("7"), // white/gray
	green:       lipgloss.Color("2"), // green
	red:         lipgloss.Color("1"), // red
	warning:     lipgloss.Color("3"), // yellow
	subtle:      lipgloss.Color("7"), // white (gray on light)
	inactive:    lipgloss.Color("8"), // bright black
	hintBorder:  lipgloss.Color("7"), // white
	placeholder: lipgloss.Color("8"), // bright black
	userMsgBg:   lipgloss.Color(""),  // no background
	shimmer:     lipgloss.Color("3"), // yellow
	stalled:     lipgloss.Color("9"), // bright red
	clawdBody:   lipgloss.Color("9"), // bright red
	clawdBg:     lipgloss.Color("0"), // black

	diffAddedBg:      lipgloss.Color(""),
	diffRemovedBg:    lipgloss.Color(""),
	diffAddedDimBg:   lipgloss.Color(""),
	diffRemovedDimBg: lipgloss.Color(""),
	diffAddedWord:    lipgloss.Color("2"),
	diffRemovedWord:  lipgloss.Color("1"),
})

// snowyPalette is a high-contrast light theme (truecolor).
var snowyPalette = withRevontuliSchema(colorPalette{
	brand:       lipgloss.Color("#A0522D"),
	permission:  lipgloss.Color("#4B0082"),
	border:      lipgloss.Color("#B0B0B0"),
	green:       lipgloss.Color("#006400"),
	red:         lipgloss.Color("#8B0000"),
	warning:     lipgloss.Color("#8B6914"),
	subtle:      lipgloss.Color("#696969"),
	inactive:    lipgloss.Color("#505050"),
	hintBorder:  lipgloss.Color("#D0D0D0"),
	placeholder: lipgloss.Color("#808080"),
	userMsgBg:   lipgloss.Color("#FAFAFA"),
	shimmer:     lipgloss.Color("#CD6839"),
	stalled:     lipgloss.Color("#8B0000"),
	clawdBody:   lipgloss.Color("#D77757"),
	clawdBg:     lipgloss.Color("#FFFFFF"),

	diffAddedBg:      lipgloss.Color("#E6FFE6"),
	diffRemovedBg:    lipgloss.Color("#FFE6E6"),
	diffAddedDimBg:   lipgloss.Color("#F0FFF0"),
	diffRemovedDimBg: lipgloss.Color("#FFF0F0"),
	diffAddedWord:    lipgloss.Color("#006400"),
	diffRemovedWord:  lipgloss.Color("#8B0000"),
})

// auberginePalette is a muted dark purple theme (truecolor).
var auberginePalette = withRevontuliSchema(colorPalette{
	brand:       lipgloss.Color("#C9A0DC"),
	permission:  lipgloss.Color("#9B8EC4"),
	border:      lipgloss.Color("#6B5B7B"),
	green:       lipgloss.Color("#7BC67B"),
	red:         lipgloss.Color("#E06C75"),
	warning:     lipgloss.Color("#D4A76A"),
	subtle:      lipgloss.Color("#5C4D6B"),
	inactive:    lipgloss.Color("#8B7B9B"),
	hintBorder:  lipgloss.Color("#4A3B5B"),
	placeholder: lipgloss.Color("#6B5B7B"),
	userMsgBg:   lipgloss.Color("#2E1E3E"),
	shimmer:     lipgloss.Color("#DDA0DD"),
	stalled:     lipgloss.Color("#943D5E"),
	clawdBody:   lipgloss.Color("#D77757"),
	clawdBg:     lipgloss.Color("#000000"),

	diffAddedBg:      lipgloss.Color("#1E3A2E"),
	diffRemovedBg:    lipgloss.Color("#3E1E2E"),
	diffAddedDimBg:   lipgloss.Color("#2E4A3E"),
	diffRemovedDimBg: lipgloss.Color("#4E2E3E"),
	diffAddedWord:    lipgloss.Color("#7BC67B"),
	diffRemovedWord:  lipgloss.Color("#E06C75"),
})

// getPalette returns the color palette for the given theme name.
func getPalette(name ThemeName) colorPalette {
	switch name {
	case ThemeLight:
		return lightPalette
	case ThemeDarkAnsi:
		return darkAnsiPalette
	case ThemeLightAnsi:
		return lightAnsiPalette
	case ThemeSnowy:
		return snowyPalette
	case ThemeAubergine:
		return auberginePalette
	default:
		return darkPalette
	}
}

// ResolveTheme determines the effective theme from user config, environment,
// and terminal capability detection.
//
// Priority: 1) EINO_THEME env var, 2) config theme setting, 3) auto-detection.
func ResolveTheme(configTheme string) ThemeName {
	return ResolveThemeForCapabilities(configTheme, terminalcap.Current(false))
}

// ResolveExplicitTheme validates a runtime theme selection without consulting
// EINO_THEME or config. Environment and config choose only the startup theme;
// an explicit /theme choice owns the active theme for the rest of the process.
func ResolveExplicitTheme(name string) (ThemeName, error) {
	theme := normalizeThemeName(name)
	if !isSupportedTheme(theme) {
		return "", fmt.Errorf(
			"unsupported theme %q (choose dark, light, dark-ansi, light-ansi, snowy, or aubergine)",
			strings.TrimSpace(name),
		)
	}
	return theme, nil
}

// ResolveThemeForCapabilities selects a theme from an already-probed terminal
// snapshot, avoiding independent color heuristics across TUI components.
func ResolveThemeForCapabilities(configTheme string, caps terminalcap.Capabilities) ThemeName {
	// Invalid startup values are ignored so rendering and theme identity cannot
	// silently disagree through getPalette's fallback.
	if env := os.Getenv("EINO_THEME"); env != "" {
		if theme := normalizeThemeName(env); isSupportedTheme(theme) {
			return theme
		}
	}

	if configTheme != "" {
		if theme := normalizeThemeName(configTheme); isSupportedTheme(theme) {
			return theme
		}
	}

	// Auto-detect: check if terminal supports truecolor
	if caps.Color != terminalcap.ColorTrueColor && caps.Color != terminalcap.ColorANSI256 {
		return ThemeDarkAnsi
	}
	return ThemeDark
}

// stylesFromPalette builds a Styles struct from a color palette.
func stylesFromPalette(p colorPalette) Styles {
	s := Styles{
		Header: lipgloss.NewStyle().
			Bold(true).
			Foreground(p.brand).
			PaddingLeft(1),
		StatusBar: lipgloss.NewStyle().
			Foreground(p.inactive).
			PaddingLeft(1),

		UserPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(p.brand),
		UserContent: lipgloss.NewStyle().
			PaddingLeft(2),
		UserMessageBlock: lipgloss.NewStyle().
			Padding(0, 1),
		AssistantPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(p.brand),
		AssistantContent: lipgloss.NewStyle().
			PaddingLeft(2),
		SystemMessage: lipgloss.NewStyle().
			Foreground(p.inactive).
			Italic(true).
			PaddingLeft(2),

		ToolHeader: lipgloss.NewStyle().
			PaddingLeft(2),
		ToolBody: lipgloss.NewStyle().
			Foreground(p.subtle).
			PaddingLeft(4),
		ToolSuccess: lipgloss.NewStyle().
			Foreground(p.green),
		ToolError: lipgloss.NewStyle().
			Foreground(p.red),
		ToolRunning: lipgloss.NewStyle().
			Foreground(p.warning),
		ToolName: lipgloss.NewStyle().
			Bold(true),

		EditorBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(p.border).
			Padding(0, 1),
		EditorPrompt: lipgloss.NewStyle().
			Bold(true).
			Foreground(p.brand),

		DialogBorder: lipgloss.NewStyle().
			Border(lipgloss.Border{Top: "─"}).
			BorderForeground(p.permission).
			Padding(0, 1),
		DialogTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(p.permission),
		DialogHelp: lipgloss.NewStyle().
			Foreground(p.inactive),

		Subtle:  lipgloss.NewStyle().Foreground(p.subtle),
		Dim:     lipgloss.NewStyle().Foreground(p.inactive).Faint(true),
		Bold:    lipgloss.NewStyle().Bold(true),
		Error:   lipgloss.NewStyle().Foreground(p.red),
		Warning: lipgloss.NewStyle().Foreground(p.warning),
		HintBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(p.hintBorder).
			Padding(0, 1),
		Placeholder: lipgloss.NewStyle().
			Foreground(p.placeholder).
			Italic(true),
		ClawdBody: lipgloss.NewStyle().Foreground(p.clawdBody),
		ClawdFill: lipgloss.NewStyle().Foreground(p.clawdBody).Background(p.clawdBg),

		SpinnerShimmer: lipgloss.NewStyle().Foreground(p.shimmer),
		SpinnerStalled: lipgloss.NewStyle().Foreground(p.stalled),

		AuroraSky:  lipgloss.NewStyle().Foreground(p.auroraSky),
		Selection:  lipgloss.NewStyle().Background(p.selection),
		EnoBody:    lipgloss.NewStyle().Foreground(p.enoBody),
		EnoOutline: lipgloss.NewStyle().Foreground(p.enoOutline),

		Selected:  lipgloss.NewStyle().Reverse(true),
		Highlight: lipgloss.NewStyle().Bold(true),

		DiffAdded:       lipgloss.NewStyle().Background(p.diffAddedBg),
		DiffRemoved:     lipgloss.NewStyle().Background(p.diffRemovedBg),
		DiffAddedDim:    lipgloss.NewStyle().Background(p.diffAddedDimBg),
		DiffRemovedDim:  lipgloss.NewStyle().Background(p.diffRemovedDimBg),
		DiffAddedWord:   lipgloss.NewStyle().Foreground(p.diffAddedWord),
		DiffRemovedWord: lipgloss.NewStyle().Foreground(p.diffRemovedWord),
	}

	// Only apply user message background if it's set (ANSI themes skip it)
	if p.userMsgBg != "" {
		s.UserMessageBlock = s.UserMessageBlock.Background(p.userMsgBg)
	}

	return s
}

// StylesForTheme returns a Styles struct for the given theme name.
func StylesForTheme(name ThemeName) Styles {
	return stylesFromPalette(getPalette(name))
}
