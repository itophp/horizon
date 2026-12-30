package attachment

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"

	"horizon/foundation/kernel/capability/contracts"
)

const PDFUnavailable = "ai_pdf_unavailable"

func pdfText(ctx context.Context, raw []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pdftotext", "-enc", "UTF-8", "-")
	cmd.Stdin = bytes.NewReader(raw)
	if errors.Is(cmd.Err, exec.ErrNotFound) {
		return "", contracts.Problem(PDFUnavailable)
	}
	result, err := pdfOutput(ctx, cmd, cancel)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(result), "\f", "\n"), nil
}

func readPDFText(r io.Reader, cancel context.CancelFunc) ([]byte, error) {
	result, err := io.ReadAll(io.LimitReader(r, maxTextBytes+1))
	if err != nil || len(result) > maxTextBytes {
		cancel()
		return nil, contracts.Problem(Invalid)
	}
	return result, nil
}
