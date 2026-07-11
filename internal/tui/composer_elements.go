package tui

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/internal/tui/attachments"
)

const (
	composerElementKindPaste = "paste"
	composerElementKindImage = "image"

	maxComposerPayloadBytes      = 2 * attachments.MaxAttachmentBytes
	maxRichComposerHistory       = 32
	largePastePlaceholderPattern = "[Pasted Content %d chars]"
)

type composerImageLoadedMsg struct {
	name     string
	path     string
	mimeType string
	data     string
	fallback string
	found    bool
	err      error
}

func (a *App) handleComposerPaste(msg tea.KeyMsg) (bool, tea.Cmd) {
	if !msg.Paste || msg.Type != tea.KeyRunes {
		return false, nil
	}

	pasted := strings.ReplaceAll(string(msg.Runes), "\r\n", "\n")
	pasted = strings.ReplaceAll(pasted, "\r", "\n")
	if path, ok := attachments.NormalizePastedImagePath(pasted); ok {
		return true, loadComposerImagePath(path, pasted)
	}
	if !attachments.IsLargePaste(pasted) {
		return true, a.insertPastedComposerText(pasted, msg.Alt)
	}

	if len(pasted) > attachments.MaxAttachmentBytes {
		a.showNotification("Paste is too large (maximum 5 MiB)", NotifyError)
		return true, nil
	}
	if a.composerPayloadBytes()+len(pasted) > maxComposerPayloadBytes {
		a.showNotification("Composer attachments exceed the 10 MiB draft limit", NotifyError)
		return true, nil
	}
	if len(a.composerElements) >= maxThreadComposerElements {
		a.showNotification("Composer attachment limit reached (32)", NotifyError)
		return true, nil
	}

	before := a.captureComposerUndoEntry()
	charCount := utf8.RuneCountInString(pasted)
	placeholder := a.nextLargePastePlaceholder(charCount)
	start := textareaCursorRuneOffset(a.textarea.Value(), a.textarea.Line(), a.textarea.LineInfo().StartColumn+a.textarea.LineInfo().ColumnOffset)
	a.textarea.InsertString(placeholder)
	a.nextComposerElementID++
	a.composerElements = append(a.composerElements, threadComposerElement{
		ID:    fmt.Sprintf("paste-%d", a.nextComposerElementID),
		Kind:  composerElementKindPaste,
		Label: placeholder,
		Value: pasted,
		Start: start,
		End:   start + utf8.RuneCountInString(placeholder),
	})
	a.recordComposerUndo(before)
	a.syncInputModeFromText()
	a.updateLayout()
	a.showToast(fmt.Sprintf("Pasted %d lines (%d chars)", strings.Count(pasted, "\n")+1, charCount))
	return true, nil
}

func (a *App) insertPastedComposerText(pasted string, alt bool) tea.Cmd {
	before := a.captureComposerUndoEntry()
	var cmd tea.Cmd
	a.textarea, cmd = a.textarea.Update(tea.KeyMsg{
		Type:  tea.KeyRunes,
		Runes: []rune(pasted),
		Alt:   alt,
		Paste: true,
	})
	a.reconcileComposerElements(before.Text, a.textarea.Value())
	a.recordComposerUndo(before)
	a.syncInputModeFromText()
	return cmd
}

func loadComposerImagePath(path, fallback string) tea.Cmd {
	return func() tea.Msg {
		attachment, err := attachments.ResolveAttachment(path)
		if err != nil || attachment.Type != "image" {
			return composerImageLoadedMsg{fallback: fallback, err: err}
		}
		return composerImageLoadedMsg{
			name: attachment.Name, path: attachment.Path, mimeType: attachment.MimeType,
			data: attachment.Content, fallback: fallback, found: true,
		}
	}
}

func (a *App) pasteClipboardImage() tea.Cmd {
	return func() tea.Msg {
		result := attachments.CheckClipboardImage()
		if result.Error != nil {
			return composerImageLoadedMsg{err: result.Error}
		}
		if !result.HasImage || len(result.Data) == 0 {
			return composerImageLoadedMsg{}
		}
		if len(result.Data) > attachments.MaxAttachmentBytes {
			return composerImageLoadedMsg{err: fmt.Errorf("clipboard image is too large (maximum 5 MiB)")}
		}
		format := strings.ToLower(result.Format)
		if format == "jpg" {
			format = "jpeg"
		}
		return composerImageLoadedMsg{
			name: fmt.Sprintf("clipboard.%s", format), path: result.Path,
			mimeType: "image/" + format, data: base64.StdEncoding.EncodeToString(result.Data), found: true,
		}
	}
}

func (a *App) handleComposerImageLoaded(msg composerImageLoadedMsg) {
	if !msg.found {
		if msg.fallback != "" {
			a.insertPastedComposerText(msg.fallback, false)
			return
		}
		if msg.err != nil {
			a.showNotification("Unable to paste image: "+msg.err.Error(), NotifyError)
		} else {
			a.showNotification("Clipboard does not contain an image", NotifyWarning)
		}
		return
	}
	if msg.err != nil {
		a.showNotification("Unable to paste image: "+msg.err.Error(), NotifyError)
		return
	}
	if !a.currentModelSupportsImages() {
		a.showNotification("The selected model does not support image input", NotifyWarning)
		return
	}
	if err := a.addComposerImage(msg.name, msg.path, msg.mimeType, msg.data); err != nil {
		a.showNotification(err.Error(), NotifyError)
		return
	}
	a.showToast("Attached image: " + msg.name)
}

func (a *App) addComposerImage(name, path, mimeType, data string) error {
	if data == "" || mimeType == "" {
		return fmt.Errorf("image attachment has no content")
	}
	if name == "" {
		name = filepath.Base(path)
	}
	if len(a.composerElements) >= maxThreadComposerElements {
		return fmt.Errorf("composer attachment limit reached (32)")
	}
	decodedSize := len(data) * 3 / 4
	if decodedSize > attachments.MaxAttachmentBytes {
		return fmt.Errorf("image is too large (maximum 5 MiB)")
	}
	if a.composerPayloadBytes()+decodedSize > maxComposerPayloadBytes {
		return fmt.Errorf("composer attachments exceed the 10 MiB draft limit")
	}
	placeholder := a.nextImagePlaceholder()
	before := a.captureComposerUndoEntry()
	lineInfo := a.textarea.LineInfo()
	start := textareaCursorRuneOffset(
		a.textarea.Value(), a.textarea.Line(), lineInfo.StartColumn+lineInfo.ColumnOffset,
	)
	a.textarea.InsertString(placeholder)
	a.nextComposerElementID++
	a.composerElements = append(a.composerElements, threadComposerElement{
		ID: fmt.Sprintf("image-%d", a.nextComposerElementID), Kind: composerElementKindImage,
		Label: placeholder, Name: name, Value: path, MIMEType: mimeType, Data: data,
		Start: start, End: start + utf8.RuneCountInString(placeholder),
	})
	a.recordComposerUndo(before)
	a.syncInputModeFromText()
	a.updateLayout()
	return nil
}

func (a *App) nextImagePlaceholder() string {
	used := make(map[string]struct{}, len(a.composerElements))
	for _, element := range a.composerElements {
		if element.Kind == composerElementKindImage {
			used[element.Label] = struct{}{}
		}
	}
	for number := 1; ; number++ {
		candidate := fmt.Sprintf("[Image #%d]", number)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

func (a *App) currentModelSupportsImages() bool {
	if a.engine == nil {
		return true
	}
	modelName := a.engine.GetModelName()
	if modelName == "" {
		return true
	}
	for _, entry := range a.engine.GetModelRegistry().All() {
		if strings.EqualFold(entry.ModelID, modelName) {
			return entry.SupportsMedia
		}
	}
	return true
}

func textareaCursorRuneOffset(value string, line, column int) int {
	lines := strings.Split(value, "\n")
	if line < 0 {
		line = 0
	}
	if line >= len(lines) {
		line = len(lines) - 1
	}
	offset := 0
	for i := 0; i < line; i++ {
		offset += utf8.RuneCountInString(lines[i]) + 1
	}
	lineRunes := utf8.RuneCountInString(lines[line])
	if column < 0 {
		column = 0
	}
	if column > lineRunes {
		column = lineRunes
	}
	return offset + column
}

func (a *App) nextLargePastePlaceholder(charCount int) string {
	base := fmt.Sprintf(largePastePlaceholderPattern, charCount)
	used := make(map[string]struct{}, len(a.composerElements))
	for _, element := range a.composerElements {
		if element.Kind == composerElementKindPaste {
			used[element.Label] = struct{}{}
		}
	}
	if _, exists := used[base]; !exists {
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("[Pasted Content %d chars #%d]", charCount, suffix)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

func (a *App) composerPayloadBytes() int {
	total := 0
	for _, element := range a.composerElements {
		switch element.Kind {
		case composerElementKindImage:
			total += len(element.Data) * 3 / 4
		case composerElementKindPaste:
			total += len(element.Value)
		default:
			total += len(element.Data)
		}
	}
	return total
}

func (a *App) reconcileComposerElements(before, after string) {
	if len(a.composerElements) == 0 || before == after {
		return
	}
	oldRunes := []rune(before)
	newRunes := []rune(after)
	prefix := commonRunePrefix(oldRunes, newRunes)
	suffix := commonRuneSuffix(oldRunes[prefix:], newRunes[prefix:])
	oldEditEnd := len(oldRunes) - suffix
	newEditEnd := len(newRunes) - suffix
	delta := newEditEnd - oldEditEnd

	rebased := make([]threadComposerElement, 0, len(a.composerElements))
	for _, element := range a.composerElements {
		if element.Start < 0 || element.End <= element.Start || element.End > len(oldRunes) {
			continue
		}
		switch {
		case element.End <= prefix:
		case element.Start >= oldEditEnd:
			element.Start += delta
			element.End += delta
		default:
			continue
		}
		if composerElementMatches(newRunes, element) {
			rebased = append(rebased, element)
		}
	}
	a.composerElements = rebased
}

func commonRunePrefix(left, right []rune) int {
	limit := min(len(left), len(right))
	for i := 0; i < limit; i++ {
		if left[i] != right[i] {
			return i
		}
	}
	return limit
}

func commonRuneSuffix(left, right []rune) int {
	limit := min(len(left), len(right))
	for i := 0; i < limit; i++ {
		if left[len(left)-1-i] != right[len(right)-1-i] {
			return i
		}
	}
	return limit
}

func composerElementMatches(text []rune, element threadComposerElement) bool {
	return element.Start >= 0 && element.End > element.Start && element.End <= len(text) &&
		string(text[element.Start:element.End]) == element.Label
}

func (a *App) composerSubmissionTexts() (display, expanded string) {
	raw := a.textarea.Value()
	return strings.TrimSpace(raw), strings.TrimSpace(expandComposerElements(raw, a.composerElements))
}

func (a *App) composerDisplayElements() []threadComposerElement {
	_, elements := trimComposerEntry(a.textarea.Value(), a.composerElements)
	return elements
}

func (a *App) composerSubmissionPrompt() (display, prompt string, err error) {
	display, prompt = a.composerSubmissionTexts()
	text := []rune(a.textarea.Value())
	ordered := append([]threadComposerElement(nil), a.composerElements...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Start < ordered[j].Start })
	for _, element := range ordered {
		if !isComposerContextKind(element.Kind) || !composerElementMatches(text, element) {
			continue
		}
		if element.Data == "" {
			return display, prompt, fmt.Errorf("%s is still loading", element.Label)
		}
		encoded, marshalErr := json.Marshal(map[string]string{
			"kind": element.Kind, "name": element.Name, "source": element.Value,
			"mime_type": element.MIMEType, "content": element.Data,
		})
		if marshalErr != nil {
			return display, prompt, fmt.Errorf("encode %s: %w", element.Label, marshalErr)
		}
		prompt += "\n\n<composer_context>\n" + string(encoded) + "\n</composer_context>"
	}
	return display, strings.TrimSpace(prompt), nil
}

func isComposerContextKind(kind string) bool {
	switch kind {
	case composerElementKindFile, composerElementKindSkill, composerElementKindMCPResource:
		return true
	default:
		return false
	}
}

func (a *App) hasComposerContextElements() bool {
	for _, element := range a.composerElements {
		if isComposerContextKind(element.Kind) {
			return true
		}
	}
	return false
}

func (a *App) composerSubmissionImages() []engine.UserImage {
	text := []rune(a.textarea.Value())
	images := make([]engine.UserImage, 0, len(a.composerElements))
	for _, element := range a.composerElements {
		if element.Kind != composerElementKindImage || element.Data == "" || element.MIMEType == "" ||
			!composerElementMatches(text, element) {
			continue
		}
		images = append(images, engine.UserImage{
			Name: element.Name, Path: element.Value,
			MIMEType: element.MIMEType, Base64Data: element.Data,
		})
	}
	return images
}

func expandComposerElements(text string, elements []threadComposerElement) string {
	return expandComposerElementsWith(text, elements, func(element threadComposerElement) (string, bool) {
		if element.Kind == composerElementKindPaste {
			return element.Value, true
		}
		return "", false
	})
}

func expandComposerElementsForPersistence(text string, elements []threadComposerElement) string {
	return expandComposerElementsWith(text, elements, func(element threadComposerElement) (string, bool) {
		switch element.Kind {
		case composerElementKindPaste:
			return element.Value, true
		case composerElementKindImage:
			if element.Value != "" {
				return "[Image file: " + element.Value + "]", true
			}
			return element.Label, true
		case composerElementKindFile:
			return "[File: " + element.Value + "]", true
		case composerElementKindSkill:
			return "[Skill: " + element.Name + "]", true
		case composerElementKindMCPResource:
			return "[MCP resource: " + element.Value + "]", true
		default:
			return "", false
		}
	})
}

func expandComposerElementsWith(
	text string,
	elements []threadComposerElement,
	replacement func(threadComposerElement) (string, bool),
) string {
	if len(elements) == 0 {
		return text
	}
	ordered := append([]threadComposerElement(nil), elements...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Start < ordered[j].Start })
	runes := []rune(text)
	var rebuilt strings.Builder
	cursor := 0
	for _, element := range ordered {
		if element.Start < cursor || !composerElementMatches(runes, element) {
			continue
		}
		value, replace := replacement(element)
		if !replace {
			continue
		}
		rebuilt.WriteString(string(runes[cursor:element.Start]))
		rebuilt.WriteString(value)
		cursor = element.End
	}
	if cursor == 0 {
		return text
	}
	rebuilt.WriteString(string(runes[cursor:]))
	return rebuilt.String()
}

func trimComposerEntry(text string, elements []threadComposerElement) (string, []threadComposerElement) {
	runes := []rune(text)
	start := 0
	for start < len(runes) && unicode.IsSpace(runes[start]) {
		start++
	}
	end := len(runes)
	for end > start && unicode.IsSpace(runes[end-1]) {
		end--
	}
	trimmed := string(runes[start:end])
	trimmedElements := make([]threadComposerElement, 0, len(elements))
	for _, element := range elements {
		if element.Start < start || element.End > end {
			continue
		}
		element.Start -= start
		element.End -= start
		if composerElementMatches([]rune(trimmed), element) {
			trimmedElements = append(trimmedElements, element)
		}
	}
	return trimmed, trimmedElements
}

func (a *App) recordComposerHistory(expanded string) {
	raw, elements := trimComposerEntry(a.textarea.Value(), a.composerElements)
	if raw == "" && strings.TrimSpace(expanded) == "" {
		return
	}
	if raw == "" {
		raw = strings.TrimSpace(expanded)
		elements = nil
	}
	index := len(a.history)
	a.history = append(a.history, raw)
	if len(elements) == 0 {
		return
	}
	if a.richHistoryElements == nil {
		a.richHistoryElements = make(map[int][]threadComposerElement)
	}
	a.richHistoryElements[index] = cloneThreadComposerElements(elements)
	for len(a.richHistoryElements) > maxRichComposerHistory {
		oldest := index
		for candidate := range a.richHistoryElements {
			oldest = min(oldest, candidate)
		}
		if oldest >= 0 && oldest < len(a.history) {
			a.history[oldest] = strings.TrimSpace(expandComposerElementsForPersistence(
				a.history[oldest], a.richHistoryElements[oldest],
			))
		}
		delete(a.richHistoryElements, oldest)
	}
}

func (a *App) restoreComposerHistoryEntry(text string, elements []threadComposerElement) {
	a.textarea.SetValue(text)
	a.textarea.CursorEnd()
	a.composerElements = cloneThreadComposerElements(elements)
}
