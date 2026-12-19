package tui

import (
	"strings"
	"testing"

	"github.com/abietic/yhc/internal/tui/terminalcap"
)

func TestVisualHierarchyKeepsBrandAndSecondarySurfacesDistinct(t *testing.T) {
	for _, theme := range supportedThemeNames {
		t.Run(string(theme), func(t *testing.T) {
			app := newTestApp(80, 24)
			app.styles = StylesForTheme(theme)

			app.terminalCaps.Color = terminalcap.ColorTrueColor
			header := app.renderHeader()
			if !strings.Contains(header, renderWelcomeWordmark(app.styles, true)) {
				t.Fatalf("header omitted brand treatment: %q", header)
			}
			if !strings.Contains(header, app.styles.AuroraSky.Render(app.activeThreadDisplayLabel())) {
				t.Fatalf("header omitted readable thread treatment: %q", header)
			}
			status := app.renderStatus()
			if !strings.Contains(status, app.styles.AuroraSky.Render(app.activeThreadDisplayLabel())) {
				t.Fatalf("status omitted readable secondary treatment: %q", status)
			}

			app.welcomeTip = "Use /help to explore commands."
			welcome := app.renderWelcome()
			if !strings.Contains(welcome, app.styles.AuroraSky.Render("Tip:")) {
				t.Fatalf("welcome tip omitted sky accent: %q", welcome)
			}
			if !strings.Contains(welcome, app.styles.Dim.Faint(false).Render(app.welcomeTip)) {
				t.Fatalf("welcome tip omitted readable supporting text: %q", welcome)
			}
		})
	}
}
