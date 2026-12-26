package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
)

type serviceState struct {
	Service string `json:"service"`
	Status  string `json:"status"`
	PID     int    `json:"pid,omitempty"`
	Log     string `json:"log"`
}

type processIdentity struct {
	PID   int    `json:"pid"`
	Stamp string `json:"stamp"`
}

func selectServices(args []string) ([]string, error) {
	selected := []string{"backend", "frontend"}
	if len(args) > 1 || len(args) == 1 && !slices.Contains([]string{"all", "backend", "frontend"}, args[0]) {
		return nil, fmt.Errorf("expected all, frontend or backend")
	}
	if len(args) == 1 && args[0] != "all" {
		selected = args
	}
	return selected, nil
}

func developmentLock(root string) (func(), error) {
	dir := filepath.Join(root, ".local", "horizon-cli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return lockFile(filepath.Join(dir, "lock"))
}

func services(action string, args []string) error {
	selected, err := selectServices(args)
	if err != nil {
		return err
	}
	root, err := repositoryRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".local", "horizon-cli")
	unlock, err := developmentLock(root)
	if err != nil {
		return err
	}
	defer unlock()

	var problems []error
	if action == "start" {
		pending := []string{}
		for _, name := range selected {
			p, err := readProcess(dir, name)
			if err != nil {
				return err
			}
			if p.PID == 0 {
				pending = append(pending, name)
			}
		}
		if len(pending) > 0 {
			commands, err := prepareServices(root, pending)
			if err != nil {
				return err
			}
			if err := startPending(dir, pending, commands); err != nil {
				problems = append(problems, err)
			}
		}
	}

	if action == "stop" {
		for i := len(selected) - 1; i >= 0; i-- {
			name := selected[i]
			if err = stopService(dir, name); err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", name, err))
			}
		}
	}
	states := make([]serviceState, 0, len(selected))
	for _, name := range selected {
		state := serviceState{Service: name, Status: "stopped", Log: filepath.Join(dir, name+".log")}
		p, err := readProcess(dir, name)
		if err == nil && p.PID != 0 {
			state.Status, state.PID = "running", p.PID
			if name == "backend" {
				state.Status, err = backendStatus(dir)
			}
		}
		if err != nil {
			state.Status = "unknown"
			problems = append(problems, fmt.Errorf("%s: %w", name, err))
		}
		states = append(states, state)
	}
	return errors.Join(printJSON(states), errors.Join(problems...))
}

// Roll back only services created by this invocation. An existing frontend
// or backend belongs to the earlier start and keeps running.
func startPending(dir string, pending []string, commands map[string]*exec.Cmd) error {
	for i, name := range pending {
		if err := startService(dir, name, commands[name]); err != nil {
			result := fmt.Errorf("%s: %w", name, err)
			for j := i - 1; j >= 0; j-- {
				result = errors.Join(result, stopService(dir, pending[j]))
			}
			return result
		}
	}
	return nil
}

func backendStatus(dir string) (string, error) {
	if _, err := os.Stat(filepath.Join(dir, "api-ready")); err == nil {
		return "running", nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, "api-build-failed")); err == nil {
		return "build_failed", nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return "starting", nil
}

func clearBackendFiles(dir string) error {
	return errors.Join(
		removeDevFile(filepath.Join(dir, "api-ready")),
		removeDevFile(filepath.Join(dir, "api-build-failed")),
		removeDevFile(devExecutable(dir, 0)),
		removeDevFile(devExecutable(dir, 1)),
	)
}

func repositoryRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	binary, _ := os.Executable()
	for _, start := range []string{cwd, filepath.Dir(binary)} {
		for dir := start; ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, "cmd", "api", "main.go")); err == nil {
				if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
					return dir, nil
				}
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return "", fmt.Errorf("cannot locate the Horizon checkout")
}

func readProcess(dir, name string) (processIdentity, error) {
	var p processIdentity
	raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return processIdentity{}, err
	}
	stamp, err := processStamp(p.PID)
	if stamp == "" || stamp != p.Stamp {
		return processIdentity{}, err
	}
	return p, err
}

func startService(dir, name string, cmd *exec.Cmd) error {
	if name == "backend" {
		if err := clearBackendFiles(dir); err != nil {
			return err
		}
	}
	var p processIdentity
	logPath := filepath.Join(dir, name+".log")
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd, err = backgroundCommand(cmd)
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = log, log
	if err = cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	p.PID = cmd.Process.Pid
	statePath := filepath.Join(dir, name+".json")
	p.Stamp, err = processStamp(p.PID)
	if err != nil || p.Stamp == "" {
		_ = cmd.Process.Kill()
		return fmt.Errorf("process exited or could not be identified, see %s", logPath)
	}
	raw, err := json.Marshal(p)
	if err == nil {
		err = os.WriteFile(statePath+".tmp", raw, 0600)
	}
	if err == nil {
		err = os.Rename(statePath+".tmp", statePath)
	}
	if err != nil {
		_ = terminateProcess(p)
		return err
	}
	select {
	case err := <-exited:
		_ = os.Remove(statePath)
		return fmt.Errorf("process exited during startup (%v), see %s", err, logPath)
	case <-time.After(time.Second):
		return nil
	}
}

func stopService(dir, name string) error {
	p, err := readProcess(dir, name)
	if err != nil {
		return err
	}
	if p.PID != 0 {
		if err = terminateProcess(p); err != nil {
			return err
		}
	}
	if name == "backend" {
		if err := clearBackendFiles(dir); err != nil {
			return err
		}
	}
	err = os.Remove(filepath.Join(dir, name+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
