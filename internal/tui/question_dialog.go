package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/abietic/yhc/tools"
)

// QuestionDialog displays a question picker overlay for AskUserQuestion tool.
// Shows questions with selectable options and an "Other" free-text option.
type QuestionDialog struct {
	visible    bool
	questions  []tools.UserQuestion
	answers    map[string]string
	currentIdx int // current question index
	optionIdx  int // selected option index within current question
	otherText  string
	inOther    bool // whether typing in "Other" text input
	responseCh chan<- PermissionResponse
	answerJSON string // formatted answers for the engine
	styles     Styles
	width      int
	height     int
}

func NewQuestionDialog(styles Styles) *QuestionDialog {
	return &QuestionDialog{
		styles:  styles,
		answers: make(map[string]string),
	}
}

// Show displays the question dialog with parsed questions.
func (d *QuestionDialog) Show(inputJSON string, responseCh chan<- PermissionResponse) {
	d.visible = true
	d.responseCh = responseCh
	d.currentIdx = 0
	d.optionIdx = 0
	d.otherText = ""
	d.inOther = false
	d.answers = make(map[string]string)
	d.answerJSON = ""

	var params struct {
		Questions []tools.UserQuestion `json:"questions"`
	}
	if err := json.Unmarshal([]byte(inputJSON), &params); err == nil {
		d.questions = params.Questions
	}
}

// IsVisible returns whether the dialog is currently shown.
func (d *QuestionDialog) IsVisible() bool {
	return d.visible
}

// AnswerJSON returns the formatted answer input to merge back as UpdatedInput.
func (d *QuestionDialog) AnswerJSON() string {
	return d.answerJSON
}

// HandleKey processes key events.
func (d *QuestionDialog) HandleKey(msg tea.KeyMsg) (bool, tea.Cmd) {
	if len(d.questions) == 0 {
		d.respond(PermissionDeny)
		return true, nil
	}

	if d.inOther {
		return d.handleOtherInput(msg)
	}

	q := d.questions[d.currentIdx]
	numOptions := len(q.Options) + 1 // +1 for "Other"

	switch {
	case key.Matches(msg, key.NewBinding(key.WithKeys("up", "k"))):
		if d.optionIdx > 0 {
			d.optionIdx--
		}
	case key.Matches(msg, key.NewBinding(key.WithKeys("down", "j"))):
		if d.optionIdx < numOptions-1 {
			d.optionIdx++
		}
	case key.Matches(msg, key.NewBinding(key.WithKeys("enter"))):
		if d.optionIdx < len(q.Options) {
			// Selected a predefined option
			d.answers[q.Question] = q.Options[d.optionIdx].Label
			return d.advanceQuestion()
		}
		// Selected "Other"
		d.inOther = true
		d.otherText = ""
	case key.Matches(msg, key.NewBinding(key.WithKeys("esc"))):
		d.respond(PermissionDeny)
		return true, nil
	}
	return false, nil
}

func (d *QuestionDialog) handleOtherInput(msg tea.KeyMsg) (bool, tea.Cmd) {
	switch {
	case key.Matches(msg, key.NewBinding(key.WithKeys("enter"))):
		if d.otherText != "" {
			d.answers[d.questions[d.currentIdx].Question] = d.otherText
			d.inOther = false
			return d.advanceQuestion()
		}
	case key.Matches(msg, key.NewBinding(key.WithKeys("esc"))):
		d.inOther = false
		return false, nil
	case key.Matches(msg, key.NewBinding(key.WithKeys("backspace"))):
		if len(d.otherText) > 0 {
			d.otherText = d.otherText[:len(d.otherText)-1]
		}
	default:
		if len(msg.String()) == 1 {
			d.otherText += msg.String()
		} else if msg.String() == " " {
			d.otherText += " "
		}
	}
	return false, nil
}

func (d *QuestionDialog) advanceQuestion() (bool, tea.Cmd) {
	if d.currentIdx < len(d.questions)-1 {
		d.currentIdx++
		d.optionIdx = 0
		d.otherText = ""
		d.inOther = false
		return false, nil
	}
	// All questions answered — submit
	d.buildAnswerJSON()
	d.respond(PermissionAllow)
	return true, nil
}

func (d *QuestionDialog) buildAnswerJSON() {
	result := make(map[string]any)
	result["questions"] = d.questions
	result["answers"] = d.answers
	if data, err := json.Marshal(result); err == nil {
		d.answerJSON = string(data)
	}
}

func (d *QuestionDialog) respond(resp PermissionResponse) {
	if d.responseCh != nil {
		d.responseCh <- resp
		d.responseCh = nil
	}
	d.visible = false
}

// ForceClose denies and closes the dialog.
func (d *QuestionDialog) ForceClose() {
	d.respond(PermissionDeny)
}

// Overlay renders the question dialog over the base view.
func (d *QuestionDialog) Overlay(base string, width, height int) string {
	d.width = width
	d.height = height

	if len(d.questions) == 0 {
		return base
	}

	dialogWidth := width - 4
	if dialogWidth > 80 {
		dialogWidth = 80
	}
	dialogHeight := height - 4
	if dialogHeight > 30 {
		dialogHeight = 30
	}

	contentWidth := dialogWidth - 4
	q := d.questions[d.currentIdx]

	// Title with question counter
	title := fmt.Sprintf("  Question %d/%d", d.currentIdx+1, len(d.questions))
	titleRendered := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("75")).
		Render(title)

	// Header badge
	var header string
	if q.Header != "" {
		header = lipgloss.NewStyle().
			Foreground(lipgloss.Color("243")).
			Render("  [" + q.Header + "]")
	}

	// Question text (word-wrapped)
	questionLines := strings.Split(wrapText(q.Question, contentWidth), "\n")

	// Options
	var optLines []string
	for i, opt := range q.Options {
		cursor := "  "
		style := lipgloss.NewStyle()
		if i == d.optionIdx && !d.inOther {
			cursor = "> "
			style = style.Bold(true).Foreground(lipgloss.Color("86"))
		}
		label := style.Render(opt.Label)
		optLines = append(optLines, cursor+label)
		if opt.Description != "" {
			desc := lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Render("    " + opt.Description)
			optLines = append(optLines, desc)
		}
	}

	// "Other" option
	otherCursor := "  "
	otherStyle := lipgloss.NewStyle()
	if d.optionIdx == len(q.Options) && !d.inOther {
		otherCursor = "> "
		otherStyle = otherStyle.Bold(true).Foreground(lipgloss.Color("86"))
	}
	optLines = append(optLines, otherCursor+otherStyle.Render("Other (type custom answer)"))

	// Other text input (if active)
	if d.inOther {
		inputStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("228"))
		optLines = append(optLines, "")
		optLines = append(optLines, "    "+inputStyle.Render(d.otherText+"_"))
	}

	// Build content
	var content strings.Builder
	content.WriteString(titleRendered + "\n")
	if header != "" {
		content.WriteString(header + "\n")
	}
	content.WriteString(strings.Repeat("─", contentWidth) + "\n")
	content.WriteString("\n")
	for _, line := range questionLines {
		content.WriteString("  " + line + "\n")
	}
	content.WriteString("\n")
	for _, line := range optLines {
		content.WriteString(line + "\n")
	}

	// Footer
	footerStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	content.WriteString("\n")
	content.WriteString(footerStyle.Render("  ↑↓ navigate • enter select • esc cancel"))

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("75")).
		Padding(1, 2).
		Width(dialogWidth).
		MaxHeight(dialogHeight).
		Render(content.String())

	return placeOverlay(base, box, width, height)
}
