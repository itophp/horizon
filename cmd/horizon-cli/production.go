package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

const releaseMarker = ".horizon-production"
const releaseMarkerValue = "horizon"
const releaseAPIBinary = "horizon-api"

func isRelease(root string) bool {
	marker, err := os.ReadFile(filepath.Join(root, releaseMarker))
	return err == nil && strings.TrimSpace(string(marker)) == releaseMarkerValue
}

func productionRoot() string {
	binary, err := os.Executable()
	if err != nil {
		return ""
	}
	binary, err = filepath.EvalSymlinks(binary)
	if err != nil {
		return ""
	}
	root := filepath.Dir(binary)
	if isRelease(root) {
		return root
	}
	return ""
}

func productionCommand(root string, args []string) error {
	if len(args) == 0 || slices.Contains([]string{"help", "-h", "--help"}, args[0]) || slices.Equal(args, []string{"run", "--help"}) {
		fmt.Println("Usage: ./horizon-cli run")
		fmt.Println("Run the packaged API in the foreground using config.yaml.")
		fmt.Println("Migrate an older release once with ./horizon-cli config migrate.")
		return nil
	}
	if slices.Equal(args, []string{"config", "migrate"}) {
		return migrateLocalConfig(root)
	}
	if !slices.Equal(args, []string{"run"}) {
		return fmt.Errorf("usage: ./horizon-cli run")
	}
	return runRelease(root)
}

func (p project) runRelease() error {
	return runRelease(filepath.Join(p.root, "release"))
}

func runRelease(root string) error {
	if !isRelease(root) {
		return fmt.Errorf("no packaged API at %s; run ./horizon-cli build in the source checkout", root)
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return fmt.Errorf("the release is built for Linux x86_64; run it on the deployment server")
	}
	env, err := readReleaseConfig(filepath.Join(root, "config.yaml"))
	if err != nil {
		return err
	}
	backend := filepath.Join(root, "backend")
	cmd := exec.Command(filepath.Join(backend, "bin", releaseAPIBinary))
	cmd.Dir = backend
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(interrupt)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case sig := <-interrupt:
			_ = cmd.Process.Signal(sig)
		case <-done:
		}
	}()
	return cmd.Wait()
}
