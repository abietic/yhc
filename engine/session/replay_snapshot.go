package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/transcript"
)

// ErrSessionReplayInvalid reports durable history that cannot be projected
// without ambiguity or silently dropping a conversation fact.
var ErrSessionReplayInvalid = errors.New("session replay snapshot is invalid")

// SessionReplayToolOutcome is the durable terminal fact carried by one tool
// result. Cancellation is reserved until the transcript persists it separately.
type SessionReplayToolOutcome string

const (
	SessionReplayToolOutcomeNone      SessionReplayToolOutcome = "none"
	SessionReplayToolOutcomeSucceeded SessionReplayToolOutcome = "succeeded"
	SessionReplayToolOutcomeFailed    SessionReplayToolOutcome = "failed"
	SessionReplayToolOutcomeCancelled SessionReplayToolOutcome = "cancelled"
)

// SessionReplayItem is one active-context message with its exact physical
// transcript identity and persisted logical assistant identity, when present.
type SessionReplayItem struct {
	Identity                 transcript.MessageEntryIdentity
	RecordOrdinal            uint64
	LogicalMessageID         string
	AnonymousToolCallIndexes []int
	Message                  *schema.Message
	ToolOutcome              SessionReplayToolOutcome
}

// SessionReplaySnapshot is one immutable view bound to exact transcript bytes.
// Legacy entry identities are valid only for Revision.
type SessionReplaySnapshot struct {
	SessionID string
	Revision  transcript.TranscriptRevision

	items []SessionReplayItem
}

// Items returns mutation-isolated copies of the ordered replay items.
func (s *SessionReplaySnapshot) Items() []SessionReplayItem {
	if s == nil || len(s.items) == 0 {
		return nil
	}
	items := make([]SessionReplayItem, len(s.items))
	for index, item := range s.items {
		items[index] = item
		items[index].AnonymousToolCallIndexes = append(
			[]int(nil),
			item.AnonymousToolCallIndexes...,
		)
		items[index].Message = mustCloneReplayMessage(item.Message)
	}
	return items
}

// LoadSessionReplaySnapshot reads and strictly validates the same final active
// context selected by ResumeSession without opening a transcript writer.
func LoadSessionReplaySnapshot(
	ctx context.Context,
	opts ResumeOptions,
) (*SessionReplaySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("replay snapshot canceled before load: %w", err)
	}
	sessionDir, sessionID, err := resolveSessionLocation(opts)
	if err != nil {
		return nil, fmt.Errorf("resolve session: %w", err)
	}
	recorder := transcript.NewRecorder(sessionID, sessionDir)
	if recorder.Path() == "" {
		return nil, errors.New("session transcript path is empty")
	}
	if _, err := os.Stat(recorder.Path()); err != nil {
		return nil, fmt.Errorf("stat session transcript: %w", err)
	}
	loaded, err := recorder.LoadFullContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("load transcript: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("replay snapshot canceled after load: %w", err)
	}
	if loaded == nil || loaded.Revision == "" {
		return nil, replayInvalid("transcript revision is unavailable")
	}
	if len(loaded.Corruptions) > 0 {
		first := loaded.Corruptions[0]
		return nil, replayInvalid(
			"transcript corruption at line %d: %v",
			first.Line,
			first.Err,
		)
	}
	if len(loaded.Messages) == 0 && len(loaded.LifecycleBoundaries) == 0 {
		return nil, replayInvalid("session %s has no messages", sessionID)
	}
	items, err := buildSessionReplayItems(ctx, loaded.Entries)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf(
			"replay snapshot canceled during construction: %w",
			err,
		)
	}
	return &SessionReplaySnapshot{
		SessionID: sessionID,
		Revision:  loaded.Revision,
		items:     items,
	}, nil
}

type selectedReplayMessage struct {
	identity      transcript.MessageEntryIdentity
	recordOrdinal uint64
	message       *schema.Message
}

type pendingReplayToolCall struct {
	itemIndex int
	callIndex int
}

func buildSessionReplayItems(
	ctx context.Context,
	entries []transcript.DurableEntry,
) ([]SessionReplayItem, error) {
	selected := make([]selectedReplayMessage, 0)
	for _, entry := range entries {
		if entry.Message != nil {
			selected = append(selected, selectedReplayMessage{
				identity: transcript.MessageEntryIdentity{
					Record: entry.Identity,
				},
				recordOrdinal: entry.Ordinal,
				message:       entry.Message,
			})
		}
		if replayLifecycleBoundary(entry.Kind) {
			selected = selected[:0]
			for index, message := range entry.Messages {
				selected = append(selected, selectedReplayMessage{
					identity: transcript.MessageEntryIdentity{
						Record: entry.Identity,
						Index:  index,
					},
					recordOrdinal: entry.Ordinal,
					message:       message,
				})
			}
		}
	}

	items := make([]SessionReplayItem, 0, len(selected))
	seenEntries := make(map[string]struct{}, len(selected))
	seenLogicalIDs := make(map[string]struct{})
	seenToolCallIDs := make(map[string]struct{})
	pendingNamed := make(map[string]pendingReplayToolCall)
	pendingAnonymous := make([]pendingReplayToolCall, 0)

	for _, selectedMessage := range selected {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf(
				"replay snapshot canceled during construction: %w",
				err,
			)
		}
		identityKey := selectedMessage.identity.Key()
		if _, duplicate := seenEntries[identityKey]; duplicate {
			return nil, replayInvalid(
				"duplicate durable message identity %q",
				identityKey,
			)
		}
		seenEntries[identityKey] = struct{}{}
		message := selectedMessage.message
		if err := validateReplayMessageShape(message, identityKey); err != nil {
			return nil, err
		}
		cloned, err := cloneReplayMessage(message)
		if err != nil {
			return nil, replayInvalid(
				"clone message %s: %v",
				identityKey,
				err,
			)
		}
		item := SessionReplayItem{
			Identity:      selectedMessage.identity,
			RecordOrdinal: selectedMessage.recordOrdinal,
			Message:       cloned,
			ToolOutcome:   SessionReplayToolOutcomeNone,
		}

		switch message.Role {
		case schema.Assistant:
			logicalID, err := replayLogicalMessageID(
				message,
				identityKey,
				seenLogicalIDs,
			)
			if err != nil {
				return nil, err
			}
			item.LogicalMessageID = logicalID
			for callIndex, call := range message.ToolCalls {
				if err := ctx.Err(); err != nil {
					return nil, fmt.Errorf(
						"replay snapshot canceled during construction: %w",
						err,
					)
				}
				if call.ID == "" {
					item.AnonymousToolCallIndexes = append(
						item.AnonymousToolCallIndexes,
						callIndex,
					)
					pendingAnonymous = append(
						pendingAnonymous,
						pendingReplayToolCall{
							itemIndex: len(items),
							callIndex: callIndex,
						},
					)
					continue
				}
				if strings.TrimSpace(call.ID) == "" {
					return nil, replayInvalid(
						"tool call ID at %s/tool/%d is blank",
						identityKey,
						callIndex,
					)
				}
				if _, duplicate := seenToolCallIDs[call.ID]; duplicate {
					return nil, replayInvalid(
						"duplicate tool call ID %q",
						call.ID,
					)
				}
				seenToolCallIDs[call.ID] = struct{}{}
				pendingNamed[call.ID] = pendingReplayToolCall{
					itemIndex: len(items),
					callIndex: callIndex,
				}
			}
		case schema.Tool:
			outcome, err := replayToolOutcome(message, identityKey)
			if err != nil {
				return nil, err
			}
			item.ToolOutcome = outcome
			if err := settleReplayToolResult(
				message,
				identityKey,
				items,
				pendingNamed,
				&pendingAnonymous,
				seenToolCallIDs,
				cloned,
			); err != nil {
				return nil, err
			}
		}
		items = append(items, item)
	}
	if len(pendingNamed) != 0 || len(pendingAnonymous) != 0 {
		return nil, replayInvalid(
			"unsettled tool calls: %d named, %d anonymous",
			len(pendingNamed),
			len(pendingAnonymous),
		)
	}
	return items, nil
}

func validateReplayMessageShape(message *schema.Message, identityKey string) error {
	if message == nil {
		return replayInvalid("replay item %s has a nil message", identityKey)
	}
	switch message.Role {
	case schema.User, schema.Assistant, schema.Tool, schema.System:
	default:
		return replayInvalid(
			"replay item %s has unknown role %q",
			identityKey,
			message.Role,
		)
	}
	if message.Role != schema.Assistant && len(message.ToolCalls) != 0 {
		return replayInvalid(
			"replay item %s has tool calls on role %q",
			identityKey,
			message.Role,
		)
	}
	if message.Role != schema.Tool && message.ToolCallID != "" {
		return replayInvalid(
			"replay item %s has a tool result ID on role %q",
			identityKey,
			message.Role,
		)
	}
	return nil
}

func replayLogicalMessageID(
	message *schema.Message,
	identityKey string,
	seen map[string]struct{},
) (string, error) {
	raw, present := message.Extra["message_id"]
	if !present {
		return "", nil
	}
	logicalID, ok := raw.(string)
	if !ok || strings.TrimSpace(logicalID) == "" {
		return "", replayInvalid(
			"replay item %s has a malformed logical message_id",
			identityKey,
		)
	}
	if _, duplicate := seen[logicalID]; duplicate {
		return "", replayInvalid(
			"duplicate assistant logical message_id %q",
			logicalID,
		)
	}
	seen[logicalID] = struct{}{}
	return logicalID, nil
}

func replayToolOutcome(
	message *schema.Message,
	identityKey string,
) (SessionReplayToolOutcome, error) {
	raw, present := message.Extra["is_error"]
	if !present {
		return SessionReplayToolOutcomeSucceeded, nil
	}
	failed, ok := raw.(bool)
	if !ok {
		return "", replayInvalid(
			"replay item %s has a non-boolean is_error fact",
			identityKey,
		)
	}
	if failed {
		return SessionReplayToolOutcomeFailed, nil
	}
	return SessionReplayToolOutcomeSucceeded, nil
}

func settleReplayToolResult(
	message *schema.Message,
	identityKey string,
	items []SessionReplayItem,
	pendingNamed map[string]pendingReplayToolCall,
	pendingAnonymous *[]pendingReplayToolCall,
	seenToolCallIDs map[string]struct{},
	clonedResult *schema.Message,
) error {
	if message.ToolCallID != "" {
		if strings.TrimSpace(message.ToolCallID) == "" {
			return replayInvalid(
				"tool result %s has a blank tool call ID",
				identityKey,
			)
		}
		if _, found := pendingNamed[message.ToolCallID]; !found {
			return replayInvalid(
				"orphan tool result %s for tool call ID %q",
				identityKey,
				message.ToolCallID,
			)
		}
		delete(pendingNamed, message.ToolCallID)
		return nil
	}
	if len(*pendingAnonymous) != 1 {
		return replayInvalid(
			"tool result %s has %d anonymous pending calls",
			identityKey,
			len(*pendingAnonymous),
		)
	}
	pending := (*pendingAnonymous)[0]
	*pendingAnonymous = (*pendingAnonymous)[:0]
	resolvedID := fmt.Sprintf(
		"%s/tool/%d",
		items[pending.itemIndex].Identity.Key(),
		pending.callIndex,
	)
	if _, duplicate := seenToolCallIDs[resolvedID]; duplicate {
		return replayInvalid("duplicate tool call ID %q", resolvedID)
	}
	seenToolCallIDs[resolvedID] = struct{}{}
	items[pending.itemIndex].Message.ToolCalls[pending.callIndex].ID = resolvedID
	clonedResult.ToolCallID = resolvedID
	return nil
}

func replayLifecycleBoundary(kind string) bool {
	switch transcript.LifecycleBoundaryKind(kind) {
	case transcript.LifecycleSessionStart,
		transcript.LifecycleReset,
		transcript.LifecycleCompact,
		transcript.LifecycleCheckpoint:
		return true
	default:
		return false
	}
}

func cloneReplayMessage(message *schema.Message) (*schema.Message, error) {
	encoded, err := json.Marshal(message)
	if err != nil {
		return nil, err
	}
	var cloned schema.Message
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return nil, err
	}
	return &cloned, nil
}

func mustCloneReplayMessage(message *schema.Message) *schema.Message {
	cloned, err := cloneReplayMessage(message)
	if err != nil {
		panic(fmt.Sprintf("clone immutable replay item: %v", err))
	}
	return cloned
}

func replayInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrSessionReplayInvalid, fmt.Sprintf(format, args...))
}
