package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var releaseArtifacts = []string{"backend/bin", "frontend", "horizon-cli", releaseMarker}

func (p project) buildRelease() error {
	if err := os.MkdirAll(filepath.Join(p.root, ".local"), 0700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(p.root, ".local", "horizon-release.lock"))
	if err != nil {
		return err
	}
	defer unlock()

	output := filepath.Join(p.root, "release")
	if err := checkReleaseDestination(output); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(p.root, ".horizon-release-")
	if err != nil {
		return err
	}
	keepStage := false
	defer func() {
		if !keepStage {
			os.RemoveAll(stage)
		}
	}()
	bin := filepath.Join(stage, "backend", "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		return err
	}
	goTemp := p.env.get("GOTMPDIR")
	if goTemp == "" {
		goTemp = filepath.Join(stage, "go-tmp")
		if err := os.Mkdir(goTemp, 0700); err != nil {
			return err
		}
	}
	for _, item := range []struct{ source, target string }{
		{"../cmd/api", filepath.Join(bin, releaseAPIBinary)},
		{"../cmd/horizon-cli", filepath.Join(stage, "horizon-cli")},
	} {
		// Keep Go's configured module cache, which may already hold the pinned toolchain.
		cmd := p.command("foundation", p.goExecutable("go"), "build", "-mod=readonly", "-trimpath", "-ldflags", "-s -w", "-o", item.target, item.source)
		cmd.Env = append(cmd.Env, "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOTMPDIR="+goTemp)
		if err := runChild(cmd); err != nil {
			return fmt.Errorf("build %s: %w", item.source, err)
		}
	}
	if err := buildReleaseFrontends(p.root, filepath.Join(stage, "frontend")); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, releaseMarker), []byte(releaseMarkerValue+"\n"), 0644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(output, "backend"), 0755); err != nil {
		return err
	}
	config := filepath.Join(output, "config.yaml")
	if _, err := os.Lstat(config); errors.Is(err, os.ErrNotExist) {
		if err := writeReleaseConfig(config); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := publishRelease(stage, output); err != nil {
		keepStage = true
		return fmt.Errorf("publish release (staging retained at %s): %w", stage, err)
	}
	fmt.Printf("Built Linux x86_64 release at %s\n", output)
	return nil
}

func checkReleaseDestination(output string) error {
	for _, path := range []string{output, filepath.Join(output, "backend")} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("release path is not a directory: %s", path)
		}
	}
	if isRelease(output) {
		return nil
	}
	for _, name := range releaseArtifacts {
		path := filepath.Join(output, name)
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("cannot replace an existing artifact outside a CLI-built release: %s", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Only managed build artifacts are replaced. Configuration and deployed data
// stay in place. A failed rename rolls back each artifact published so far.
func publishRelease(stage, output string) (err error) {
	backup, err := os.MkdirTemp(stage, "previous-")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(backup, "backend"), 0755); err != nil {
		return err
	}
	type published struct {
		name   string
		hadOld bool
		hasNew bool
	}
	var changes []published
	defer func() {
		if err == nil {
			return
		}
		for i := len(changes) - 1; i >= 0; i-- {
			change := changes[i]
			target := filepath.Join(output, change.name)
			if change.hasNew {
				err = errors.Join(err, os.Rename(target, filepath.Join(stage, change.name)))
			}
			if change.hadOld {
				err = errors.Join(err, os.Rename(filepath.Join(backup, change.name), target))
			}
		}
	}()
	for _, name := range releaseArtifacts {
		target := filepath.Join(output, name)
		moveErr := os.Rename(target, filepath.Join(backup, name))
		if moveErr != nil && !errors.Is(moveErr, os.ErrNotExist) {
			return moveErr
		}
		changes = append(changes, published{name: name, hadOld: moveErr == nil})
		if err := os.Rename(filepath.Join(stage, name), target); err != nil {
			return err
		}
		changes[len(changes)-1].hasNew = true
	}
	return nil
}
