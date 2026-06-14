package compact

import (
	"github.com/cloudwego/eino/schema"
)

// StripImagesFromMessages replaces image and document content blocks with
// text placeholders before sending messages for compaction. Images are not
// needed for generating a conversation summary and can cause the compaction
// API call to hit the prompt-too-long limit.
// Mirrors reference compact/compact.ts stripImagesFromMessages.
func StripImagesFromMessages(messages []*schema.Message) []*schema.Message {
	result := make([]*schema.Message, len(messages))
	for i, msg := range messages {
		if msg == nil || msg.Role != schema.User {
			result[i] = msg
			continue
		}
		result[i] = stripImageBlocks(msg)
	}
	return result
}

// stripImageBlocks checks MultiContent and UserInputMultiContent for image/document
// blocks and replaces them with text placeholders.
func stripImageBlocks(msg *schema.Message) *schema.Message {
	if msg == nil {
		return nil
	}

	multiChanged := false
	var newMulti []schema.ChatMessagePart //nolint:staticcheck
	if len(msg.MultiContent) > 0 {
		newMulti = make([]schema.ChatMessagePart, 0, len(msg.MultiContent)) //nolint:staticcheck
		for _, part := range msg.MultiContent {
			if part.Type == schema.ChatMessagePartTypeImageURL {
				multiChanged = true
				newMulti = append(newMulti, schema.ChatMessagePart{ //nolint:staticcheck
					Type: schema.ChatMessagePartTypeText,
					Text: "[image]",
				})
			} else {
				newMulti = append(newMulti, part)
			}
		}
	}

	userMultiChanged := false
	var newUserMulti []schema.MessageInputPart
	if len(msg.UserInputMultiContent) > 0 {
		newUserMulti = make([]schema.MessageInputPart, 0, len(msg.UserInputMultiContent))
		for _, part := range msg.UserInputMultiContent {
			if part.Type == schema.ChatMessagePartTypeImageURL {
				userMultiChanged = true
				newUserMulti = append(newUserMulti, schema.MessageInputPart{
					Type: schema.ChatMessagePartTypeText,
					Text: "[image]",
				})
			} else {
				newUserMulti = append(newUserMulti, part)
			}
		}
	}

	if !multiChanged && !userMultiChanged {
		return msg
	}

	// Clone the message with replaced content
	clone := *msg
	if multiChanged {
		clone.MultiContent = newMulti
	}
	if userMultiChanged {
		clone.UserInputMultiContent = newUserMulti
	}
	return &clone
}
