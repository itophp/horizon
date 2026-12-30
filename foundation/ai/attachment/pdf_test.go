package attachment

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

// First page has live text. The second consists solely of an embedded blue raster.
func samplePDF() Upload {
	content := "1 0 0 rg 0 0 240 160 re f 0 0 0 rg BT /F1 12 Tf 30 100 Td (Revenue in July was 420.) Tj ET\n"
	scan := "q 240 0 0 160 0 0 cm /Scan Do Q\n"
	objects := []string{
		"<</Type /Catalog /Pages 2 0 R>>",
		"<</Type /Pages /Kids [3 0 R 6 0 R] /Count 2>>",
		"<</Type /Page /Parent 2 0 R /MediaBox [0 0 240 160] /Contents 4 0 R /Resources <</Font <</F1 5 0 R>>>>>>",
		fmt.Sprintf("<</Length %d>>\nstream\n%sendstream", len(content), content),
		"<</Type /Font /Subtype /Type1 /BaseFont /Helvetica>>",
		"<</Type /Page /Parent 2 0 R /MediaBox [0 0 240 160] /Contents 7 0 R /Resources <</XObject <</Scan 8 0 R>>>>>>",
		fmt.Sprintf("<</Length %d>>\nstream\n%sendstream", len(scan), scan),
		"<</Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length 3>>\nstream\n\x00\x00\xff\nendstream",
	}
	var pdf strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<</Size %d /Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return Upload{Name: "report.PDF", Content: base64.StdEncoding.EncodeToString([]byte(pdf.String()))}
}

func TestReadPDFPages(t *testing.T) {
	if os.Getenv("HORIZON_PDFTOPPM") == "" {
		if _, err := exec.LookPath("pdftoppm"); err != nil {
			t.Skip("pdftoppm is not installed")
		}
	}
	document, pages, err := Read(t.Context(), samplePDF())
	if err != nil || document != "" || len(pages) != 2 {
		t.Fatalf("PDF produced %d chars, %d pages: %v", len(document), len(pages), err)
	}
	for i, page := range pages {
		raw, err := base64.StdEncoding.DecodeString(page.Content)
		if err != nil || page.MIME != "image/jpeg" {
			t.Fatal("unexpected page encoding")
		}
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil || img.Bounds().Dx() != 1600 {
			t.Fatalf("page %d: %v", i, err)
		}
		r, _, b, _ := img.At(50, 50).RGBA()
		if (i == 0 && r <= b) || (i == 1 && b <= r) {
			t.Fatalf("wrong image on page %d", i+1)
		}
	}
	invalid := Upload{Name: "broken.pdf", Content: base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\nbad"))}
	if _, pages, err := Read(t.Context(), invalid); pages != nil || contracts.Code(err) != Invalid {
		t.Fatal("corrupt PDF accepted")
	}
}

func TestPDFToolUnavailable(t *testing.T) {
	for _, tool := range []string{"", filepath.Join(t.TempDir(), "missing.exe"), "./untrusted"} {
		t.Setenv("HORIZON_PDFTOPPM", tool)
		if tool == "" {
			t.Setenv("PATH", t.TempDir())
		}
		if _, pages, err := Read(t.Context(), samplePDF()); pages != nil || contracts.Code(err) != PDFUnavailable {
			t.Fatalf("missing converter: %v", err)
		}
	}
}

func TestPDFDoesNotReturnPartialOutput(t *testing.T) {
	var frame bytes.Buffer
	if err := jpeg.Encode(&frame, image.NewGray(image.Rect(0, 0, 10, 10)), nil); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{nil, []byte("bad\xff\xd9"), append(bytes.Clone(frame.Bytes()), frame.Bytes()[:20]...)} {
		if pages, err := decodePDFPages(t.Context(), data); pages != nil || contracts.Code(err) != Invalid {
			t.Fatal("incomplete conversion accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if pages, err := decodePDFPages(ctx, frame.Bytes()); err == nil || pages != nil {
		t.Fatal("canceled conversion accepted")
	}
}
