package attachment

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Poppler on Windows can exit successfully with empty stdout. Give it an
// explicit, single-use output path without ever writing plaintext to disk.
func pdfOutput(ctx context.Context, cmd *exec.Cmd, cancel context.CancelFunc) ([]byte, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	name := `\\.\pipe\pdf-` + rand.Text()
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(event)
	pipe, err := windows.CreateNamedPipe(path,
		windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 0, maxTextBytes+1, 0, &sa)
	if err != nil {
		return nil, err
	}
	connect := windows.Overlapped{HEvent: event}
	if err = windows.ConnectNamedPipe(pipe, &connect); err != windows.ERROR_IO_PENDING {
		windows.CloseHandle(pipe)
		return nil, errors.New("could not reserve PDF output pipe")
	}
	cmd.Args = append(cmd.Args, name)
	done := make(chan error, 1)
	go func() {
		runErr := cmd.Run()
		// A corrupt PDF or canceled process can exit before opening the output.
		// Cancel just the pending connection, never an in-progress text read.
		if err := windows.CancelIoEx(pipe, &connect); err != nil && err != windows.ERROR_NOT_FOUND {
			runErr = errors.Join(runErr, err)
		}
		done <- runErr
	}()
	var transferred uint32
	if err = windows.GetOverlappedResult(pipe, &connect, &transferred, true); err != nil {
		cancel()
		runErr := <-done
		windows.CloseHandle(pipe)
		return nil, errors.Join(runErr, err)
	}
	output := os.NewFile(uintptr(pipe), name)
	defer output.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err = output.SetReadDeadline(deadline); err != nil {
			cancel()
			return nil, errors.Join(err, <-done)
		}
	}
	result, readErr := readPDFText(output, cancel)
	if err = <-done; err != nil {
		return nil, err
	}
	return result, readErr
}
