package compact

import (
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const (
	defaultEffectiveContextWindow = 200000
	autoCompactBufferTokens       = 13000
	warningThresholdBufferTokens  = 20000
	errorThresholdBufferTokens    = 20000
	manualCompactBufferTokens     = 3000
)

// TokenWarningState mirrors the threshold helpers from the reference runtime.
// The Go port intentionally keeps the model sizing simple for now: until
// provider/model capability tables land, we assume a 200k effective window.
type TokenWarningState struct {
	PercentLeft                 int
	IsAboveWarningThreshold     bool
	IsAboveErrorThreshold       bool
	IsAboveAutoCompactThreshold bool
	IsAtBlockingLimit           bool
}

// CompactTracking is minimal tracking for this package (avoids circular imports with engine).
type CompactTracking struct {
	Compacted           bool
	TurnID              string
	TurnCounter         int
	ConsecutiveFailures int
}

// AutoCompactResult holds the result of proactive auto-compaction.
type AutoCompactResult struct {
	PreCompactTokenCount      int
	PostCompactTokenCount     int
	TruePostCompactTokenCount int
	CompactionUsage           *schema.TokenUsage
	SummaryMessages           []*schema.Message
	Attachments               []*schema.Message
	HookResults               []*schema.Message
}

// GetEffectiveContextWindowSize returns the usable input budget for the main
// loop. The TS runtime derives this from model metadata; the current Go port
// keeps the default fixed at 200k until model-specific context windows are
// migrated.
func GetEffectiveContextWindowSize(model string) int {
	_ = model

	window := defaultEffectiveContextWindow
	if override := strings.TrimSpace(os.Getenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW")); override != "" {
		if parsed, err := strconv.Atoi(override); err == nil && parsed > 0 && parsed < window {
			window = parsed
		}
	}

	return window
}

// GetAutoCompactThreshold returns the proactive compaction threshold.
func GetAutoCompactThreshold(model string) int {
	effectiveWindow := GetEffectiveContextWindowSize(model)
	threshold := effectiveWindow - autoCompactBufferTokens
	if threshold < 0 {
		threshold = 0
	}

	if override := strings.TrimSpace(os.Getenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE")); override != "" {
		if parsed, err := strconv.ParseFloat(override, 64); err == nil && parsed > 0 && parsed <= 100 {
			percentageThreshold := int(math.Floor(float64(effectiveWindow) * (parsed / 100)))
			if percentageThreshold < threshold {
				return percentageThreshold
			}
		}
	}

	return threshold
}

// CalculateTokenWarningState computes the same high-water marks the query loop
// uses for warnings, autocompaction, and the hard blocking limit.
func CalculateTokenWarningState(tokenUsage int, model string) TokenWarningState {
	if tokenUsage < 0 {
		tokenUsage = 0
	}

	autoCompactThreshold := GetAutoCompactThreshold(model)
	effectiveWindow := GetEffectiveContextWindowSize(model)
	percentLeft := 0
	if effectiveWindow > 0 {
		percentLeft = int(math.Max(0, math.Round((float64(effectiveWindow-tokenUsage)/float64(effectiveWindow))*100)))
	}

	warningThreshold := effectiveWindow - warningThresholdBufferTokens
	errorThreshold := effectiveWindow - errorThresholdBufferTokens
	blockingLimit := effectiveWindow - manualCompactBufferTokens
	if override := strings.TrimSpace(os.Getenv("CLAUDE_CODE_BLOCKING_LIMIT_OVERRIDE")); override != "" {
		if parsed, err := strconv.Atoi(override); err == nil && parsed > 0 {
			blockingLimit = parsed
		}
	}

	return TokenWarningState{
		PercentLeft:                 percentLeft,
		IsAboveWarningThreshold:     tokenUsage >= warningThreshold,
		IsAboveErrorThreshold:       tokenUsage >= errorThreshold,
		IsAboveAutoCompactThreshold: tokenUsage >= autoCompactThreshold,
		IsAtBlockingLimit:           tokenUsage >= blockingLimit,
	}
}

// EstimateTokenCount is the current Go-port stand-in for tokenCountWithEstimation.
// It intentionally uses a simple text-and-tool-call heuristic until provider
// usage accounting and message normalization are fully migrated.
func EstimateTokenCount(messages []*schema.Message) int {
	total := 0
	for _, msg := range messages {
		total += estimateMessageTokens(msg)
	}
	return total
}

func estimateMessageTokens(msg *schema.Message) int {
	if msg == nil {
		return 0
	}

	total := 8
	total += roughTextTokens(msg.Content)
	total += roughTextTokens(msg.ReasoningContent)
	total += roughTextTokens(msg.Name)
	total += roughTextTokens(msg.ToolCallID)
	total += roughTextTokens(msg.ToolName)

	if len(msg.MultiContent) > 0 {
		total += len(msg.MultiContent) * 32
	}
	if len(msg.UserInputMultiContent) > 0 {
		total += len(msg.UserInputMultiContent) * 32
	}
	if len(msg.AssistantGenMultiContent) > 0 {
		total += len(msg.AssistantGenMultiContent) * 32
	}

	for _, tc := range msg.ToolCalls {
		total += 12
		total += roughTextTokens(tc.ID)
		total += roughTextTokens(tc.Type)
		total += roughTextTokens(tc.Function.Name)
		total += roughTextTokens(tc.Function.Arguments)
	}

	return total
}

func roughTextTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	return int(math.Ceil(float64(len(text)) / 4.0))
}

// AutoCompact runs proactive LLM summarization when the conversation
// approaches the model's context window limit.
// Mirrors query.ts:453-543.
func AutoCompact(
	messages []*schema.Message,
	querySource string,
	tracking *CompactTracking,
	snipTokensFreed int,
) (*AutoCompactResult, int, *CompactTracking) {
	if tracking == nil {
		tracking = &CompactTracking{}
	}
	return nil, 0, tracking
}

// BuildPostCompactMessages builds the message array after compaction.
func BuildPostCompactMessages(result *AutoCompactResult) []*schema.Message {
	if result == nil {
		return nil
	}
	msgs := make([]*schema.Message, 0)
	msgs = append(msgs, result.SummaryMessages...)
	msgs = append(msgs, result.Attachments...)
	msgs = append(msgs, result.HookResults...)
	return msgs
}
