package engine

import "github.com/cloudwego/eino/schema"

func newUserMessage(prompt string, extra map[string]any, images []UserImage) *schema.Message {
	message := &schema.Message{
		Role:    schema.User,
		Content: prompt,
		Extra:   cloneMessageExtra(extra),
	}
	if len(images) == 0 {
		return message
	}

	parts := make([]schema.MessageInputPart, 0, len(images)+1)
	if prompt != "" {
		parts = append(parts, schema.MessageInputPart{
			Type: schema.ChatMessagePartTypeText,
			Text: prompt,
		})
	}
	for _, image := range images {
		if image.Base64Data == "" || image.MIMEType == "" {
			continue
		}
		data := image.Base64Data
		parts = append(parts, schema.MessageInputPart{
			Type: schema.ChatMessagePartTypeImageURL,
			Image: &schema.MessageInputImage{
				MessagePartCommon: schema.MessagePartCommon{
					Base64Data: &data,
					MIMEType:   image.MIMEType,
				},
			},
			Extra: map[string]any{
				"name": image.Name,
				"path": image.Path,
			},
		})
	}
	if len(parts) > 0 {
		message.UserInputMultiContent = parts
	}
	return message
}
