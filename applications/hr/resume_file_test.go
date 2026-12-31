package hr

import (
	"archive/zip"
	"bytes"
	"slices"
	"strings"
	"testing"

	"horizon/foundation/ai/attachment"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestExtractResumeFileRejectsInvalidUploads(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HORIZON_PDFTOPPM", "")
	for _, tc := range []struct {
		name  string
		data  []byte
		code  string
		issue string
	}{
		{"cv.png", nil, "invalid", "hrResumeFormat"},
		{"cv.pdf", make([]byte, attachment.MaxBytes+1), "invalid", "hrResumeSize"},
		{"cv.pdf", []byte("not a PDF"), attachment.Invalid, ""},
		{"cv.PDF", []byte("%PDF-1.4\n"), attachment.PDFUnavailable, ""},
		{"cv.docx", []byte("not a ZIP"), attachment.Invalid, ""},
	} {
		for _, field := range []string{"fileId", "content"} {
			source, err := extractResumeFile(t.Context(), tc.name, tc.data, field)
			if source.lines != nil || source.contacts != nil || source.pages != nil || c.Code(err) != tc.code {
				t.Errorf("%s (%s) expected %s without results, got %v", tc.name, field, tc.code, err)
			}
			if issue := c.IssueOf(err); tc.issue != "" && (issue == nil || issue.Reason != tc.issue || issue.Field != field) {
				t.Errorf("%s expected %s on %s, got %v", tc.name, tc.issue, field, err)
			}
		}
	}
}

func TestExtractResumeFileSeparatesLocalContacts(t *testing.T) {
	var body bytes.Buffer
	w := zip.NewWriter(&body)
	if _, err := w.Create("[Content_Types].xml"); err != nil {
		t.Fatal(err)
	}
	doc, err := w.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = doc.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
	<w:body><w:p><w:t>姓名 测试甲</w:t></w:p><w:p><w:t>电话 13800000001</w:t></w:p>
	<w:p><w:t>身份证 110101198001018888</w:t></w:p></w:body></w:document>`)); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	source, err := extractResumeFile(t.Context(), "简历.DOCX", body.Bytes(), "content")
	if err != nil || source.pages != nil || !slices.Contains(source.lines, "姓名 测试甲") || source.contacts["mobile"] != "13800000001" {
		t.Fatalf("unexpected resume extraction: %v", err)
	}
	if strings.ContainsAny(strings.Join(source.lines, ""), "0123456789身份证") {
		t.Fatal("private fields leaked into model input")
	}
}
