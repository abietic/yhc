package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/internal/mediaimage"
	"github.com/abietic/yhc/engine/internal/mediastore"
	"github.com/abietic/yhc/engine/internal/promptrecord"
)

// runtimePromptWriter is an engine-owned capability. Durable ref prompts must
// be bound to the exact coordinator and item ID that published them.
type runtimePromptWriter struct{}

var errRuntimePromptAlreadySubmitting = errors.New(
	"durable prompt is already submitting",
)

type runtimeUserPromptWire struct {
	Display        string               `json:"display,omitempty"`
	Prompt         string               `json:"prompt,omitempty"`
	Images         []UserImage          `json:"images,omitempty"`
	PromptEnvelope *promptrecord.Record `json:"prompt_envelope,omitempty"`
}

type runtimeUserPromptRawWire struct {
	Display        string          `json:"display,omitempty"`
	Prompt         string          `json:"prompt,omitempty"`
	Images         []UserImage     `json:"images,omitempty"`
	PromptEnvelope json.RawMessage `json:"prompt_envelope,omitempty"`
}

func (p RuntimeUserPrompt) MarshalJSON() ([]byte, error) {
	if p.durablePrompt == nil {
		return json.Marshal(runtimeUserPromptWire{
			Display: p.Display,
			Prompt:  p.Prompt,
			Images:  p.Images,
		})
	}
	if strings.TrimSpace(p.Prompt) != "" || len(p.Images) != 0 {
		return nil, fmt.Errorf("runtime user prompt mixes durable and inline media")
	}
	if err := p.durablePrompt.Validate(); err != nil {
		return nil, fmt.Errorf("runtime user prompt has invalid durable envelope")
	}
	record := p.durablePrompt.Clone()
	return json.Marshal(runtimeUserPromptWire{
		Display:        p.Display,
		PromptEnvelope: &record,
	})
}

func (p *RuntimeUserPrompt) UnmarshalJSON(data []byte) error {
	if p == nil {
		return fmt.Errorf("runtime user prompt is nil")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var wire runtimeUserPromptRawWire
	if err := decoder.Decode(&wire); err != nil {
		return fmt.Errorf("runtime user prompt decode failed")
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return fmt.Errorf("runtime user prompt decode failed")
	}

	*p = RuntimeUserPrompt{
		Display: wire.Display,
		Prompt:  wire.Prompt,
		Images:  append([]UserImage(nil), wire.Images...),
	}
	if len(wire.PromptEnvelope) == 0 {
		return nil
	}
	if strings.TrimSpace(wire.Prompt) != "" || len(wire.Images) != 0 {
		return fmt.Errorf("runtime user prompt mixes durable and inline media")
	}
	var record promptrecord.Record
	if err := json.Unmarshal(wire.PromptEnvelope, &record); err != nil {
		return fmt.Errorf("runtime user prompt has invalid durable envelope")
	}
	p.Prompt = ""
	p.Images = nil
	p.durablePrompt = &record
	return nil
}

func (c *RuntimeInputCoordinator) enqueueDurableUserPrompt(
	item RuntimeItem,
	record promptrecord.Record,
	maxPending int,
) (RuntimeItem, error) {
	if c == nil || c.path == "" || c.mediaStore == nil {
		return RuntimeItem{}, fmt.Errorf(
			"runtime input coordinator: durable prompt writer is unavailable",
		)
	}
	if item.Kind != RuntimeItemUserPrompt || item.UserPrompt == nil {
		return RuntimeItem{}, fmt.Errorf(
			"runtime input coordinator: durable prompt requires a user item",
		)
	}
	record = record.Clone()
	item = cloneRuntimeItem(item)
	item.UserPrompt.Prompt = ""
	item.UserPrompt.Images = nil
	item.UserPrompt.durablePrompt = &record
	item.UserPrompt.materializedInput = nil
	item.UserPrompt.writer = c.promptWriter
	item.UserPrompt.writerItemID = item.ID
	accepted, err := c.EnqueueBounded(item, maxPending)
	if err != nil {
		return RuntimeItem{}, fmt.Errorf(
			"durable queued prompt ledger commit failed",
		)
	}
	return accepted, nil
}

func buildDurableRuntimePrompt(
	ctx context.Context,
	store *mediastore.Store,
	turnID string,
	prompt string,
	images []UserImage,
) (promptrecord.Record, error) {
	if store == nil || store.Root() == "" {
		return promptrecord.Record{}, fmt.Errorf("durable queued prompt store unavailable")
	}
	if err := validateUserImages(images); err != nil {
		return promptrecord.Record{}, err
	}
	record := promptrecord.Record{
		Version: promptrecord.Version1,
		TurnID:  strings.TrimSpace(turnID),
		Parts:   make([]promptrecord.Part, 0, len(images)+1),
	}
	if prompt != "" {
		record.Parts = append(record.Parts, promptrecord.Part{
			Kind: promptrecord.PartText,
			Text: &promptrecord.TextPart{Text: prompt},
		})
	}
	for index, image := range images {
		decoded, reason := decodeUserImageBase64(image.Base64Data)
		if reason != "" {
			return promptrecord.Record{}, newUserImageValidationError(index, reason)
		}
		mimeType, reason := normalizedUserImageMIME(image.MIMEType)
		if reason != "" {
			clear(decoded)
			return promptrecord.Record{}, newUserImageValidationError(index, reason)
		}
		info, reason := mediaimage.Inspect(decoded, mimeType)
		if reason != "" {
			clear(decoded)
			return promptrecord.Record{}, newUserImageValidationError(index, reason)
		}
		ref, err := store.Put(ctx, decoded, mediastore.Metadata{
			MIMEType: mimeType,
			Width:    info.Width,
			Height:   info.Height,
			Kind:     "prompt_image",
		})
		clear(decoded)
		if err != nil {
			return promptrecord.Record{}, fmt.Errorf(
				"durable queued prompt media persistence failed",
			)
		}
		record.Parts = append(record.Parts, promptrecord.Part{
			Kind: promptrecord.PartImage,
			Image: &promptrecord.ImagePart{
				Ref:    ref,
				Detail: string(PromptImageDetailAuto),
			},
		})
	}
	if err := record.Validate(); err != nil {
		return promptrecord.Record{}, fmt.Errorf(
			"durable queued prompt envelope is invalid",
		)
	}
	return record, nil
}

func buildDurableRuntimePromptFromAdmitted(
	ctx context.Context,
	store *mediastore.Store,
	turnID string,
	input *AdmittedPromptInput,
) (promptrecord.Record, error) {
	if store == nil || store.Root() == "" || input == nil || input.store == nil {
		return promptrecord.Record{}, fmt.Errorf(
			"durable queued prompt store unavailable",
		)
	}
	record := promptrecord.Record{
		Version: promptrecord.Version1,
		TurnID:  strings.TrimSpace(turnID),
		Parts:   make([]promptrecord.Part, 0, len(input.parts)),
	}
	for index, part := range input.parts {
		switch part.kind {
		case promptPartText:
			record.Parts = append(record.Parts, promptrecord.Part{
				Kind: promptrecord.PartText,
				Text: &promptrecord.TextPart{Text: part.text},
			})
		case promptPartImage:
			snapshot, err := input.store.snapshotPromptMedia(part.mediaRef)
			if err != nil {
				return promptrecord.Record{}, durablePromptError(input, index)
			}
			info, reason := mediaimage.Inspect(snapshot.data, snapshot.mimeType)
			if reason != "" {
				clear(snapshot.data)
				return promptrecord.Record{}, durablePromptError(input, index)
			}
			ref, err := store.Put(ctx, snapshot.data, mediastore.Metadata{
				MIMEType: snapshot.mimeType,
				Width:    info.Width,
				Height:   info.Height,
				Kind:     "prompt_image",
			})
			clear(snapshot.data)
			if err != nil {
				return promptrecord.Record{}, durablePromptError(input, index)
			}
			record.Parts = append(record.Parts, promptrecord.Part{
				Kind: promptrecord.PartImage,
				Image: &promptrecord.ImagePart{
					Ref:    ref,
					Detail: string(snapshot.detail),
				},
			})
		default:
			return promptrecord.Record{}, fmt.Errorf(
				"durable queued prompt has invalid admitted part",
			)
		}
	}
	if err := record.Validate(); err != nil {
		return promptrecord.Record{}, durablePromptError(
			input,
			firstPromptImagePart(input),
		)
	}
	return record, nil
}

func (c *RuntimeInputCoordinator) materializeRuntimePrompt(
	item RuntimeItem,
) (RuntimeItem, error) {
	item = cloneRuntimeItem(item)
	if item.UserPrompt == nil || item.UserPrompt.durablePrompt == nil {
		return item, nil
	}
	if c == nil || c.mediaStore == nil {
		return RuntimeItem{}, fmt.Errorf(
			"runtime input coordinator: durable prompt media is unavailable",
		)
	}
	input, err := materializeDurableRuntimePrompt(
		context.Background(),
		c.mediaStore,
		*item.UserPrompt.durablePrompt,
	)
	if err != nil {
		return RuntimeItem{}, fmt.Errorf(
			"runtime input coordinator: durable prompt materialization failed",
		)
	}
	item.UserPrompt.materializedInput = &input
	return item, nil
}

func materializeDurableRuntimePrompt(
	ctx context.Context,
	store *mediastore.Store,
	record promptrecord.Record,
) (UntrustedPromptInput, error) {
	message, err := record.Materialize(ctx, store)
	if err != nil {
		return UntrustedPromptInput{}, err
	}
	parts := make([]UntrustedPromptPart, 0, len(message.UserInputMultiContent))
	for _, part := range message.UserInputMultiContent {
		switch part.Type {
		case schema.ChatMessagePartTypeText:
			parts = append(parts, NewPromptTextPart(part.Text))
		case schema.ChatMessagePartTypeImageURL:
			if part.Image == nil || part.Image.Base64Data == nil {
				return UntrustedPromptInput{}, fmt.Errorf(
					"durable queued prompt image is unavailable",
				)
			}
			parts = append(parts, NewPromptImagePart(
				*part.Image.Base64Data,
				part.Image.MIMEType,
				PromptImageDetail(part.Image.Detail),
			))
		default:
			return UntrustedPromptInput{}, fmt.Errorf(
				"durable queued prompt has invalid materialized part",
			)
		}
	}
	return NewUntrustedPromptInput(parts...), nil
}

func (c *RuntimeInputCoordinator) processingDurableRuntimePrompt(
	item RuntimeItem,
) (RuntimeItem, error) {
	if c == nil || item.UserPrompt == nil ||
		item.UserPrompt.durablePrompt == nil {
		return RuntimeItem{}, fmt.Errorf("runtime item is not a durable prompt")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.submitting[item.ID]; exists {
		return RuntimeItem{}, fmt.Errorf(
			"runtime input coordinator: %w",
			errRuntimePromptAlreadySubmitting,
		)
	}
	for _, current := range c.items {
		if current.ID != item.ID ||
			current.Kind != RuntimeItemUserPrompt ||
			current.State != RuntimeItemProcessing ||
			current.UserPrompt == nil ||
			current.UserPrompt.durablePrompt == nil ||
			current.UserPrompt.durablePrompt.TurnID !=
				item.UserPrompt.durablePrompt.TurnID {
			continue
		}
		materialized, err := c.materializeRuntimePrompt(current)
		if err != nil {
			return RuntimeItem{}, err
		}
		c.submitting[item.ID] = struct{}{}
		return materialized, nil
	}
	return RuntimeItem{}, fmt.Errorf(
		"runtime input coordinator: durable prompt is not the claimed item",
	)
}

func (c *RuntimeInputCoordinator) durablePromptRecord(
	id string,
) (promptrecord.Record, bool) {
	if c == nil || strings.TrimSpace(id) == "" {
		return promptrecord.Record{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, item := range c.items {
		if item.ID == strings.TrimSpace(id) &&
			item.Kind == RuntimeItemUserPrompt &&
			item.State == RuntimeItemProcessing &&
			item.UserPrompt != nil &&
			item.UserPrompt.durablePrompt != nil {
			return item.UserPrompt.durablePrompt.Clone(), true
		}
	}
	return promptrecord.Record{}, false
}

func durablePromptText(record promptrecord.Record) string {
	var builder strings.Builder
	for _, part := range record.Parts {
		if part.Kind == promptrecord.PartText && part.Text != nil {
			builder.WriteString(part.Text.Text)
		}
	}
	return builder.String()
}

func runtimeItemDurablePrompt(item *RuntimeItem) promptrecord.Record {
	if item == nil ||
		item.UserPrompt == nil ||
		item.UserPrompt.durablePrompt == nil {
		return promptrecord.Record{}
	}
	return item.UserPrompt.durablePrompt.Clone()
}

func cloneUntrustedPromptInput(input UntrustedPromptInput) UntrustedPromptInput {
	return UntrustedPromptInput{
		Version: input.Version,
		Parts:   append([]UntrustedPromptPart(nil), input.Parts...),
	}
}

func runtimeItemUserImages(item RuntimeItem) []UserImage {
	if item.UserPrompt == nil {
		return nil
	}
	if item.UserPrompt.materializedInput == nil {
		return append([]UserImage(nil), item.UserPrompt.Images...)
	}
	return untrustedPromptImages(*item.UserPrompt.materializedInput)
}

func untrustedPromptImages(input UntrustedPromptInput) []UserImage {
	images := make([]UserImage, 0)
	for _, part := range input.Parts {
		image, ok := part.(untrustedPromptImagePart)
		if !ok {
			continue
		}
		images = append(images, UserImage{
			MIMEType:   image.mimeType,
			Base64Data: image.base64Data,
		})
	}
	return images
}

func untrustedPromptMessage(
	input UntrustedPromptInput,
	extra map[string]any,
) *schema.Message {
	message := &schema.Message{
		Role:  schema.User,
		Extra: cloneMessageExtra(extra),
	}
	parts := make([]schema.MessageInputPart, 0, len(input.Parts))
	for _, part := range input.Parts {
		switch typed := part.(type) {
		case untrustedPromptTextPart:
			message.Content += typed.text
			parts = append(parts, schema.MessageInputPart{
				Type: schema.ChatMessagePartTypeText,
				Text: typed.text,
			})
		case untrustedPromptImagePart:
			data := typed.base64Data
			parts = append(parts, schema.MessageInputPart{
				Type: schema.ChatMessagePartTypeImageURL,
				Image: &schema.MessageInputImage{
					MessagePartCommon: schema.MessagePartCommon{
						Base64Data: &data,
						MIMEType:   typed.mimeType,
					},
					Detail: schema.ImageURLDetail(typed.detail),
				},
			})
		}
	}
	message.UserInputMultiContent = parts
	return message
}

func durablePromptWithAdmittedText(
	record promptrecord.Record,
	input *AdmittedPromptInput,
) (promptrecord.Record, error) {
	if input == nil || len(record.Parts) != len(input.parts) {
		return promptrecord.Record{}, fmt.Errorf(
			"durable queued prompt shape changed after admission",
		)
	}
	updated := record.Clone()
	for index, admittedPart := range input.parts {
		recordPart := &updated.Parts[index]
		switch admittedPart.kind {
		case promptPartText:
			if recordPart.Kind != promptrecord.PartText ||
				recordPart.Text == nil ||
				recordPart.Image != nil {
				return promptrecord.Record{}, fmt.Errorf(
					"durable queued prompt text shape changed after admission",
				)
			}
			recordPart.Text.Text = admittedPart.text
		case promptPartImage:
			if recordPart.Kind != promptrecord.PartImage ||
				recordPart.Image == nil ||
				recordPart.Text != nil ||
				recordPart.Image.Ref.MIMEType != admittedPart.mimeType ||
				recordPart.Image.Detail != string(admittedPart.detail) {
				return promptrecord.Record{}, fmt.Errorf(
					"durable queued prompt image shape changed after admission",
				)
			}
		default:
			return promptrecord.Record{}, fmt.Errorf(
				"durable queued prompt has invalid admitted part",
			)
		}
	}
	if err := updated.Validate(); err != nil {
		return promptrecord.Record{}, fmt.Errorf(
			"durable queued prompt is invalid after admission",
		)
	}
	return updated, nil
}
