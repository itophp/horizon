package attachment

import "github.com/cloudwego/eino/schema"

// UserMessage keeps the original order and sends bytes only as image parts.
func UserMessage(text string, images []Image) *schema.Message {
	if len(images) == 0 {
		return schema.UserMessage(text)
	}
	parts := make([]schema.MessageInputPart, 1, len(images)+1)
	parts[0] = schema.MessageInputPart{Type: schema.ChatMessagePartTypeText, Text: text}
	for i := range images {
		parts = append(parts, schema.MessageInputPart{
			Type: schema.ChatMessagePartTypeImageURL,
			Image: &schema.MessageInputImage{MessagePartCommon: schema.MessagePartCommon{
				MIMEType: images[i].MIME, Base64Data: &images[i].Content,
			}},
		})
	}
	return &schema.Message{Role: schema.User, UserInputMultiContent: parts}
}
