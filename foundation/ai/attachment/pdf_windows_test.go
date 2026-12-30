package attachment

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWindowsPDFOutput(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"limit", "oversized", "partial", "no-output", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestPDFWriterProcess$", "--", mode)
			if mode == "canceled" {
				cancel()
			}
			result, err := pdfOutput(ctx, cmd, cancel)
			if mode == "limit" {
				if err != nil || string(result) != strings.Repeat("x", maxTextBytes) {
					t.Fatalf("unexpected output: %d bytes, %v", len(result), err)
				}
			} else if err == nil || len(result) != 0 {
				t.Fatalf("expected failure without partial output, got %d bytes, %v", len(result), err)
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Fatal("conversion did not release its output before timeout")
			}
			name := cmd.Args[len(cmd.Args)-1]
			if !strings.HasPrefix(name, `\\.\pipe\pdf-`) {
				t.Fatal("expected a temporary named pipe")
			}
			f, err := os.OpenFile(name, os.O_WRONLY, 0)
			if err == nil {
				f.Close()
			}
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("output pipe was not released: %v", err)
			}
		})
	}
}

// Run as a subprocess so the error, termination and cleanup paths do not
// depend on a particular installed PDF converter.
func TestPDFWriterProcess(t *testing.T) {
	args := os.Args
	if len(args) < 4 || args[len(args)-3] != "--" || !strings.HasPrefix(args[len(args)-1], `\\.\pipe\pdf-`) {
		return
	}
	mode, name := args[len(args)-2], args[len(args)-1]
	if mode == "no-output" {
		return
	}
	f, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	size := maxTextBytes
	if mode == "oversized" {
		size = maxTextBytes * 8
	}
	if _, err = f.WriteString(strings.Repeat("x", size)); err != nil {
		t.Fatal(err)
	}
	if mode == "partial" {
		os.Exit(1)
	}
}
