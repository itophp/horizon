package harness

import (
	"slices"

	"github.com/cloudwego/eino/schema"
	"horizon/foundation/ai/attachment"
)

func attachmentMessage(question, document string, images []attachment.Image) *schema.Message {
	if document != "" {
		question += "\n\n<attached_document>\n" + document + "\n</attached_document>"
	}
	return attachment.UserMessage(question, images)
}

func hasImage(message *schema.Message) bool {
	return message != nil && slices.ContainsFunc(message.UserInputMultiContent, func(part schema.MessageInputPart) bool {
		return part.Type == schema.ChatMessagePartTypeImageURL
	})
}
