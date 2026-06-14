package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// SessionMemoryModelFn calls a model for session memory extraction.
type SessionMemoryModelFn func(ctx context.Context, systemPrompt string, messages []string) (string, error)

// SessionMemoryService periodically writes markdown session notes.
// Triggered based on tool call thresholds during the session.
//
// Reference: src/services/SessionMemory/sessionMemory.ts (~200 lines)
type SessionMemoryService struct {
	mu              sync.Mutex
	modelFn         SessionMemoryModelFn
	memoryDir       string
	sessionID       string
	toolCallCount   int
	initThreshold   int
	updateThreshold int
	initialized     bool
	lastContent     string
}

// NewSessionMemoryService creates a session memory service.
func NewSessionMemoryService(modelFn SessionMemoryModelFn, memoryDir, sessionID string) *SessionMemoryService {
	return &SessionMemoryService{
		modelFn:         modelFn,
		memoryDir:       memoryDir,
		sessionID:       sessionID,
		initThreshold:   5,
		updateThreshold: 10,
	}
}

// RecordToolCall increments the tool call count and triggers update if threshold met.
func (s *SessionMemoryService) RecordToolCall(ctx context.Context, messages []string) {
	s.mu.Lock()
	s.toolCallCount++
	count := s.toolCallCount
	initialized := s.initialized
	initTh := s.initThreshold
	updateTh := s.updateThreshold
	s.mu.Unlock()

	if !initialized && count >= initTh {
		s.mu.Lock()
		s.initialized = true
		s.mu.Unlock()
		go s.update(ctx, messages)
	} else if initialized && count%updateTh == 0 {
		go s.update(ctx, messages)
	}
}

func (s *SessionMemoryService) update(ctx context.Context, messages []string) {
	if s.modelFn == nil {
		return
	}

	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	prompt := `Extract key information from this coding session for future reference.
Write a brief markdown summary covering:
- What the user is working on (project/feature/bug)
- Key decisions made
- Current state/progress
- Any important context for resuming later

Keep it concise (5-15 lines). Update previous notes if provided.`

	s.mu.Lock()
	if s.lastContent != "" {
		prompt += "\n\nPrevious notes:\n" + s.lastContent
	}
	s.mu.Unlock()

	result, err := s.modelFn(callCtx, prompt, messages)
	if err != nil || strings.TrimSpace(result) == "" {
		return
	}

	s.mu.Lock()
	s.lastContent = result
	s.mu.Unlock()

	if s.memoryDir != "" {
		_ = os.MkdirAll(s.memoryDir, 0755)
		path := filepath.Join(s.memoryDir, "session-memory-"+s.sessionID+".md")
		_ = os.WriteFile(path, []byte(result), 0644)
	}
}

// GetContent returns the current session memory content.
func (s *SessionMemoryService) GetContent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastContent
}

// ExtractMemoriesModelFn calls a model for durable memory extraction.
type ExtractMemoriesModelFn func(ctx context.Context, prompt string, messages []string) (string, error)

// ExtractMemoriesService extracts durable memories at end of query loop.
// Writes to ~/.claude/projects/<path>/memory/ directory.
//
// Reference: src/services/extractMemories/extractMemories.ts (~200 lines)
type ExtractMemoriesService struct {
	modelFn   ExtractMemoriesModelFn
	memoryDir string
}

// NewExtractMemoriesService creates a memory extraction service.
func NewExtractMemoriesService(modelFn ExtractMemoriesModelFn, memoryDir string) *ExtractMemoriesService {
	return &ExtractMemoriesService{modelFn: modelFn, memoryDir: memoryDir}
}

// Extract runs memory extraction on the conversation.
func (s *ExtractMemoriesService) Extract(ctx context.Context, messages []string) error {
	if s.modelFn == nil || len(messages) < 3 {
		return nil
	}

	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	prompt := `Extract any durable learnings from this coding session that would be useful
for future sessions. Focus on:
- Project-specific patterns or conventions discovered
- User preferences observed
- Important architectural decisions
- Recurring issues or solutions

Return a concise list of key-value learnings. If nothing notable, return empty.`

	result, err := s.modelFn(callCtx, prompt, messages)
	if err != nil || strings.TrimSpace(result) == "" {
		return err
	}

	if s.memoryDir != "" {
		_ = os.MkdirAll(s.memoryDir, 0755)
		path := filepath.Join(s.memoryDir, "auto-"+time.Now().Format("2006-01-02")+".md")
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		defer f.Close() //nolint:errcheck
		_, _ = f.WriteString("\n---\n" + result + "\n")
	}
	return nil
}

// AutoDreamService implements automatic memory consolidation.
// Time-gated: runs only after 24h since last dream, and after 5+ sessions.
//
// Reference: src/services/autoDream/autoDream.ts (~200 lines)
type AutoDreamService struct {
	mu              sync.Mutex
	modelFn         SessionMemoryModelFn
	memoryDir       string
	minHoursSince   int
	minSessions     int
	lastDreamAt     time.Time
	sessionCount    int
}

// NewAutoDreamService creates an auto-dream service.
func NewAutoDreamService(modelFn SessionMemoryModelFn, memoryDir string) *AutoDreamService {
	return &AutoDreamService{
		modelFn:       modelFn,
		memoryDir:     memoryDir,
		minHoursSince: 24,
		minSessions:   5,
	}
}

// RecordSession increments the session count and checks if dream should trigger.
func (s *AutoDreamService) RecordSession() {
	s.mu.Lock()
	s.sessionCount++
	s.mu.Unlock()
}

// ShouldDream returns true if conditions are met for consolidation.
func (s *AutoDreamService) ShouldDream() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionCount < s.minSessions {
		return false
	}
	if !s.lastDreamAt.IsZero() && time.Since(s.lastDreamAt) < time.Duration(s.minHoursSince)*time.Hour {
		return false
	}
	return true
}

// RunDream executes memory consolidation across past sessions.
func (s *AutoDreamService) RunDream(ctx context.Context, pastSessionSummaries []string) error {
	if s.modelFn == nil || !s.ShouldDream() {
		return nil
	}

	callCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	prompt := `Consolidate memories from multiple past sessions into a coherent
summary. Identify patterns, recurring themes, and important context.
Remove duplicates and outdated information.`

	result, err := s.modelFn(callCtx, prompt, pastSessionSummaries)
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.lastDreamAt = time.Now()
	s.sessionCount = 0
	s.mu.Unlock()

	if s.memoryDir != "" && strings.TrimSpace(result) != "" {
		_ = os.MkdirAll(s.memoryDir, 0755)
		path := filepath.Join(s.memoryDir, "consolidated-"+time.Now().Format("2006-01-02")+".md")
		_ = os.WriteFile(path, []byte(result), 0644)
	}
	return nil
}

// BackgroundServices manages the lifecycle of all background services.
// It starts with the engine and stops on engine close.
type BackgroundServices struct {
	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	memory   *SessionMemoryService
	dream    *AutoDreamService
	running  bool
}

// BackgroundServicesConfig holds configuration for background services.
type BackgroundServicesConfig struct {
	ModelFn    SessionMemoryModelFn
	MemoryDir  string
	SessionID  string
}

// NewBackgroundServices creates a new background services manager.
func NewBackgroundServices(cfg BackgroundServicesConfig) *BackgroundServices {
	ctx, cancel := context.WithCancel(context.Background())
	bs := &BackgroundServices{
		ctx:    ctx,
		cancel: cancel,
	}
	if cfg.ModelFn != nil {
		bs.memory = NewSessionMemoryService(cfg.ModelFn, cfg.MemoryDir, cfg.SessionID)
		bs.dream = NewAutoDreamService(cfg.ModelFn, cfg.MemoryDir)
	}
	return bs
}

// Start begins background service operation.
func (bs *BackgroundServices) Start() {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	if bs.running {
		return
	}
	bs.running = true
	if bs.dream != nil {
		bs.dream.RecordSession()
	}
}

// Stop shuts down all background services.
func (bs *BackgroundServices) Stop() {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	if !bs.running {
		return
	}
	bs.running = false
	bs.cancel()
}

// RecordToolCall notifies the session memory service of a tool execution.
func (bs *BackgroundServices) RecordToolCall(messages []string) {
	bs.mu.Lock()
	mem := bs.memory
	running := bs.running
	bs.mu.Unlock()
	if !running || mem == nil {
		return
	}
	mem.RecordToolCall(bs.ctx, messages)
}
