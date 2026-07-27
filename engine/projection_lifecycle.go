package engine

import (
	"bytes"
	"encoding/json"
	"errors"
)

// CanonicalProjectionVersion is the only accepted envelope version for the
// engine-internal canonical projection lifecycle (P23.1). The envelope is
// additive and transport-neutral: no current producer populates it and no
// consumer reads it.
const CanonicalProjectionVersion = 1

// CanonicalProjectionKind is the closed union of lifecycle kinds carried by a
// CanonicalProjectionEvent.
type CanonicalProjectionKind string

const (
	// CanonicalProjectionAssistantDelta carries exact assistant text bytes
	// under a stable logical message identity.
	CanonicalProjectionAssistantDelta CanonicalProjectionKind = "assistant_delta"
	// CanonicalProjectionToolStart begins one engine tool invocation. It may
	// include effective input only when that input has already settled.
	CanonicalProjectionToolStart CanonicalProjectionKind = "tool_start"
	// CanonicalProjectionToolInput supplies the complete effective input after
	// hooks, permission rewrites, and policy normalization have settled.
	CanonicalProjectionToolInput CanonicalProjectionKind = "tool_input"
	// CanonicalProjectionToolProgress replaces the rendered content snapshot
	// of a running tool invocation.
	CanonicalProjectionToolProgress CanonicalProjectionKind = "tool_progress"
	// CanonicalProjectionToolTerminal settles one tool invocation exactly once
	// with a completed or failed outcome.
	CanonicalProjectionToolTerminal CanonicalProjectionKind = "tool_terminal"
)

// CanonicalToolOutcome is the closed outcome union for a terminal tool event.
type CanonicalToolOutcome string

const (
	CanonicalToolOutcomeCompleted CanonicalToolOutcome = "completed"
	CanonicalToolOutcomeFailed    CanonicalToolOutcome = "failed"
)

// CanonicalProjectionEvent is the engine-internal canonical projection
// lifecycle envelope accepted under P23.1. It is transport-neutral and purely
// additive: QueryEvent's embedded RuntimeEventEnvelope remains the identity
// and ordering owner, and no SDK type appears in this shape. Exactly one
// payload pointer is set, selected by Kind.
type CanonicalProjectionEvent struct {
	Version   int
	Kind      CanonicalProjectionKind
	Assistant *CanonicalAssistantPayload
	Tool      *CanonicalToolPayload
}

// CanonicalAssistantPayload carries one exact assistant delta under its
// logical message identity. Delta bytes are preserved verbatim and are never
// normalized.
type CanonicalAssistantPayload struct {
	MessageID string
	Delta     []byte
}

// CanonicalToolPayload carries the lifecycle facts of one engine tool
// invocation. ToolCallID is required for every tool kind. Which of the
// remaining fields apply is fixed by the event kind; fields irrelevant to the
// kind must be unset.
type CanonicalToolPayload struct {
	ToolCallID string

	// ToolName applies only to tool_start. EffectiveInput is an optional JSON
	// object on tool_start and is required on tool_input. A separate tool_input
	// event lets the engine publish post-rewrite dispatch input without
	// duplicating a start that had to precede permission interaction.
	ToolName       string
	EffectiveInput json.RawMessage

	// Content applies only to tool_progress: a complete rendered snapshot,
	// never an increment.
	Content string

	// Outcome and RawOutput apply only to tool_terminal. RawOutput is the
	// optional raw output as raw JSON.
	Outcome   CanonicalToolOutcome
	RawOutput json.RawMessage
}

// Validation errors are bounded static values; payload bytes are never
// interpolated into diagnostics.
var (
	errCanonicalProjectionNil             = errors.New("canonical projection: nil event")
	errCanonicalProjectionVersion         = errors.New("canonical projection: unsupported version")
	errCanonicalProjectionKind            = errors.New("canonical projection: unknown kind")
	errCanonicalProjectionPayloadUnion    = errors.New("canonical projection: payload does not match kind")
	errCanonicalProjectionMessageID       = errors.New("canonical projection: assistant message ID is required")
	errCanonicalProjectionDelta           = errors.New("canonical projection: assistant delta is required")
	errCanonicalProjectionToolCallID      = errors.New("canonical projection: tool call ID is required")
	errCanonicalProjectionToolName        = errors.New("canonical projection: tool name is required")
	errCanonicalProjectionOutcome         = errors.New("canonical projection: terminal outcome must be completed or failed")
	errCanonicalProjectionEffectiveInput  = errors.New("canonical projection: effective input must be a valid JSON object")
	errCanonicalProjectionRawOutput       = errors.New("canonical projection: raw output must be valid JSON")
	errCanonicalProjectionIrrelevantField = errors.New("canonical projection: field is not valid for kind")
)

// Validate enforces the frozen P23.1 contract: version 1, the closed kind and
// payload union, kind-specific required fields, valid JSON raw values, and
// rejection of fields irrelevant to the kind.
func (e *CanonicalProjectionEvent) Validate() error {
	if e == nil {
		return errCanonicalProjectionNil
	}
	if e.Version != CanonicalProjectionVersion {
		return errCanonicalProjectionVersion
	}
	switch e.Kind {
	case CanonicalProjectionAssistantDelta:
		if e.Assistant == nil || e.Tool != nil {
			return errCanonicalProjectionPayloadUnion
		}
		return e.Assistant.validate()
	case CanonicalProjectionToolStart,
		CanonicalProjectionToolInput,
		CanonicalProjectionToolProgress,
		CanonicalProjectionToolTerminal:
		if e.Tool == nil || e.Assistant != nil {
			return errCanonicalProjectionPayloadUnion
		}
		return e.Tool.validate(e.Kind)
	default:
		return errCanonicalProjectionKind
	}
}

func (p *CanonicalAssistantPayload) validate() error {
	if p.MessageID == "" {
		return errCanonicalProjectionMessageID
	}
	if len(p.Delta) == 0 {
		return errCanonicalProjectionDelta
	}
	return nil
}

func (p *CanonicalToolPayload) validate(kind CanonicalProjectionKind) error {
	if p.ToolCallID == "" {
		return errCanonicalProjectionToolCallID
	}
	switch kind {
	case CanonicalProjectionToolStart:
		if p.ToolName == "" {
			return errCanonicalProjectionToolName
		}
		if len(p.EffectiveInput) > 0 &&
			!canonicalProjectionJSONObject(p.EffectiveInput) {
			return errCanonicalProjectionEffectiveInput
		}
		if p.Content != "" || p.Outcome != "" || len(p.RawOutput) > 0 {
			return errCanonicalProjectionIrrelevantField
		}
	case CanonicalProjectionToolInput:
		if !canonicalProjectionJSONObject(p.EffectiveInput) {
			return errCanonicalProjectionEffectiveInput
		}
		if p.ToolName != "" ||
			p.Content != "" ||
			p.Outcome != "" ||
			len(p.RawOutput) > 0 {
			return errCanonicalProjectionIrrelevantField
		}
	case CanonicalProjectionToolProgress:
		if p.ToolName != "" || len(p.EffectiveInput) > 0 || p.Outcome != "" || len(p.RawOutput) > 0 {
			return errCanonicalProjectionIrrelevantField
		}
	case CanonicalProjectionToolTerminal:
		if p.Outcome != CanonicalToolOutcomeCompleted && p.Outcome != CanonicalToolOutcomeFailed {
			return errCanonicalProjectionOutcome
		}
		if len(p.RawOutput) > 0 && !json.Valid(p.RawOutput) {
			return errCanonicalProjectionRawOutput
		}
		if p.ToolName != "" || len(p.EffectiveInput) > 0 || p.Content != "" {
			return errCanonicalProjectionIrrelevantField
		}
	}
	return nil
}

func canonicalProjectionJSONObject(raw json.RawMessage) bool {
	if len(raw) == 0 || !json.Valid(raw) {
		return false
	}
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}

// Clone returns a deep copy of the envelope: raw JSON values and byte slices
// are copied so the clone shares no mutable memory with the original.
func (e *CanonicalProjectionEvent) Clone() *CanonicalProjectionEvent {
	if e == nil {
		return nil
	}
	out := &CanonicalProjectionEvent{
		Version: e.Version,
		Kind:    e.Kind,
	}
	if e.Assistant != nil {
		out.Assistant = &CanonicalAssistantPayload{
			MessageID: e.Assistant.MessageID,
			Delta:     bytes.Clone(e.Assistant.Delta),
		}
	}
	if e.Tool != nil {
		out.Tool = &CanonicalToolPayload{
			ToolCallID:     e.Tool.ToolCallID,
			ToolName:       e.Tool.ToolName,
			EffectiveInput: bytes.Clone(e.Tool.EffectiveInput),
			Content:        e.Tool.Content,
			Outcome:        e.Tool.Outcome,
			RawOutput:      bytes.Clone(e.Tool.RawOutput),
		}
	}
	return out
}
