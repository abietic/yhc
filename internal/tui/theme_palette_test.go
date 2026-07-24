package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

var supportedThemeNames = []ThemeName{
	ThemeDark,
	ThemeLight,
	ThemeDarkAnsi,
	ThemeLightAnsi,
	ThemeSnowy,
	ThemeAubergine,
}

func TestRevontuliTokenSchemaAllThemes(t *testing.T) {
	for _, name := range supportedThemeNames {
		palette := getPalette(name)
		if palette.auroraSky != palette.permission {
			t.Errorf("%s: auroraSky = %q, want existing permission %q", name, palette.auroraSky, palette.permission)
		}
		wantSelection := palette.userMsgBg
		if wantSelection == "" {
			wantSelection = palette.border
		}
		if palette.selection != wantSelection {
			t.Errorf("%s: selection = %q, want existing surface %q", name, palette.selection, wantSelection)
		}
		if palette.enoBody != palette.clawdBody {
			t.Errorf("%s: enoBody = %q, want existing clawdBody %q", name, palette.enoBody, palette.clawdBody)
		}
		if palette.enoOutline != palette.border {
			t.Errorf("%s: enoOutline = %q, want existing border %q", name, palette.enoOutline, palette.border)
		}

		styles := StylesForTheme(name)
		if got := styles.AuroraSky.GetForeground(); got != lipgloss.TerminalColor(palette.auroraSky) {
			t.Errorf("%s: AuroraSky foreground = %v, want %q", name, got, palette.auroraSky)
		}
		if got := styles.Selection.GetBackground(); got != lipgloss.TerminalColor(palette.selection) {
			t.Errorf("%s: Selection background = %v, want %q", name, got, palette.selection)
		}
		if got := styles.EnoBody.GetForeground(); got != lipgloss.TerminalColor(palette.enoBody) {
			t.Errorf("%s: EnoBody foreground = %v, want %q", name, got, palette.enoBody)
		}
		if got := styles.EnoOutline.GetForeground(); got != lipgloss.TerminalColor(palette.enoOutline) {
			t.Errorf("%s: EnoOutline foreground = %v, want %q", name, got, palette.enoOutline)
		}
	}
}

func TestRevontuliTokenSchemaANSIThemesStayANSI16(t *testing.T) {
	for _, name := range []ThemeName{ThemeDarkAnsi, ThemeLightAnsi} {
		palette := getPalette(name)
		values := map[string]lipgloss.Color{
			"auroraSky":  palette.auroraSky,
			"selection":  palette.selection,
			"enoBody":    palette.enoBody,
			"enoOutline": palette.enoOutline,
		}
		for field, value := range values {
			if value == "" {
				t.Errorf("%s: %s is empty", name, field)
			}
			if strings.HasPrefix(string(value), "#") {
				t.Errorf("%s: %s = %q, want ANSI-16 index", name, field, value)
			}
		}
	}
}
