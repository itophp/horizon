package attachment

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"horizon/foundation/kernel/capability/contracts"
)

const PDFUnavailable = "ai_pdf_unavailable"

// Bound expansion independently of the compressed PDF, just as for workbooks.
const maxRenderedBytes = 16 << 20

func pdfImages(ctx context.Context, raw []byte) ([]Image, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tool := os.Getenv("HORIZON_PDFTOPPM")
	if tool == "" {
		tool = "pdftoppm"
	} else if !filepath.IsAbs(tool) {
		return nil, contracts.Problem(PDFUnavailable)
	}
	// With no output prefix Poppler writes one complete JPEG per page to
	// stdout. Never pass an upload name to the process or create page files.
	cmd := exec.CommandContext(ctx, tool, "-scale-to", "1600", "-jpeg", "-jpegopt", "quality=88", "-")
	cmd.Stdin = bytes.NewReader(raw)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
			return nil, contracts.Problem(PDFUnavailable)
		}
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, maxRenderedBytes+1))
	if readErr != nil || len(data) > maxRenderedBytes {
		cancel()
	}
	if err = cmd.Wait(); err != nil || readErr != nil || len(data) > maxRenderedBytes || ctx.Err() != nil {
		return nil, contracts.Problem(Invalid)
	}
	return decodePDFPages(ctx, data)
}

func decodePDFPages(ctx context.Context, data []byte) ([]Image, error) {
	var pages []Image
	// The converter emits JFIF without source metadata. JPEG byte stuffing
	// reserves FF D9 for end-of-image. Reject incomplete output as a unit.
	for len(data) > 0 {
		end := bytes.Index(data, []byte{0xff, 0xd9})
		if end < 0 || ctx.Err() != nil {
			return nil, contracts.Problem(Invalid)
		}
		frame := data[:end+2]
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(frame))
		if err != nil || cfg.Width > 1600 || cfg.Height > 1600 {
			return nil, contracts.Problem(Invalid)
		}
		pages = append(pages, Image{MIME: "image/jpeg", Content: base64.StdEncoding.EncodeToString(frame)})
		data = data[end+2:]
	}
	if len(pages) == 0 {
		return nil, contracts.Problem(Invalid)
	}
	return pages, nil
}
