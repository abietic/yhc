package engine

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/internal/mediaimage"
	"github.com/abietic/yhc/engine/internal/mediastore"
	"github.com/abietic/yhc/engine/internal/promptrecord"
)

func (e *QueryEngine) persistAdmittedPromptMedia(
	ctx context.Context,
	turnID string,
	input *AdmittedPromptInput,
) (promptrecord.Record, error) {
	if e == nil || input == nil || !input.hasImages() {
		return promptrecord.Record{}, nil
	}
	e.mu.Lock()
	recorder := e.transcript
	e.mu.Unlock()
	if recorder == nil || recorder.Path() == "" {
		return promptrecord.Record{}, newPromptAdmissionError(
			firstPromptImagePart(input),
			string(promptPartImage),
			"media_store_unavailable",
			"",
			"",
		)
	}
	record := promptrecord.Record{
		Version: promptrecord.Version1,
		TurnID:  turnID,
		Parts:   make([]promptrecord.Part, 0, len(input.parts)),
	}
	store := mediastore.New(recorder.Path() + ".media")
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
			info, reason := mediaimage.Inspect(
				snapshot.data,
				snapshot.mimeType,
			)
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
				"persist admitted prompt: invalid internal part",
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

func (e *QueryEngine) recordDurableUserPrompt(
	record promptrecord.Record,
	message *schema.Message,
	input *AdmittedPromptInput,
) error {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	recorder := e.transcript
	e.mu.Unlock()
	if recorder == nil {
		return durablePromptError(input, firstPromptImagePart(input))
	}
	runtimeItemID := ""
	if message != nil {
		runtimeItemID = runtimeItemIDFromMetadata(message.Extra)
	}
	var err error
	if runtimeItemID == "" {
		err = recorder.RecordUserPrompt(record, message)
	} else {
		err = recorder.RecordRuntimeUserPrompt(
			record,
			message,
			runtimeItemID,
		)
	}
	if err != nil {
		return durablePromptError(input, firstPromptImagePart(input))
	}
	if err := recorder.Flush(); err != nil {
		return durablePromptError(input, firstPromptImagePart(input))
	}
	e.settleRuntimeItemsFromMessages([]*schema.Message{message})
	return nil
}

func durablePromptError(
	input *AdmittedPromptInput,
	partIndex int,
) error {
	providerName := ""
	modelName := ""
	if input != nil && input.binding != nil {
		providerName = string(input.binding.provider)
		modelName = input.binding.model
	}
	return newPromptAdmissionError(
		partIndex,
		string(promptPartImage),
		"media_persistence_failed",
		providerName,
		modelName,
	)
}

func firstPromptImagePart(input *AdmittedPromptInput) int {
	if input == nil {
		return -1
	}
	for index, part := range input.parts {
		if part.kind == promptPartImage {
			return index
		}
	}
	return -1
}
