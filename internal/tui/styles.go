package tui

import "github.com/charmbracelet/lipgloss"

const (
	systemIdentityGlyph    = "\u2727" // ✧ Revontuli outline star for system voice.
	assistantIdentityGlyph = "\u2726" // ✦ Revontuli filled star for agent voice.
)

// Styles holds all the lipgloss styles for the TUI.
type Styles struct {
	// theme identifies the canonical palette that produced this value. It is
	// intentionally private: App owns theme selection and passes Styles to
	// renderers instead of exposing another mutable theme authority.
	theme ThemeName

	// Layout
	Header    lipgloss.Style
	StatusBar lipgloss.Style

	// Messages
	UserPrefix       lipgloss.Style
	UserContent      lipgloss.Style
	UserMessageBlock lipgloss.Style // background tint for user messages
	AssistantPrefix  lipgloss.Style
	AssistantContent lipgloss.Style
	SystemMessage    lipgloss.Style

	// Tools
	ToolHeader  lipgloss.Style
	ToolBody    lipgloss.Style
	ToolSuccess lipgloss.Style
	ToolError   lipgloss.Style
	ToolRunning lipgloss.Style
	ToolName    lipgloss.Style

	// Editor
	EditorBorder lipgloss.Style
	EditorPrompt lipgloss.Style

	// Dialog
	DialogBorder lipgloss.Style
	DialogTitle  lipgloss.Style
	DialogHelp   lipgloss.Style

	// General
	Subtle      lipgloss.Style
	Dim         lipgloss.Style // secondary/faint text (lighter than Subtle)
	Bold        lipgloss.Style
	Error       lipgloss.Style
	Warning     lipgloss.Style
	HintBorder  lipgloss.Style // command hint overlay border
	Placeholder lipgloss.Style // empty-state placeholder text
	ClawdBody   lipgloss.Style // semantic Clawd body/limb color
	ClawdFill   lipgloss.Style // body color on the semantic terminal background

	// Spinner shimmer colors (for interpolation in renderSpinner)
	SpinnerShimmer lipgloss.Style // brighter variant for shimmer pulse
	SpinnerStalled lipgloss.Style // error-tinted for stall indication

	// Revontuli semantic tokens. P19.0.1 introduced the four identity fields;
	// P19.3.0 added the independent raised-element surface.
	AuroraSky  lipgloss.Style // sky accent
	Selection  lipgloss.Style // selected-row surface
	Element    lipgloss.Style // raised element surface (for example inline code)
	EnoBody    lipgloss.Style // Eno mascot body tone
	EnoOutline lipgloss.Style // Eno mascot outline tone

	// Selection/highlighting
	Selected  lipgloss.Style // reverse video for selected items
	Highlight lipgloss.Style // bold for search match highlights

	// Diff colors (for future diff rendering)
	DiffAdded       lipgloss.Style // line-level added background
	DiffRemoved     lipgloss.Style // line-level removed background
	DiffAddedDim    lipgloss.Style // dimmed added background
	DiffRemovedDim  lipgloss.Style // dimmed removed background
	DiffAddedWord   lipgloss.Style // word-level added highlight
	DiffRemovedWord lipgloss.Style // word-level removed highlight

	// Scrollbar
	ScrollThumb lipgloss.Color
	ScrollTrack lipgloss.Color
}

func defaultStyles() Styles {
	// Reference: claude-code-ripe/src/utils/theme.ts (dark theme)
	claude := lipgloss.Color("#D77757")       // rgb(215,119,87) — brand orange
	permission := lipgloss.Color("#B1B9F9")   // rgb(177,185,249) — permission blue-purple
	promptBorder := lipgloss.Color("#888888") // rgb(136,136,136)
	green := lipgloss.Color("#67C27E")        // rgb(103,194,126) — success
	red := lipgloss.Color("#ED6971")          // rgb(237,105,113) — error
	warning := lipgloss.Color("#E4B35C")      // rgb(228,179,92) — warning/amber
	subtle := lipgloss.Color("#646464")       // rgb(100,100,100) — subtle
	inactive := lipgloss.Color("#999999")     // rgb(153,153,153) — inactive
	hintBorderC := lipgloss.Color("#525252")  // rgb(82,82,82) — hint overlay border
	placeholder := lipgloss.Color("#6B7280")  // rgb(107,114,128) — placeholder text
	userMsgBg := lipgloss.Color("#373737")    // rgb(55,55,55) — user message background
	shimmer := lipgloss.Color("#FFA078")      // rgb(255,160,120) — claudeShimmer
	stalledRed := lipgloss.Color("#AB2B3F")   // rgb(171,43,63) — ERROR_RED from reference

	// Diff colors — reference: theme.ts dark theme
	diffAddedBg := lipgloss.Color("#225C2B")      // rgb(34,92,43)
	diffRemovedBg := lipgloss.Color("#7A2936")    // rgb(122,41,54)
	diffAddedDimBg := lipgloss.Color("#47584A")   // rgb(71,88,74)
	diffRemovedDimBg := lipgloss.Color("#69484D") // rgb(105,72,77)
	diffAddedWordC := lipgloss.Color("#38A660")   // rgb(56,166,96)
	diffRemovedWordC := lipgloss.Color("#B3596B") // rgb(179,89,107)

	return Styles{
		theme: ThemePolarNight,

		Header: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude).
			PaddingLeft(1),
		StatusBar: lipgloss.NewStyle().
			Foreground(inactive).
			PaddingLeft(1),

		UserPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude),
		UserContent: lipgloss.NewStyle().
			PaddingLeft(2),
		UserMessageBlock: lipgloss.NewStyle().
			Background(userMsgBg).
			Padding(0, 1),
		AssistantPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude),
		AssistantContent: lipgloss.NewStyle().
			PaddingLeft(2),
		SystemMessage: lipgloss.NewStyle().
			Foreground(inactive).
			Italic(true).
			PaddingLeft(2),

		ToolHeader: lipgloss.NewStyle().
			PaddingLeft(2),
		ToolBody: lipgloss.NewStyle().
			Foreground(subtle).
			PaddingLeft(4),
		ToolSuccess: lipgloss.NewStyle().
			Foreground(green),
		ToolError: lipgloss.NewStyle().
			Foreground(red),
		ToolRunning: lipgloss.NewStyle().
			Foreground(warning),
		ToolName: lipgloss.NewStyle().
			Bold(true),

		EditorBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(promptBorder).
			Padding(0, 1),
		EditorPrompt: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude),

		DialogBorder: lipgloss.NewStyle().
			Border(lipgloss.Border{Top: "─"}).
			BorderForeground(permission).
			Padding(0, 1),
		DialogTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(permission),
		DialogHelp: lipgloss.NewStyle().
			Foreground(inactive),

		Subtle:  lipgloss.NewStyle().Foreground(subtle),
		Dim:     lipgloss.NewStyle().Foreground(inactive).Faint(true),
		Bold:    lipgloss.NewStyle().Bold(true),
		Error:   lipgloss.NewStyle().Foreground(red),
		Warning: lipgloss.NewStyle().Foreground(warning),
		HintBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(hintBorderC).
			Padding(0, 1),
		Placeholder: lipgloss.NewStyle().
			Foreground(placeholder).
			Italic(true),

		SpinnerShimmer: lipgloss.NewStyle().Foreground(shimmer),
		SpinnerStalled: lipgloss.NewStyle().Foreground(stalledRed),

		Element: lipgloss.NewStyle().Background(userMsgBg),

		Selected:  lipgloss.NewStyle().Reverse(true),
		Highlight: lipgloss.NewStyle().Bold(true),

		DiffAdded:       lipgloss.NewStyle().Background(diffAddedBg),
		DiffRemoved:     lipgloss.NewStyle().Background(diffRemovedBg),
		DiffAddedDim:    lipgloss.NewStyle().Background(diffAddedDimBg),
		DiffRemovedDim:  lipgloss.NewStyle().Background(diffRemovedDimBg),
		DiffAddedWord:   lipgloss.NewStyle().Foreground(diffAddedWordC),
		DiffRemovedWord: lipgloss.NewStyle().Foreground(diffRemovedWordC),
		ScrollThumb:     lipgloss.Color("#888888"),
		ScrollTrack:     lipgloss.Color("#3A3A3A"),
	}
}
