package hr

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"strings"

	"horizon/foundation/ai/attachment"
	c "horizon/foundation/kernel/capability/contracts"
)

// New uploads and archived originals share the same extraction and redaction rules.
func extractResumeFile(ctx context.Context, name string, data []byte, field string) ([]string, object, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".pdf" && ext != ".docx" {
		return nil, nil, c.Invalid("hrResumeFormat", field, "")
	}
	if len(data) > attachment.MaxBytes {
		return nil, nil, c.Invalid("hrResumeSize", field, "")
	}
	text, _, err := attachment.Read(ctx, attachment.Upload{Name: name, Content: base64.StdEncoding.EncodeToString(data)})
	if err != nil {
		return nil, nil, err
	}
	lines, contacts := resumeText(text)
	if len(lines) == 0 {
		return nil, nil, c.Invalid("hrResumeEmpty", field, "")
	}
	return lines, contacts, nil
}
