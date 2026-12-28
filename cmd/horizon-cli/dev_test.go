package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// On Windows backgroundCommand re-executes the same binary to own a Job.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && (os.Args[1] == "_supervise" || os.Args[1] == "_watch-api") {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestDevelopmentCommands(t *testing.T) {
	commands := projectCommandNames(projectTasks)
	for _, name := range []string{"start", "stop", "status"} {
		if !slices.Contains(commands, name) {
			t.Errorf("service command missing from inventory: %s", name)
		}
	}
	for _, name := range []string{"dev", "dev-api", "dev-all", "restart"} {
		if slices.Contains(commands, name) || run([]string{name, "--help"}) == nil {
			t.Errorf("obsolete development command %q is still registered", name)
		}
	}
	if _, err := selectServices([]string{"unrelated"}); err == nil {
		t.Fatal("unknown service target accepted")
	}
}

func TestDevInputs(t *testing.T) {
	root := t.TempDir()
	want := []string{"go.mod", "go.sum", "cmd/api/main.go", "applications/mail/plugin.yaml",
		"applications/mail/migrations/1.sql", "foundation/kernel/api.go", "deployment/database/init.sql",
		"deployment/legacy_page_layouts.json", "internal/repository/dbgen/models.go"}
	ignored := []string{"apps/web/src/foo.tsx", "cmd/horizon-cli/dev.go", "cmd/api/main_test.go",
		"applications/mail/query/input.sql", ".local/horizon-cli/api-ready", "foundation/.local/upload.go",
		"applications/projects/testdata/sample.go", ".tools/gomod/source.go"}
	for _, name := range append(want, ignored...) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("a"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := devInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range want {
		if _, ok := got[filepath.Join(root, name)]; !ok {
			t.Errorf("missing input %s", name)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("unexpected inputs: %v", got)
	}
}

func TestWatcherDoesNotAdoptExternalAPI(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	addr := listener.Addr().String()
	t.Setenv("API_ADDR", addr)
	p := project{root: t.TempDir(), env: &localEnvironment{}}
	if err := p.watchAPI(t.Context()); err == nil || !strings.Contains(err.Error(), addr) {
		t.Fatalf("expected a port conflict, got %v", err)
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func devTestAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func TestDevViteFixture(t *testing.T) {
	addr := os.Getenv("HORIZON_TEST_VITE")
	if addr == "" {
		return
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.WriteFile("vite", []byte(listener.Addr().String()+"\n"+os.Getenv("HORIZON_DEV_READY_FILE")), 0600); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(os.Stdout, "test Vite ready at http://"+listener.Addr().String()+"/")
	t.Fatal(http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, os.Getpid())
	})))
}

func viteFixture(t *testing.T, dir, ready string) serviceCommand {
	t.Helper()
	addr := devTestAddress(t)
	service := exec.Command(os.Args[0], "-test.run=^TestDevViteFixture$")
	service.Dir = dir
	service.Env = append(os.Environ(), "HORIZON_TEST_VITE="+addr, "HORIZON_DEV_READY_FILE="+ready)
	return serviceCommand{service, addr}
}

func TestStartFailureStopsOnlyNewServices(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() {
		if err := stopService(dir, "frontend"); err != nil {
			t.Error(err)
		}
	})
	err := startPending(t.Context(), dir, []string{"frontend", "backend"}, map[string]serviceCommand{
		"frontend": viteFixture(t, dir, ""),
		"backend":  {exec.Command(filepath.Join(dir, "missing-executable")), devTestAddress(t)},
	}, 15*time.Second, terminalOutput())
	if err == nil || !strings.Contains(err.Error(), "backend") {
		t.Fatalf("expected failure to start the second service, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "frontend.json")); !os.IsNotExist(err) {
		t.Fatalf("frontend still registered: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "vite"))
	if err != nil {
		t.Fatal(err)
	}
	addr, _, _ := strings.Cut(string(raw), "\n")
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal("first service left its port occupied", err)
	}
	listener.Close()
}

func TestBackgroundReload(t *testing.T) {
	// A tiny local Go module exercises the real compiler, HTTP readiness,
	// process isolation and cleanup without touching a database or checkout.
	root := t.TempDir()
	for _, dir := range []string{"foundation", "cmd/api", ".local/horizon-cli"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/dev\n\ngo 1.27.0\n")
	write("cmd/api/plugin.yaml", "first")
	const source = `package main
import ("fmt";"net/http";"os";_ "embed")
//go:embed plugin.yaml
var version string
func main() {
  http.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("X-Request-ID", "fixture")
    fmt.Println("request_id=fixture")
    fmt.Fprint(w, "{\"status\":\"ok\"}")
  })
  http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprintf(w,"%s/%s/%d", version, os.Getenv("HORIZON_RUNTIME_DEV"), os.Getpid())
  })
  panic(http.ListenAndServe(os.Getenv("API_ADDR"),nil))
}
`
	write("cmd/api/main.go", "invalid Go")
	addr := devTestAddress(t)
	t.Setenv("API_ADDR", addr)
	t.Setenv("HORIZON_RUNTIME_DEV", "false")
	if os.Getenv("GOCACHE") == "" {
		cache, err := exec.Command("go", "env", "GOCACHE").Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("GOCACHE", strings.TrimSpace(string(cache)))
	}
	t.Chdir(root)
	dir := filepath.Join(root, ".local", "horizon-cli")
	ready := filepath.Join(dir, "api-ready")
	log := filepath.Join(dir, "backend.log")
	// Use the real launch commands without contacting any database.
	env := &localEnvironment{}
	t.Setenv("DATABASE_URL", "")
	t.Setenv("REDIS_URL", "")
	out := terminalOutput()
	cmds, _ := env.inspect(root, []string{"backend"}, out)
	cmds["frontend"] = viteFixture(t, root, ready)
	both := []string{"backend", "frontend"}
	t.Cleanup(func() {
		for _, name := range both {
			if err := stopService(dir, name); err != nil {
				t.Error(err)
			}
		}
	})
	if err := startPending(t.Context(), dir, both, cmds, 2*time.Minute, out); !errors.Is(err, errBuildFailed) {
		t.Fatalf("expected initial build failure with the watcher alive, got %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	read := func(path string) string {
		b, _ := os.ReadFile(path)
		return string(b)
	}
	get := func(addr string) string {
		client := http.Client{Timeout: time.Second}
		res, err := client.Get("http://" + addr + "/")
		if err != nil {
			return ""
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	wait := func(reason string, check func() bool) {
		t.Helper()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				if check() {
					return
				}
			case <-ctx.Done():
				t.Fatalf("timeout waiting for %s\n%s", reason, read(log))
			}
		}
	}
	wait("initial failed build", func() bool {
		status, err := backendStatus(dir)
		return err == nil && status == "build_failed"
	})
	webAddr, marker, ok := strings.Cut(read(filepath.Join(root, "vite")), "\n")
	if !ok || marker != ready || read(ready) != "" {
		t.Fatal("Vite and watcher should share a marker that only appears after a successful build")
	}
	backend, err := readProcess(dir, "backend")
	if err != nil || backend.PID == 0 {
		t.Fatal("missing watcher", err)
	}
	// There is no configured database here. A duplicate start must not even
	// prepare another backend or frontend.
	if err := services(t.Context(), "start", nil, out); err != nil {
		t.Fatal(err)
	}
	if current, err := readProcess(dir, "backend"); err != nil || current != backend {
		t.Fatal("duplicate start replaced the backend watcher", err)
	}
	write("cmd/api/main.go", source)
	wait("first API", func() bool {
		status, err := backendStatus(dir)
		return err == nil && status == "running" && strings.HasPrefix(get(addr), "first/true/")
	})
	before, web, stamp := get(addr), get(webAddr), read(ready)
	if web == "" {
		t.Fatal("Vite not running")
	}
	write("cmd/api/main.go", "invalid Go")
	wait("build failure", func() bool { return strings.Count(read(log), "API build failed") >= 2 })
	if get(addr) != before || get(webAddr) != web || read(ready) != stamp {
		t.Fatal("failed build must keep both processes and not notify Vite")
	}
	write("cmd/api/main.go", source)
	write("cmd/api/plugin.yaml", "second")
	wait("new API", func() bool {
		next := read(ready)
		return next != "" && next != stamp && strings.HasPrefix(get(addr), "second/true/")
	})
	if get(webAddr) != web || os.Getenv("HORIZON_RUNTIME_DEV") != "false" {
		t.Fatal("reload replaced Vite or modified the parent environment")
	}
	if err := services(t.Context(), "stop", []string{"backend"}, out); err != nil {
		t.Fatal(err)
	}
	if get(addr) != "" || get(webAddr) != web || read(ready) != "" {
		t.Fatal("stopping the API should clean its marker and leave the frontend alone")
	}
	if err := services(t.Context(), "stop", nil, out); err != nil {
		t.Fatal(err)
	}
	if get(webAddr) != "" {
		t.Fatal("stop left a service running")
	}
	for _, file := range []string{"backend.json", "frontend.json", "api-ready", "api-build-failed", executableName("api-0"), executableName("api-1")} {
		if _, err := os.Stat(filepath.Join(dir, file)); !os.IsNotExist(err) {
			t.Errorf("unexpected leftover %s: %v", file, err)
		}
	}
	if read(log) == "" || read(filepath.Join(dir, "frontend.log")) == "" {
		t.Fatal("stop must preserve the service logs")
	}
}
