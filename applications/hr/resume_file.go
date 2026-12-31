package hr

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"strings"

	"horizon/foundation/ai/attachment"
	c "horizon/foundation/kernel/capability/contracts"
)

type resumeSource struct {
	lines    []string
	contacts object
	pages    []attachment.Image
}

// New and archived files use the same converter. Only DOCX has locally
// extracted text and contacts. PDF pages stay separate until HR selects them.
func extractResumeFile(ctx context.Context, name string, data []byte, field string) (resumeSource, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".pdf" && ext != ".docx" {
		return resumeSource{}, c.Invalid("hrResumeFormat", field, "")
	}
	if len(data) > attachment.MaxBytes {
		return resumeSource{}, c.Invalid("hrResumeSize", field, "")
	}
	text, pages, err := attachment.Read(ctx, attachment.Upload{Name: name, Content: base64.StdEncoding.EncodeToString(data)})
	if err != nil {
		return resumeSource{}, err
	}
	if len(pages) > 0 {
		return resumeSource{pages: pages, contacts: object{}}, nil
	}
	lines, contacts := resumeText(text)
	if len(lines) == 0 {
		return resumeSource{}, c.Invalid("hrResumeEmpty", field, "")
	}
	return resumeSource{lines: lines, contacts: contacts}, nil
}
