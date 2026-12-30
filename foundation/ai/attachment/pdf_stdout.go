//go:build !windows

package attachment

import (
	"context"
	"os/exec"
)

func pdfOutput(_ context.Context, cmd *exec.Cmd, cancel context.CancelFunc) ([]byte, error) {
	cmd.Args = append(cmd.Args, "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	result, readErr := readPDFText(stdout, cancel)
	if err := cmd.Wait(); err != nil {
		return nil, err
	}
	return result, readErr
}
