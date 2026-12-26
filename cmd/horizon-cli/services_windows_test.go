package main

import (
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestBackgroundServiceWindowFlags(t *testing.T) {
	child := exec.Command(os.Args[0], "-test.run=^TestDevViteFixture$")
	supervisor, err := backgroundCommand(child)
	if err != nil {
		t.Fatal(err)
	}
	if a := supervisor.SysProcAttr; a == nil || !a.HideWindow || a.CreationFlags&windows.DETACHED_PROCESS == 0 {
		t.Fatal("the supervisor must detach from the launching terminal")
	}
	configureServiceChild(child)
	// Windows ignores CREATE_NO_WINDOW if either of these flags is present.
	const conflicting = windows.DETACHED_PROCESS | windows.CREATE_NEW_CONSOLE
	if a := child.SysProcAttr; a == nil || !a.HideWindow || a.CreationFlags&windows.CREATE_NO_WINDOW == 0 || a.CreationFlags&conflicting != 0 {
		t.Fatal("every service and build must start without creating a visible console")
	}
}
