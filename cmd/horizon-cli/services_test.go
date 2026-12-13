package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestServiceOutput(t *testing.T) {
	states := []serviceState{{Service: "backend", Status: "running", PID: 9, Log: "backend.log", address: "127.0.0.1:8080", http: "Ready", started: time.Now()}, {Service: "frontend", Status: "stopped", Log: "frontend.log"}}
	var stdout, stderr bytes.Buffer
	out := output{stdout: &stdout, stderr: &stderr, color: true}
	out.option("--no-color")
	out.success("started")
	if err := out.serviceTable(states, time.Second, "start"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout.String()+stderr.String(), "\x1b") || !strings.Contains(stdout.String(), "Ready") || !strings.Contains(stdout.String(), "http://127.0.0.1:8080") || !strings.Contains(stderr.String(), "started") {
		t.Fatal(stdout.String(), stderr.String())
	}
	for _, piped := range []bool{true, false} {
		stdout.Reset()
		stderr.Reset()
		out.piped = piped
		if !piped {
			out.option("--json")
			out.progress("hidden")
		}
		if err := out.serviceTable(states, 0, "status"); err != nil {
			t.Fatal(err)
		}
		var rows []map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil || len(rows) != 2 || len(rows[0]) != 4 || len(rows[1]) != 3 || rows[0]["status"] != "running" || rows[0]["pid"] != float64(9) || rows[0]["log"] != "backend.log" || stderr.Len() != 0 {
			t.Fatal(stdout.String(), stderr.String(), err)
		}
	}
}

func TestReadinessProbes(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       int
		ready      bool
	}{
		{"backend", `{"status":"ok"}`, 200, true},
		{"backend", `{"status":"down"}`, 200, false},
		{"backend", "web page", 200, false},
		{"frontend", "Vite", 200, true},
		{"frontend", "offline", 503, false},
		{"frontend", "redirect", 302, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.name == "backend" && r.URL.Path != "/api/health" || tc.name == "frontend" && r.URL.Path != "/" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(tc.code)
			fmt.Fprint(w, tc.body)
		}))
		addr := server.Listener.Addr().String()
		err := probeHTTP(t.Context(), tc.name, addr, "")
		if (err == nil) != tc.ready {
			t.Errorf("%+v: %v", tc, err)
		}
		if tc.ready {
			path := writeRun(t, t.TempDir(), tc.name, "another process")
			if err := probeHTTP(t.Context(), tc.name, addr, path); err == nil {
				t.Error("external HTTP response mistaken for this startup")
			}
		}
		if err := checkListener(addr); err == nil {
			t.Error("external service accepted as managed")
		}
		server.Close()
	}
	if got := probeURL("backend", "[::]:8080"); got != "http://[::1]:8080/api/health" {
		t.Fatal(got)
	}
}

func TestStartupPreflightPreservesPreviousRun(t *testing.T) {
	dir := logCheckout(t)
	log := writeRun(t, dir, "backend", "stale failure")
	t.Setenv("DATABASE_URL", "invalid-secret")
	t.Setenv("REDIS_URL", "")
	var stdout, stderr bytes.Buffer
	err := services(t.Context(), "restart", []string{"backend"}, output{stdout: &stdout, stderr: &stderr, json: true})
	if err == nil || !strings.Contains(err.Error(), "no services were stopped") || !strings.Contains(err.Error(), "DATABASE_URL") || strings.Contains(err.Error(), "invalid-secret") || strings.Contains(err.Error(), "stale") || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("preflight: %v, %q, %q", err, stdout.String(), stderr.String())
	}
	if raw, err := os.ReadFile(log); err != nil || string(raw) != "stale failure" {
		t.Fatal("preflight touched the old log", err)
	}
}

func TestConnectionReasons(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{connectionRefused, "refused"},
		{context.DeadlineExceeded, "timed out"},
		{&pgconn.PgError{Code: "28P01", Message: "private"}, "authentication"},
		{&pgconn.PgError{Code: "3D000", Message: "private"}, "does not exist"},
		{errors.New("private"), "connection failed"},
	} {
		got := connectionReason(fmt.Errorf("private: %w", tc.err))
		if !strings.Contains(got, tc.want) || strings.Contains(got, "private") {
			t.Errorf("reason: %s", got)
		}
	}
}

func TestServiceTimeoutFlag(t *testing.T) {
	for _, args := range [][]string{{"backend", "--timeout", "500ms"}, {"--timeout=500ms", "backend"}} {
		selected, timeout, err := serviceTargets("start", args)
		if err != nil || timeout != 500*time.Millisecond || len(selected) != 1 || selected[0] != "backend" {
			t.Fatal(selected, timeout, err)
		}
	}
	for _, args := range [][]string{{"--timeout"}, {"--timeout", "0"}, {"--timeout=-3s"}, {"--timeout", "invalid"}} {
		if _, _, err := serviceTargets("restart", args); err == nil {
			t.Fatalf("invalid timeout: %v", args)
		}
	}
}

// Re-execute this test as the detached service, without a real checkout, DB or Vite.
func TestManagedService(t *testing.T) {
	if mode := os.Getenv("HORIZON_TEST_SERVICE"); mode != "" {
		fmt.Println("starting fixture")
		switch mode {
		case "late-exit":
			<-time.After(1250 * time.Millisecond) // Exercise a build failing beyond the old one-second window.
			fmt.Fprintln(os.Stderr, "compile failed token=private")
			os.Exit(17)
		case "timeout":
			<-time.After(time.Minute)
		case "ready":
			err := http.ListenAndServe(os.Getenv("HORIZON_TEST_LISTEN"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Request-ID", "fixture")
				fmt.Println(`{"msg":"request completed","request_id":"fixture"}`)
				fmt.Fprint(w, `{"status":"ok"}`)
			}))
			t.Fatal(err)
		}
		return
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("this test executable cannot act as the Windows supervisor")
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"ready", "late-exit", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			dir := logCheckout(t)
			writeRun(t, dir, "backend", "stale failure")
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := l.Addr().String()
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "-test.run=^TestManagedService$")
			cmd.Env = append(os.Environ(), "HORIZON_TEST_SERVICE="+mode, "HORIZON_TEST_LISTEN="+addr)
			deadline := 15 * time.Second
			if mode == "timeout" {
				deadline = 450 * time.Millisecond
			}
			var stderr bytes.Buffer
			out := output{stdout: io.Discard, stderr: &stderr, verbose: mode == "ready"}
			t.Cleanup(func() {
				if err := stopService(dir, "backend"); err != nil {
					t.Error(err)
				}
			})
			err = startService(t.Context(), dir, "backend", serviceCommand{cmd, addr}, deadline, out)
			p, readErr := readProcess(dir, "backend")
			if readErr != nil {
				t.Fatal(readErr)
			}
			switch mode {
			case "ready":
				if err != nil || p.PID == 0 || p.Address != addr || !strings.Contains(stderr.String(), "[backend] starting fixture") {
					t.Fatal(err, p, stderr.String())
				}
			case "late-exit":
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 17 || p.PID != 0 || !strings.Contains(err.Error(), "compile failed") || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "stale failure") {
					t.Fatal(err, p)
				}
				if _, err := os.Stat(filepath.Join(dir, "backend.json")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("stale PID file", err)
				}
			case "timeout":
				if err == nil || !strings.Contains(err.Error(), "timed out") || p.PID == 0 {
					t.Fatal(err, p)
				}
			}
		})
	}
}
