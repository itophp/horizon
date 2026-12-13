package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"time"
)

type serviceState struct {
	address, http string
	started       time.Time
	Service       string `json:"service"`
	Status        string `json:"status"`
	PID           int    `json:"pid,omitempty"`
	Log           string `json:"log"`
}

type processIdentity struct {
	Address string    `json:"address"`
	Started time.Time `json:"started"`
	PID     int       `json:"pid"`
	Stamp   string    `json:"stamp"`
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

func services(ctx context.Context, action string, args []string, out output) error {
	begin := time.Now()
	selected, timeout, err := serviceTargets(action, args)
	if err != nil {
		return err
	}
	root, err := repositoryRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".local", "horizon-cli")
	// Status reads atomically replaced records even during a long build.
	if action != "status" {
		unlock, err := developmentLock(root)
		if err != nil {
			return err
		}
		defer unlock()
	}

	var commands map[string]serviceCommand
	if action == "start" || action == "restart" {
		pending := []string{}
		for _, name := range selected {
			p, err := readProcess(dir, name)
			if err != nil {
				return err
			}
			if action == "restart" || p.PID == 0 {
				pending = append(pending, name)
			}
		}
		if len(pending) > 0 {
			commands, err = prepareServices(root, pending, out)
			if err != nil {
				return fmt.Errorf("%s preflight failed; no services were stopped or started: %w", action, err)
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	var problems []error
	if action == "stop" || action == "restart" {
		for i := len(selected) - 1; i >= 0; i-- {
			name := selected[i]
			out.progress("Stopping %s…", name)
			if err = stopService(dir, name); err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", name, err))
			} else {
				out.success("%s stopped", name)
			}
		}
	}
	starting := action == "start" || action == "restart"
	failed := map[string]bool{}
	if starting && len(problems) == 0 {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
		for _, name := range selected {
			if ctx.Err() != nil {
				problems = append(problems, ctx.Err())
				break
			}
			command, pending := commands[name]
			if !pending {
				out.progress("  %s already running", name)
				continue
			}
			started := time.Now()
			if err = startService(ctx, dir, name, command, timeout, out); err != nil {
				failed[name] = true
				out.progress("%s %s failed after %s", out.style("31", "✗"), name, time.Since(started).Round(time.Millisecond))
				problems = append(problems, fmt.Errorf("%s: %w", name, err))
			} else {
				out.success("%s HTTP ready · %s (%s)", name, probeURL(name, command.address), time.Since(started).Round(time.Millisecond))
			}
		}
	}
	states := make([]serviceState, 0, len(selected))
	for _, name := range selected {
		state := serviceState{Service: name, Status: "stopped", Log: filepath.Join(dir, name+".log")}
		p, err := readProcess(dir, name)
		switch {
		case err != nil:
			state.Status = "unknown"
			problems = append(problems, fmt.Errorf("%s: %w", name, err))
		case p.PID == 0:
			if starting && !failed[name] && len(problems) == 0 {
				problems = append(problems, fmt.Errorf("%s stopped before startup completed; run ./horizon-cli logs %s", name, name))
			}
		default:
			state.Status, state.PID = "running", p.PID
			state.address, state.started = p.Address, p.Started
			_, launched := commands[name]
			switch {
			case failed[name]:
				state.http = "Unconfirmed"
			case launched && len(problems) == 0:
				state.http = "Ready"
			case p.Address != "" && (starting || !out.json && !out.piped):
				state.http = "Ready"
				if err := probeHTTP(ctx, name, p.Address, ""); err != nil {
					state.http = "Unavailable"
					if starting && !launched {
						problems = append(problems, fmt.Errorf("%s already running but HTTP check failed: %w; run ./horizon-cli logs %s", name, err, name))
					} else if out.verbose {
						out.progress("  %s: %s", name, redact(err.Error()))
					}
				}
			}
		}
		states = append(states, state)
	}
	return errors.Join(out.serviceTable(states, time.Since(begin), action), errors.Join(problems...))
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

func startService(ctx context.Context, dir, name string, service serviceCommand, timeout time.Duration, out output) error {
	out.progress("Starting %s on %s…", name, service.address)
	if err := checkListener(service.address); err != nil {
		return err
	}
	cmd, err := backgroundCommand(service.cmd)
	if err != nil {
		return err
	}
	log, err := openServiceLog(dir, name)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("starting process: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	p := processIdentity{PID: cmd.Process.Pid, Address: service.address, Started: time.Now()}
	statePath := filepath.Join(dir, name+".json")
	p.Stamp, err = processStamp(p.PID)
	if err != nil {
		return errors.Join(fmt.Errorf("identifying process %d: %w", p.PID, err), cmd.Process.Kill())
	}
	if p.Stamp == "" {
		select {
		case exitErr := <-exited:
			return startupDiagnostic(log.Name(), name, startupExit(exitErr))
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(timeout):
			return errors.Join(errors.New("cannot identify new process"), cmd.Process.Kill())
		}
	}
	raw, err := json.Marshal(p)
	if err == nil {
		err = os.WriteFile(statePath+".tmp", raw, 0600)
	}
	if err == nil {
		err = os.Rename(statePath+".tmp", statePath)
	}
	if err != nil {
		return errors.Join(err, terminateProcess(p))
	}
	if name == "backend" {
		out.progress("  Compiling and initializing Go API · PID %d", p.PID)
	}
	out.progress("  Waiting for %s…", probeURL(name, p.Address))
	err = waitReady(ctx, name, p, exited, timeout, log.Name(), out)
	if err == nil {
		return nil
	}
	// A timeout may leave a slow build running. Keep its identity so the
	// developer can still inspect or stop it with the normal commands.
	current, readErr := readProcess(dir, name)
	if readErr == nil && current.PID == 0 {
		readErr = os.Remove(statePath)
	}
	return errors.Join(startupDiagnostic(log.Name(), name, err), readErr)
}

func startupDiagnostic(path, name string, cause error) error {
	lines, err := recentLog(path, name, 20)
	details := ""
	if lines != "" {
		details = "\nRecent startup logs\n" + lines
	}
	return errors.Join(fmt.Errorf("%w%s\nFull logs: ./horizon-cli logs %s --tail 100 (%s)", cause, details, name, path), err)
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
	err = os.Remove(filepath.Join(dir, name+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
