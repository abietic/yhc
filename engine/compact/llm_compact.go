package compact

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/execution"
)

const (
	// CompactMaxOutputTokens limits the summarization response.
	CompactMaxOutputTokens = 8192

	// PromptTooLongErrorPrefix is the prefix returned by the API when
	// the input exceeds the model's context window.
	PromptTooLongErrorPrefix = "prompt is too long"
)

// LLMCompactOptions configures the LLM-driven compaction call.
type LLMCompactOptions struct {
	// ChatModel is the model to use for summarization.
	ChatModel model.BaseChatModel
	// ModelName identifies the model for routing purposes.
	ModelName string
	// CustomInstructions are user-supplied summarization directives.
	CustomInstructions string
	// SuppressFollowUpQuestions tells the post-compact summary to instruct
	// the model to continue without asking questions.
	SuppressFollowUpQuestions bool
	// TranscriptPath is included in the summary for reference.
	TranscriptPath string
	// IsAutoCompact distinguishes auto from manual compaction.
	IsAutoCompact bool
}

// LLMCompactResult is the output of an LLM-driven compaction.
type LLMCompactResult struct {
	// Summary is the formatted summary text (analysis stripped).
	Summary string
	// RawSummary is the unprocessed model output.
	RawSummary string
}

// RunLLMCompact performs LLM-driven conversation compaction.
// It sends the conversation history to a model with the compact prompt,
// strips images first, and handles PTL retries.
// Mirrors reference compact/compact.ts compactConversation (the summarization part).
func RunLLMCompact(ctx context.Context, messages []*schema.Message, opts LLMCompactOptions) (*LLMCompactResult, error) {
	if len(messages) == 0 {
		return nil, errors.New("not enough messages to compact")
	}
	if opts.ChatModel == nil {
		return nil, errors.New("chat model is required for LLM compaction")
	}

	// Get messages after the last compact boundary (don't re-summarize old summaries)
	messagesToSummarize := GetMessagesAfterCompactBoundary(messages)

	// Strip images and prepare for summarization
	stripped := StripImagesFromMessages(messagesToSummarize)

	// Build the compact prompt
	compactPrompt := GetCompactPrompt(opts.CustomInstructions)

	// PTL retry loop
	var rawSummary string
	var ptlAttempts int

	for {
		summary, err := callCompactModel(ctx, opts.ChatModel, stripped, compactPrompt, opts.ModelName)
		if err != nil {
			return nil, fmt.Errorf("compact summarization failed: %w", err)
		}

		rawSummary = summary

		// Check if the response indicates prompt-too-long
		if !strings.HasPrefix(strings.ToLower(summary), PromptTooLongErrorPrefix) {
			break
		}

		// PTL retry: truncate oldest groups and retry
		ptlAttempts++
		if ptlAttempts > MaxPTLRetries {
			return nil, errors.New("conversation too long - compaction request itself exceeds model context window after retries")
		}

		// Estimate how much to drop (use 20% fallback since we don't parse the gap from error)
		truncated := TruncateHeadForPTLRetry(stripped, 0)
		if truncated == nil {
			return nil, errors.New("conversation too long - cannot truncate further for compaction")
		}
		stripped = truncated
	}

	if strings.TrimSpace(rawSummary) == "" {
		return nil, errors.New("compact summarization returned empty response")
	}

	return &LLMCompactResult{
		Summary:    FormatCompactSummary(rawSummary),
		RawSummary: rawSummary,
	}, nil
}

// callCompactModel performs the actual model call for summarization.
func callCompactModel(ctx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, compactPrompt string, modelName string) (string, error) {
	// Build the messages to send: conversation + compact prompt as last user message
	apiMessages := make([]*schema.Message, 0, len(messages)+1)
	apiMessages = append(apiMessages, messages...)
	apiMessages = append(apiMessages, &schema.Message{
		Role:    schema.User,
		Content: compactPrompt,
	})

	maxTokens := CompactMaxOutputTokens
	result, err := execution.SideQueryWithRetry(ctx, chatModel, execution.SideQueryOptions{
		SystemPrompt:    "You are a helpful AI assistant tasked with summarizing conversations.",
		Messages:        apiMessages,
		MaxOutputTokens: &maxTokens,
		QuerySource:     "compact",
		Model:           modelName,
	}, nil)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(result.Content), nil
}

// BuildLLMAutoCompact constructs the full AutoCompactResult using LLM summarization.
// This replaces buildDeterministicAutoCompact when a ChatModel is available.
func BuildLLMAutoCompact(ctx context.Context, messages []*schema.Message, preCompactTokens int, opts LLMCompactOptions) (*AutoCompactResult, error) {
	llmResult, err := RunLLMCompact(ctx, messages, opts)
	if err != nil {
		return nil, err
	}

	preserved := buildAutoCompactPreservedTail(messages)

	// Build the summary user message (mirrors reference getCompactUserSummaryMessage)
	summaryText := GetCompactUserSummaryMessage(llmResult.Summary, opts.SuppressFollowUpQuestions, opts.TranscriptPath)

	boundary := &schema.Message{
		Role:    schema.System,
		Content: "",
		Extra: map[string]any{
			"subtype": "compact_boundary",
			"trigger": "auto_compact",
		},
	}
	summaryMsg := &schema.Message{
		Role:    schema.User,
		Content: summaryText,
		Extra: map[string]any{
			"subtype": "compact_summary",
			"trigger": "auto_compact",
		},
	}

	postMessages := make([]*schema.Message, 0, 2+len(preserved))
	postMessages = append(postMessages, boundary, summaryMsg)
	postMessages = append(postMessages, preserved...)
	postCompactTokens := EstimateTokenCount(postMessages)

	return &AutoCompactResult{
		PreCompactTokenCount:      preCompactTokens,
		PostCompactTokenCount:     postCompactTokens,
		TruePostCompactTokenCount: postCompactTokens,
		BoundaryMarker:            boundary,
		SummaryMessages:           []*schema.Message{summaryMsg},
		MessagesToKeep:            preserved,
		Attachments:               nil,
		HookResults:               nil,
	}, nil
}
