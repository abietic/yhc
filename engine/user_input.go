package engine

import (
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// UserImageValidationError identifies a rejected user image without exposing its content.
type UserImageValidationError struct {
	ImageIndex int
	ReasonCode string
}

func (e *UserImageValidationError) Error() string {
	return fmt.Sprintf("user image validation: image=%d reason=%s", e.ImageIndex, e.ReasonCode)
}

func validateUserImages(images []UserImage) error {
	for i, image := range images {
		if image.Base64Data == "" {
			return &UserImageValidationError{ImageIndex: i, ReasonCode: "missing_base64_data"}
		}
		if strings.TrimSpace(image.MIMEType) == "" {
			return &UserImageValidationError{ImageIndex: i, ReasonCode: "missing_mime_type"}
		}
	}
	return nil
}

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
