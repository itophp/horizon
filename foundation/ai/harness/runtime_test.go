package harness

import (
	"testing"

	"github.com/cloudwego/eino/schema"

	"horizon/foundation/ai/attachment"
)

func TestWorkbenchAttachmentMessage(t *testing.T) {
	const question = "Compare the two pages."
	images := []attachment.Image{
		{MIME: "image/jpeg", Content: "cGFnZTE="},
		{MIME: "image/jpeg", Content: "cGFnZTI="},
	}
	msg := attachmentMessage(question, "", images)
	parts := msg.UserInputMultiContent
	if !hasImage(msg) || msg.Role != schema.User || msg.Content != "" || len(parts) != 3 ||
		parts[0].Type != schema.ChatMessagePartTypeText || parts[0].Text != question {
		t.Fatal("expected the question followed by both page images, without inline document text")
	}
	for i, want := range images {
		part := parts[i+1]
		if part.Type != schema.ChatMessagePartTypeImageURL || part.Text != "" || part.Image == nil ||
			part.Image.MIMEType != want.MIME || part.Image.Base64Data == nil || *part.Image.Base64Data != want.Content {
			t.Fatalf("missing or reordered page %d", i+1)
		}
	}
	text := attachmentMessage(question, "first\nsecond", nil)
	if hasImage(text) || len(text.UserInputMultiContent) != 0 ||
		text.Content != question+"\n\n<attached_document>\nfirst\nsecond\n</attached_document>" {
		t.Fatal("text attachments must stay inside the document boundary")
	}
}
