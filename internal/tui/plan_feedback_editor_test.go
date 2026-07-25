package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/cursor"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/internal/tui/keybindings"
	"github.com/abietic/yhc/internal/tui/terminalcap"
)

func TestP202FeedbackEditorSupportsComposerEditingContract(t *testing.T) {
	dialog, responseCh := p201PlanDialog(
		t,
		permission.ModeDefault,
		48,
	)
	enterP202Feedback(t, dialog)

	typeP202Feedback(dialog, "alpha 世界 e\u0301 👩‍💻")
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	typeP202Feedback(dialog, "second word")
	if got, want := dialog.Feedback(),
		"alpha 世界 e\u0301 👩‍💻\nsecond word"; got != want {
		t.Fatalf("multiline feedback = %q, want %q", got, want)
	}

	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyHome})
	typeP202Feedback(dialog, ">")
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEnd})
	dialog.HandleKey(tea.KeyMsg{
		Type:  tea.KeyRunes,
		Runes: []rune{'b'},
		Alt:   true,
	})
	typeP202Feedback(dialog, "X")
	if !strings.HasSuffix(dialog.Feedback(), "\n>second Xword") {
		t.Fatalf("word movement feedback = %q", dialog.Feedback())
	}

	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlZ})
	if !strings.HasSuffix(dialog.Feedback(), "\n>second word") {
		t.Fatalf("undo feedback = %q", dialog.Feedback())
	}
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyHome})
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyDelete})
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEnd})
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyBackspace})
	if !strings.HasSuffix(dialog.Feedback(), "\nsecond wor") {
		t.Fatalf("delete/backspace feedback = %q", dialog.Feedback())
	}
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlZ})
	if !strings.HasSuffix(dialog.Feedback(), "\nsecond word") {
		t.Fatalf("delete undo feedback = %q", dialog.Feedback())
	}

	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyLeft})
	cursorOffset := dialog.feedbackCursorOffset()
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if dialog.focus != planFocusActions ||
		dialog.Feedback() == "" ||
		dialog.feedbackCursorOffset() != cursorOffset {
		t.Fatalf(
			"Esc state = focus:%s feedback:%q cursor:%d, want cursor:%d",
			dialog.focus,
			dialog.Feedback(),
			dialog.feedbackCursorOffset(),
			cursorOffset,
		)
	}
	enterP202Feedback(t, dialog)
	if dialog.feedbackCursorOffset() != cursorOffset {
		t.Fatalf(
			"re-enter cursor = %d, want %d",
			dialog.feedbackCursorOffset(),
			cursorOffset,
		)
	}

	done, _ := dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if !done || dialog.IsVisible() {
		t.Fatalf("submit done=%v visible=%v", done, dialog.IsVisible())
	}
	select {
	case response := <-responseCh:
		if response != PermissionDeny {
			t.Fatalf("response = %v, want deny/Revise projection", response)
		}
	default:
		t.Fatal("feedback response missing")
	}
}

func TestP202FeedbackUsesConfiguredSubmitNewlineAndUndoKeys(t *testing.T) {
	resolver := keybindings.NewResolver()
	resolver.SetBindings([]keybindings.Block{{
		Context: keybindings.ContextChat,
		Bindings: map[string]keybindings.Action{
			"alt+s":  keybindings.ActionChatSubmit,
			"alt+n":  keybindings.ActionChatNewline,
			"ctrl+u": keybindings.ActionChatUndo,
		},
	}})
	dialog, _ := p202PlanDialog(
		t,
		resolver,
		false,
		permission.ModeDefault,
		48,
	)
	enterP202Feedback(t, dialog)

	typeP202Feedback(dialog, "first")
	dialog.HandleKey(tea.KeyMsg{
		Type:  tea.KeyRunes,
		Runes: []rune{'n'},
		Alt:   true,
	})
	typeP202Feedback(dialog, "second")
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlU})
	if got := dialog.Feedback(); got != "first\n" {
		t.Fatalf("configured undo feedback = %q", got)
	}
	typeP202Feedback(dialog, "second")

	rendered := xansi.Strip(dialog.Overlay("", 80, 24))
	for _, hint := range []string{
		"alt+s send",
		"alt+n newline",
		"ctrl+u undo",
		"esc actions",
	} {
		if !strings.Contains(rendered, hint) {
			t.Fatalf("configured hint %q missing:\n%s", hint, rendered)
		}
	}
	if strings.Contains(rendered, "enter send") {
		t.Fatalf("stale default submit hint rendered:\n%s", rendered)
	}

	done, _ := dialog.HandleKey(tea.KeyMsg{
		Type:  tea.KeyRunes,
		Runes: []rune{'s'},
		Alt:   true,
	})
	if !done || dialog.Feedback() != "first\nsecond" {
		t.Fatalf("configured submit done=%v feedback=%q", done, dialog.Feedback())
	}
}

func TestP202PointerFocusChangeClearsPendingFeedbackChord(t *testing.T) {
	resolver := keybindings.NewResolver()
	resolver.SetBindings([]keybindings.Block{{
		Context: keybindings.ContextChat,
		Bindings: map[string]keybindings.Action{
			"ctrl+x ctrl+s": keybindings.ActionChatSubmit,
		},
	}})
	dialog, _ := p202PlanDialog(
		t,
		resolver,
		false,
		permission.ModeDefault,
		32,
	)
	enterP202Feedback(t, dialog)
	dialog.Overlay("", 80, 24)

	done, _ := dialog.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlX})
	if done {
		t.Fatal("pending chord unexpectedly settled feedback")
	}
	action := dialog.geometry.actions[0]
	dialog.HandleMouse(tea.MouseMsg{
		X:      action.X,
		Y:      action.Y,
		Button: tea.MouseButtonLeft,
		Action: tea.MouseActionPress,
	})
	if dialog.focus != planFocusActions {
		t.Fatalf("pointer focus = %s, want Actions", dialog.focus)
	}
	if got := resolver.ResolveEvent(
		tea.KeyMsg{Type: tea.KeyCtrlS},
		keybindings.ContextChat,
	); got.Kind != keybindings.ResolutionNone {
		t.Fatalf("post-pointer chord resolution = %#v", got)
	}
}

func TestP202EmptyFeedbackReturnsToActionsWithoutSettling(t *testing.T) {
	dialog, responseCh := p201PlanDialog(
		t,
		permission.ModeDefault,
		16,
	)
	enterP202Feedback(t, dialog)
	typeP202Feedback(dialog, " \n")

	done, _ := dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if done || dialog.focus != planFocusActions || !dialog.IsVisible() {
		t.Fatalf(
			"empty submit = done:%v focus:%s visible:%v",
			done,
			dialog.focus,
			dialog.IsVisible(),
		)
	}
	select {
	case response := <-responseCh:
		t.Fatalf("empty feedback settled response %v", response)
	default:
	}
}

func TestP202FeedbackThemeResizeAndReloadPreserveState(t *testing.T) {
	dialog, _ := p201PlanDialog(
		t,
		permission.ModeDefault,
		72,
	)
	enterP202Feedback(t, dialog)
	typeP202Feedback(dialog, "保留 e\u0301 👩‍💻\nrollback detail")
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyLeft})
	dialog.Overlay("", 80, 24)
	dialog.viewport.offset = min(2, dialog.viewport.maxOffset())

	wantText := dialog.Feedback()
	wantCursor := dialog.feedbackCursorOffset()
	wantOffset := dialog.viewport.offset
	wantUndo := len(dialog.feedbackUndo)
	dialog.SetStyles(StylesForTheme(ThemeDaybreak))
	dialog.Overlay("", 132, 30)
	if dialog.Feedback() != wantText ||
		dialog.feedbackCursorOffset() != wantCursor ||
		len(dialog.feedbackUndo) != wantUndo ||
		dialog.viewport.offset != wantOffset {
		t.Fatalf(
			"theme/resize state = text:%q cursor:%d undo:%d offset:%d",
			dialog.Feedback(),
			dialog.feedbackCursorOffset(),
			len(dialog.feedbackUndo),
			dialog.viewport.offset,
		)
	}

	if err := os.WriteFile(
		dialog.planPath,
		[]byte("# Changed plan\n\nExternal editor simulation"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	dialog.ReloadPlan()
	if dialog.Feedback() != wantText ||
		dialog.feedbackCursorOffset() != wantCursor ||
		len(dialog.feedbackUndo) != wantUndo ||
		dialog.viewport.offset != wantOffset {
		t.Fatalf(
			"reload state = text:%q cursor:%d undo:%d offset:%d",
			dialog.Feedback(),
			dialog.feedbackCursorOffset(),
			len(dialog.feedbackUndo),
			dialog.viewport.offset,
		)
	}
}

func TestP202FeedbackPresentationAcrossThemesAndAccessibilityModes(
	t *testing.T,
) {
	previous := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })

	for _, theme := range supportedThemeNames {
		t.Run(string(theme), func(t *testing.T) {
			lipgloss.SetColorProfile(termenv.TrueColor)
			dialog, _ := p202PlanDialog(
				t,
				keybindings.NewResolver(),
				true,
				permission.ModeDefault,
				24,
			)
			dialog.SetStyles(StylesForTheme(theme))
			enterP202Feedback(t, dialog)
			typeP202Feedback(dialog, "宽度 e\u0301 👩‍💻")
			if dialog.feedbackEditor.Cursor.Mode() != cursor.CursorStatic {
				t.Fatal("reduced motion feedback cursor is not static")
			}
			for _, viewport := range []struct {
				width, height int
			}{
				{40, 12},
				{80, 24},
				{132, 30},
				{80, 40},
			} {
				rendered := dialog.Overlay(
					"",
					viewport.width,
					viewport.height,
				)
				lines := strings.Split(rendered, "\n")
				if len(lines) != viewport.height {
					t.Fatalf(
						"%dx%d lines=%d",
						viewport.width,
						viewport.height,
						len(lines),
					)
				}
				for index, line := range lines {
					if width := xansi.StringWidth(line); width > viewport.width {
						t.Fatalf(
							"%dx%d line %d width=%d: %q",
							viewport.width,
							viewport.height,
							index,
							width,
							xansi.Strip(line),
						)
					}
				}
				if dialog.geometry.feedback.Height == 0 {
					t.Fatalf(
						"%dx%d feedback geometry missing",
						viewport.width,
						viewport.height,
					)
				}
			}
		})
	}

	lipgloss.SetColorProfile(termenv.Ascii)
	dialog, _ := p202PlanDialog(
		t,
		keybindings.NewResolver(),
		true,
		permission.ModeDefault,
		24,
	)
	enterP202Feedback(t, dialog)
	typeP202Feedback(dialog, "no color feedback")
	rendered := xansi.Strip(dialog.Overlay("", 80, 24))
	if strings.Contains(rendered, "\x1b[") ||
		!strings.Contains(rendered, "no color feedback") {
		t.Fatalf("no-color feedback projection = %q", rendered)
	}

	caps := terminalcap.Capabilities{Color: terminalcap.ColorNone}
	app := New(Config{Resumed: true, TerminalCaps: &caps})
	app.width = 80
	app.height = 24
	app.updateLayout()
	app.planDialog = dialog
	app.pushDialog(StatePlanApproval)
	frame := app.View()
	if strings.Contains(frame, "\x1b[") ||
		!strings.Contains(frame, "no color feedback") {
		t.Fatalf("no-color final frame = %q", frame)
	}
}

func enterP202Feedback(t *testing.T, dialog *PlanDialog) {
	t.Helper()
	dialog.focus = planFocusActions
	dialog.selectedIdx = len(dialog.options) - 1
	done, _ := dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if done || dialog.focus != planFocusFeedback {
		t.Fatalf("enter Feedback done=%v focus=%s", done, dialog.focus)
	}
}

func typeP202Feedback(dialog *PlanDialog, value string) {
	dialog.HandleKey(tea.KeyMsg{
		Type:  tea.KeyRunes,
		Runes: []rune(value),
	})
}

func p202PlanDialog(
	t *testing.T,
	resolver *keybindings.Resolver,
	reducedMotion bool,
	returnMode permission.Mode,
	stepCount int,
) (*PlanDialog, chan PermissionResponse) {
	t.Helper()
	dialog, responseCh := p201PlanDialog(t, returnMode, stepCount)
	replacement := newPlanDialog(
		dialog.styles,
		resolver,
		reducedMotion,
	)
	replacement.Show(
		"main",
		"session",
		"agent",
		nil,
		responseCh,
	)
	replacement.plan = dialog.plan
	replacement.planPath = dialog.planPath
	replacement.reviewedPlanDigest = dialog.reviewedPlanDigest
	replacement.options = dialog.options
	return replacement, responseCh
}
