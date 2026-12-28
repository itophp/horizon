package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// The CLI starts this watcher as the backend service. Its children inherit
// the service job/process group and log handles across every rebuild.
func watchBackend() error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	p := project{root: root, env: &localEnvironment{}, out: terminalOutput()}
	return p.watchAPI(ctx)
}

func (p project) watchAPI(ctx context.Context) (result error) {
	addr := p.env.apiAddress()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("backend needs a free API address: %w", err)
	}
	if err := listener.Close(); err != nil {
		return err
	}
	dir := filepath.Join(p.root, ".local", "horizon-cli")
	ready := filepath.Join(dir, "api-ready")
	failed := filepath.Join(dir, "api-build-failed")
	var api, build *devProcess
	defer func() { result = errors.Join(result, build.stop(), api.stop()) }()

	// Two matching scans coalesce editor saves. A change during compilation
	// schedules a fresh build and prevents switching to a stale executable.
	var previous map[string]devFile
	dirty := true
	slot := 0
	scan := time.NewTicker(400 * time.Millisecond)
	defer scan.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-api.exited():
			return fmt.Errorf("API exited unexpectedly: %v", err)
		case err := <-build.exited():
			build = nil
			if err != nil {
				fmt.Fprintf(os.Stderr, "backend: API build failed (%v). Waiting for a source change.\n", err)
				if api == nil {
					if err := os.WriteFile(failed, []byte("build failed\n"), 0600); err != nil {
						return err
					}
				}
				continue
			}
			current, err := devInputs(p.root)
			if err != nil {
				return err
			}
			if dirty || !maps.Equal(previous, current) {
				previous, dirty = current, true
				continue
			}
			if err := removeDevFile(ready); err != nil {
				return err
			}
			if err := api.stop(); err != nil {
				return fmt.Errorf("stop previous API: %w", err)
			}
			cmd := p.command("foundation", devExecutable(dir, slot))
			cmd.Env = append(cmd.Env, "HORIZON_RUNTIME_DEV=true")
			api, err = startDevProcess(cmd)
			if err != nil {
				return fmt.Errorf("start API: %w", err)
			}
			if err := api.waitReady(ctx, addr, ready); err != nil {
				if errors.Is(err, context.Canceled) {
					return nil
				}
				return err
			}
			fmt.Fprintf(os.Stderr, "backend: API ready at http://%s\n", addr)
			slot = 1 - slot
		case <-scan.C:
			current, err := devInputs(p.root)
			if err != nil {
				return err
			}
			if !maps.Equal(previous, current) {
				previous, dirty = current, true
				continue
			}
			if !dirty || build != nil {
				continue
			}
			if err := removeDevFile(failed); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "backend: building API...")
			build, err = startDevProcess(p.goCommand("build", "-o", devExecutable(dir, slot), "../cmd/api"))
			if err != nil {
				return fmt.Errorf("start API build: %w", err)
			}
			dirty = false
		}
	}
}

// Windows can release a large executable's image mapping just after its
// supervising Job exits. Retry only that transient deletion error.
func removeDevFile(path string) error {
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if runtime.GOOS != "windows" || !errors.Is(err, fs.ErrPermission) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Alternate target paths so a running Windows executable is never overwritten.
func devExecutable(dir string, slot int) string {
	return filepath.Join(dir, executableName(fmt.Sprintf("api-%d", slot)))
}

type devFile struct {
	size, modified int64
}

func devInputs(root string) (map[string]devFile, error) {
	files := map[string]devFile{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			// Atomic editor saves can remove a file between ReadDir and Stat.
			return nil
		}
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if filepath.Dir(path) == root {
				switch name {
				case "applications", "deployment", "foundation", "internal", "cmd":
				default:
					return filepath.SkipDir
				}
			}
			if filepath.Dir(path) == filepath.Join(root, "cmd") && name != "api" ||
				strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go"):
		case name == "go.mod", name == "go.sum", name == "plugin.yaml", name == "legacy_page_layouts.json":
		case strings.HasSuffix(name, ".sql") && (filepath.Base(filepath.Dir(path)) == "migrations" || filepath.Dir(path) == filepath.Join(root, "deployment", "database")):
		default:
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		files[path] = devFile{info.Size(), info.ModTime().UnixNano()}
		return nil
	})
	return files, err
}

type devProcess struct {
	process *os.Process
	done    chan error
}

func startDevProcess(cmd *exec.Cmd) (*devProcess, error) {
	configureServiceChild(cmd)
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &devProcess{process: cmd.Process, done: make(chan error, 1)}
	go func() {
		p.done <- cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *devProcess) exited() <-chan error {
	if p == nil {
		return nil
	}
	return p.done
}

func (p *devProcess) stop() error {
	if p == nil {
		return nil
	}
	select {
	case <-p.done:
		return nil
	default:
	}
	if err := p.process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	<-p.done
	return nil
}

func (p *devProcess) waitReady(ctx context.Context, addr, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/health", nil)
	if err != nil {
		return err
	}
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	var last error
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for API at %s (%v): %w", addr, last, ctx.Err())
		case err := <-p.done:
			return fmt.Errorf("API exited before becoming ready: %v", err)
		case <-ticker.C:
			res, err := client.Do(req)
			if err != nil {
				last = err
				continue
			}
			res.Body.Close()
			if res.StatusCode != http.StatusOK {
				last = errors.New(res.Status)
				continue
			}
			return os.WriteFile(path, []byte(fmt.Sprintln(p.process.Pid)), 0600)
		}
	}
}
