package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func serviceTargets(action string, args []string) ([]string, time.Duration, error) {
	timeout := 2 * time.Minute
	var targets []string
	for i := 0; i < len(args); i++ {
		key, value, inline := strings.Cut(args[i], "=")
		if key != "--timeout" || action != "start" {
			targets = append(targets, args[i])
			continue
		}
		if !inline && i+1 < len(args) {
			i++
			value = args[i]
		}
		var err error
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return nil, 0, fmt.Errorf("--timeout requires a positive duration, e.g. 90s")
		}
	}
	selected, err := selectServices(targets)
	return selected, timeout, err
}

// Probe the listener we are about to start, never an existing server on that port.
func checkListener(address string) error {
	listener, err := net.Listen("tcp", address)
	if err == nil {
		return listener.Close()
	}
	if errors.Is(err, addressInUse) {
		_, port, _ := net.SplitHostPort(address)
		hint := "lsof -nP -iTCP:" + port + " -sTCP:LISTEN"
		if runtime.GOOS == "windows" {
			hint = "Get-NetTCPConnection -LocalPort " + port
		}
		return fmt.Errorf("%w\nInspect the existing listener with %s", err, hint)
	}
	return err
}

func probeURL(name, address string) string {
	host, port, _ := net.SplitHostPort(address)
	switch host {
	case "0.0.0.0":
		address = net.JoinHostPort("127.0.0.1", port)
	case "::":
		address = net.JoinHostPort("::1", port)
	}
	url := "http://" + address
	if name == "backend" {
		url += "/api/health"
	}
	return url
}

// Bypass proxy settings and redirects. A response from a different server
// cannot establish whether this development process has finished starting.
var localHTTP = &http.Client{
	Transport:     &http.Transport{DisableKeepAlives: true},
	Timeout:       time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func probeHTTP(ctx context.Context, name, address, startupLog string) error {
	if _, err := netip.ParseAddrPort(address); err != nil {
		return fmt.Errorf("invalid service address: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL(name, address), nil)
	if err != nil {
		return err
	}
	res, err := localHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	evidence := probeURL(name, address) + "/"
	if name == "backend" {
		var health struct {
			Status string `json:"status"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&health); err != nil || health.Status != "ok" {
			return errors.New("unexpected /api/health response (expected status ok)")
		}
		evidence = "request_id=" + res.Header.Get("X-Request-ID")
	}
	if startupLog != "" {
		// A different process can acquire a free port during go run. Correlate
		// the API request or Vite's bound URL with this new child's own log.
		log, err := recentLog(startupLog, name, 100)
		if err != nil {
			return err
		}
		if evidence == "request_id=" || !strings.Contains(log, evidence) {
			return errors.New("listener not yet confirmed by the new process")
		}
	}
	return nil
}

func startupExit(err error) error {
	if err == nil {
		return errors.New("process exited during startup (exit status 0)")
	}
	return fmt.Errorf("process exited during startup: %w", err)
}

func waitReady(ctx context.Context, name string, p processIdentity, exited <-chan error, timeout time.Duration, logPath string, out output) (result error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	if out.verbose && !out.json && !out.quiet {
		stream := make(chan error, 1)
		go func() { stream <- followStartup(ctx, logPath, name, out) }()
		defer func() { result = errors.Join(result, <-stream) }()
	}
	// Cancel first, then drain the last startup lines before returning.
	defer cancel()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	started := time.Now()
	nextNotice := 5 * time.Second
	var last string
	for {
		select {
		case err := <-exited:
			return startupExit(err)
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return fmt.Errorf("startup wait interrupted; check ./horizon-cli status %s: %w", name, ctx.Err())
			}
			return fmt.Errorf("HTTP readiness timed out after %s at %s%s\nCheck ./horizon-cli status %s or ./horizon-cli stop %s", timeout, probeURL(name, p.Address), last, name, name)
		case <-tick.C:
			// A compile error leaves the watcher alive to retry on the next
			// edit. Allow Vite to start, but never report HTTP readiness.
			if name == "backend" {
				status, err := backendStatus(filepath.Dir(logPath))
				if err != nil {
					return err
				}
				if status == "build_failed" {
					out.progress("  API build failed. Watching for changes. See ./horizon-cli logs backend")
					return nil
				}
			}
			err := probeHTTP(ctx, name, p.Address, logPath)
			if err == nil {
				stamp, err := processStamp(p.PID)
				if err != nil {
					return fmt.Errorf("checking process identity: %w", err)
				}
				if stamp != p.Stamp {
					select {
					case err := <-exited:
						return startupExit(err)
					case <-ctx.Done():
						return fmt.Errorf("process identity changed during startup: %w", ctx.Err())
					}
				}
				out.success("%s HTTP ready · %s (%s)", name, probeURL(name, p.Address), time.Since(started).Round(time.Millisecond))
				return nil
			}
			if ctx.Err() == nil {
				last = " (last probe: " + err.Error() + ")"
			}
			if elapsed := time.Since(started); elapsed >= nextNotice && !out.verbose {
				out.progress("  %s · waiting for HTTP (%s)…", name, elapsed.Round(time.Second))
				nextNotice += 5 * time.Second
			}
		}
	}
}
