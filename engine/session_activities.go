package engine

import (
	"context"
	"path/filepath"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/services"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func sessionMemoryStore(profile *plugins.RuntimeProfile, dir, id string, shared bool) *compact.MemoryStore {
	retention := memoryRetentionFor(profile)
	if shared {
		return compact.NewMemoryStore(filepath.Join(dir, "memory"), retention.SharedLimit)
	}
	return compact.NewMemoryStore(filepath.Join(dir, id), retention.SessionLimit)
}

func (e *QueryEngine) resetResumedMemoryStore() {
	e.mu.Lock()
	defer e.mu.Unlock()
	cfg := &e.config
	e.memoryStore = sessionMemoryStore(cfg.RuntimeProfile, cfg.TranscriptDir, cfg.SessionID, cfg.EnableLongSessionServices && cfg.AgentID == "" && cfg.ChatModel != nil)
}

func (e *QueryEngine) sessionActivityInputs() plugins.ActivityInputs {
	e.mu.Lock()
	defer e.mu.Unlock()
	cfg := &e.config
	var in plugins.ActivityInputs
	if cfg.ChatModel == nil || cfg.AgentID != "" || e.administrationOnly {
		return in
	}
	if cfg.EnablePromptSuggestions && (cfg.CommandEntrypoint == commands.EntrypointTUI || cfg.CommandEntrypoint == commands.EntrypointAppServer) {
		in.Suggest = e.generatePromptSuggestionProvider
	}
	if cfg.EnableLongSessionServices {
		in.Background = &services.BackgroundServicesConfig{
			ModelFn:   backgroundModelCall(cfg.ChatModel, e.callBackgroundProvider),
			MemoryDir: filepath.Join(cfg.TranscriptDir, cfg.SessionID), TranscriptDir: cfg.TranscriptDir,
			SessionID: cfg.SessionID, MemoryStore: e.memoryStore, Policy: cfg.RuntimeProfile.SchedulingProvider(),
		}
	}
	return in
}

func backgroundModelCall(chatModel model.BaseChatModel, call func(context.Context, model.BaseChatModel, []*schema.Message, ...model.Option) (*schema.Message, error)) services.SessionMemoryModelFn {
	return func(ctx context.Context, systemPrompt string, messages []string) (string, error) {
		modelMessages := []*schema.Message{{Role: schema.System, Content: systemPrompt}}
		for _, message := range messages {
			modelMessages = append(modelMessages, &schema.Message{Role: schema.User, Content: message})
		}
		response, err := call(ctx, chatModel, modelMessages)
		if err != nil || response == nil {
			return "", err
		}
		return response.Content, nil
	}
}
