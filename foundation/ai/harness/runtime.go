package harness

import (
	"slices"

	"github.com/cloudwego/eino/schema"
	"horizon/foundation/ai/attachment"
)

func attachmentMessage(question, document string, image *attachment.Image) *schema.Message {
	if image == nil {
		return schema.UserMessage(question + "\n\n<attached_document>\n" + document + "\n</attached_document>")
	}
	return &schema.Message{
		Role: schema.User,
		UserInputMultiContent: []schema.MessageInputPart{
			{Type: schema.ChatMessagePartTypeText, Text: question},
			{Type: schema.ChatMessagePartTypeImageURL, Image: &schema.MessageInputImage{
				MessagePartCommon: schema.MessagePartCommon{MIMEType: image.MIME, Base64Data: &image.Content},
			}},
		},
	}
}

func hasImage(message *schema.Message) bool {
	return message != nil && slices.ContainsFunc(message.UserInputMultiContent, func(part schema.MessageInputPart) bool {
		return part.Type == schema.ChatMessagePartTypeImageURL
	})
}
