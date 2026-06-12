package services

import (
	"context"
	"os"
	"sync"
	"strings"
	"time"
)

// TipCategory identifies what kind of tip to show.
type TipCategory string

const (
	TipCategoryUsage    TipCategory = "usage"
	TipCategoryFeature  TipCategory = "feature"
	TipCategoryWorkflow TipCategory = "workflow"
)

// Tip represents a user-facing tip or suggestion.
type Tip struct {
	ID          string      `json:"id"`
	Category    TipCategory `json:"category"`
	Content     string      `json:"content"`
	Priority    int         `json:"priority"`
	ShownCount  int         `json:"shownCount"`
	LastShownAt time.Time   `json:"lastShownAt,omitempty"`
}

// TipRegistry holds all available tips.
//
// Reference: src/services/tips/tipRegistry.ts
type TipRegistry struct {
	tips map[string]*Tip
}

// NewTipRegistry creates a registry with default tips.
func NewTipRegistry() *TipRegistry {
	return &TipRegistry{
		tips: map[string]*Tip{
			"compact": {ID: "compact", Category: TipCategoryUsage, Content: "Use /compact to free up context when conversations get long.", Priority: 1},
			"resume":  {ID: "resume", Category: TipCategoryUsage, Content: "Use /resume to continue a previous conversation.", Priority: 2},
			"plan":    {ID: "plan", Category: TipCategoryWorkflow, Content: "Use plan mode (EnterPlanMode) for complex tasks — explore first, then implement.", Priority: 3},
			"agent":   {ID: "agent", Category: TipCategoryFeature, Content: "Use the Agent tool to delegate subtasks to background workers.", Priority: 4},
			"history": {ID: "history", Category: TipCategoryUsage, Content: "Press Up arrow to browse your command history.", Priority: 5},
		},
	}
}

// GetTip returns a tip by ID.
func (r *TipRegistry) GetTip(id string) *Tip {
	return r.tips[id]
}

// AllTips returns all registered tips.
func (r *TipRegistry) AllTips() []*Tip {
	result := make([]*Tip, 0, len(r.tips))
	for _, t := range r.tips {
		result = append(result, t)
	}
	return result
}

// TipHistory tracks which tips have been shown.
//
// Reference: src/services/tips/tipHistory.ts
type TipHistory struct {
	shown map[string]int
}

// NewTipHistory creates an empty history.
func NewTipHistory() *TipHistory {
	return &TipHistory{shown: make(map[string]int)}
}

// MarkShown records that a tip was shown.
func (h *TipHistory) MarkShown(tipID string) {
	h.shown[tipID]++
}

// TimesShown returns how many times a tip has been shown.
func (h *TipHistory) TimesShown(tipID string) int {
	return h.shown[tipID]
}

// TipScheduler determines which tip to show next.
//
// Reference: src/services/tips/tipScheduler.ts
type TipScheduler struct {
	registry *TipRegistry
	history  *TipHistory
	maxShows int
}

// NewTipScheduler creates a scheduler with default max-shows of 3.
func NewTipScheduler(registry *TipRegistry, history *TipHistory) *TipScheduler {
	return &TipScheduler{registry: registry, history: history, maxShows: 3}
}

// NextTip returns the next tip to show, or nil if none are due.
func (s *TipScheduler) NextTip() *Tip {
	var best *Tip
	for _, tip := range s.registry.AllTips() {
		if s.history.TimesShown(tip.ID) >= s.maxShows {
			continue
		}
		if best == nil || tip.Priority < best.Priority {
			best = tip
		}
	}
	return best
}

// MagicDocsModelFn calls a model for document maintenance.
type MagicDocsModelFn func(ctx context.Context, systemPrompt string, messages []string) (string, error)

// MagicDocsManager maintains markdown documents marked with MAGIC DOC headers.
// Runs periodically to update documents with new learnings from conversation.
//
// Reference: src/services/MagicDocs/magicDocs.ts (~200 lines)
type MagicDocsManager struct {
	modelFn     MagicDocsModelFn
	docPaths    []string
	interval    time.Duration
	cancel      context.CancelFunc
}

const magicDocHeader = "# MAGIC DOC:"

// NewMagicDocsManager creates a manager for auto-maintained documents.
func NewMagicDocsManager(modelFn MagicDocsModelFn, docPaths []string) *MagicDocsManager {
	return &MagicDocsManager{
		modelFn:  modelFn,
		docPaths: docPaths,
		interval: 5 * time.Minute,
	}
}

// IsMagicDoc checks if content starts with a MAGIC DOC header.
func IsMagicDoc(content string) bool {
	return strings.HasPrefix(strings.TrimSpace(content), magicDocHeader)
}

// Start begins periodic document maintenance.
func (m *MagicDocsManager) Start(ctx context.Context) {
	ctx, m.cancel = context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(m.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.updateDocs(ctx)
			}
		}
	}()
}

// Stop halts periodic maintenance.
func (m *MagicDocsManager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *MagicDocsManager) updateDocs(ctx context.Context) {
	if m.modelFn == nil {
		return
	}
	for _, path := range m.docPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		content := string(data)
		if !IsMagicDoc(content) {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		prompt := "Update this MAGIC DOC with any new information from the conversation. " +
			"Keep the existing structure. Only add genuinely new information.\n\n" +
			"Current document:\n" + content
		updated, err := m.modelFn(callCtx, prompt, nil)
		cancel()
		if err != nil || strings.TrimSpace(updated) == "" {
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(updated), magicDocHeader) {
			continue
		}
		os.WriteFile(path, []byte(updated), 0644)
	}
}

// PromptSuggestionModelFn generates prompt suggestions.
type PromptSuggestionModelFn func(ctx context.Context, conversation []string) (string, error)

// PromptSuggester generates next-turn prompt suggestions for the user.
//
// Reference: src/services/PromptSuggestion/promptSuggestion.ts + speculation.ts
type PromptSuggester struct {
	mu                sync.Mutex
	modelFn           PromptSuggestionModelFn
	enabled           bool
	speculativeResult string
}

// NewPromptSuggester creates a prompt suggestion service.
func NewPromptSuggester(modelFn PromptSuggestionModelFn) *PromptSuggester {
	return &PromptSuggester{modelFn: modelFn, enabled: true}
}

// SetEnabled enables or disables prompt suggestions.
func (p *PromptSuggester) SetEnabled(enabled bool) {
	p.enabled = enabled
}

// GenerateSuggestion produces a suggested next prompt.
func (p *PromptSuggester) GenerateSuggestion(ctx context.Context, conversation []string) string {
	if !p.enabled || p.modelFn == nil || len(conversation) == 0 {
		return ""
	}
	result, err := p.modelFn(ctx, conversation)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(result)
}

// Speculation pre-computes the likely next prompt while the user reads the
// response. This reduces perceived latency when suggestions are enabled.
//
// Reference: src/services/PromptSuggestion/speculation.ts

// StartSpeculation begins computing a suggestion in the background.
// Call after the model produces a response. Returns a cancel function.
func (p *PromptSuggester) StartSpeculation(ctx context.Context, conversation []string) context.CancelFunc {
	if !p.enabled || p.modelFn == nil {
		return func() {}
	}

	specCtx, cancel := context.WithCancel(ctx)
	go func() {
		result, err := p.modelFn(specCtx, conversation)
		if err != nil || specCtx.Err() != nil {
			return
		}
		p.mu.Lock()
		p.speculativeResult = strings.TrimSpace(result)
		p.mu.Unlock()
	}()
	return cancel
}

// GetSpeculativeResult returns the pre-computed suggestion if available.
// Clears the result after retrieval (one-shot).
func (p *PromptSuggester) GetSpeculativeResult() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	result := p.speculativeResult
	p.speculativeResult = ""
	return result
}
