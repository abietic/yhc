package engine

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestNewUserMessageBuildsMultimodalParts(t *testing.T) {
	extra := map[string]any{"request_id": "req-1"}
	message := newUserMessage("describe this", extra, []UserImage{
		{Name: "screen.png", Path: "/tmp/screen.png", MIMEType: "image/png", Base64Data: "cG5n"},
		{Name: "invalid", MIMEType: "image/png"},
	})

	if message.Role != schema.User || message.Content != "describe this" {
		t.Fatalf("message = %#v", message)
	}
	if len(message.UserInputMultiContent) != 2 {
		t.Fatalf("parts = %#v", message.UserInputMultiContent)
	}
	if message.UserInputMultiContent[0].Type != schema.ChatMessagePartTypeText ||
		message.UserInputMultiContent[0].Text != "describe this" {
		t.Fatalf("text part = %#v", message.UserInputMultiContent[0])
	}
	image := message.UserInputMultiContent[1]
	if image.Type != schema.ChatMessagePartTypeImageURL || image.Image == nil ||
		image.Image.Base64Data == nil || *image.Image.Base64Data != "cG5n" ||
		image.Image.MIMEType != "image/png" {
		t.Fatalf("image part = %#v", image)
	}
	if image.Extra["path"] != "/tmp/screen.png" || image.Extra["name"] != "screen.png" {
		t.Fatalf("image metadata = %#v", image.Extra)
	}

	extra["request_id"] = "mutated"
	if message.Extra["request_id"] != "req-1" {
		t.Fatal("message extra aliases caller metadata")
	}
}

func TestSubmitMessageWithImagesReachesModelAndHistory(t *testing.T) {
	chatModel := &captureInputModel{}
	engine := NewQueryEngine(QueryEngineConfig{
		ChatModel: chatModel, CWD: t.TempDir(), TranscriptDir: t.TempDir(), MaxTurns: 2,
	})
	t.Cleanup(engine.Close)
	events, _ := engine.SubmitMessageWithImages(context.Background(), "inspect", []UserImage{{
		Name: "screen.png", MIMEType: "image/png", Base64Data: "cG5n",
	}})
	for range events {
	}

	if len(chatModel.inputs) == 0 {
		t.Fatal("multimodal submit never reached the model")
	}
	var user *schema.Message
	for _, message := range chatModel.inputs[0] {
		if message.Role == schema.User && message.Content == "inspect" {
			user = message
			break
		}
	}
	if user == nil || len(user.UserInputMultiContent) != 2 || user.UserInputMultiContent[1].Image == nil {
		t.Fatalf("model user input = %#v", user)
	}
	messages := engine.GetMessages()
	if len(messages) < 2 || len(messages[0].UserInputMultiContent) != 2 {
		t.Fatalf("conversation history lost image parts: %#v", messages)
	}
}

func TestNewUserMessageKeepsTextOnlyShape(t *testing.T) {
	message := newUserMessage("plain", nil, nil)
	if len(message.UserInputMultiContent) != 0 || message.Content != "plain" {
		t.Fatalf("text-only message = %#v", message)
	}
}
