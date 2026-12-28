package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func logCheckout(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	dir := filepath.Join(root, ".local", "horizon-cli")
	for _, path := range []string{dir, filepath.Join(root, "cmd", "api")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"go.mod", "cmd/api/main.go"} {
		if err := os.WriteFile(filepath.Join(root, file), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func writeRun(t *testing.T, dir, name, content string) string {
	t.Helper()
	f, err := openServiceLog(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(content)
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	return f.Name()
}

func TestLogsSelectRunAndTail(t *testing.T) {
	dir := logCheckout(t)
	var stdout, stderr bytes.Buffer
	out := output{stdout: &stdout, stderr: &stderr}
	if err := logsCommand(t.Context(), []string{"backend", "--previous"}, out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing previous log: %v", err)
	}
	writeRun(t, dir, "backend", "old failure\n")
	first := writeRun(t, dir, "backend", "previous\nexit status 42\n")
	current := writeRun(t, dir, "backend", "build\r\nready")
	if first != current {
		t.Fatal("active log path changed")
	}
	if got, err := recentLog(current, "backend", 1); err != nil || got != "[backend] ready" {
		t.Fatalf("last partial line: %q, %v", got, err)
	}
	if err := logsCommand(t.Context(), []string{"--previous", "backend", "--tail", "1"}, out); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != "[backend] exit status 42\n" {
		t.Fatal(got)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "logs", "backend"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected both archived logs: %v %v", entries, err)
	}
	stdout.Reset()
	if err := logsCommand(t.Context(), []string{"--tail=1", "all"}, out); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "[backend] ready\n" || !strings.Contains(stderr.String(), "frontend.log") {
		t.Fatalf("partial availability: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestLogsJSONAndTextRedactCredentials(t *testing.T) {
	dir := logCheckout(t)
	writeRun(t, dir, "backend", `{"time":"2026-12-13T02:45:00Z","level":"ERROR","msg":"api stopped","error":"bind failed for postgres://person:private@server/db","token":"private"}`+"\n")
	writeRun(t, dir, "frontend", "\x1b[31mVite\x1b[0m port busy\r\nAuthorization: Bearer private\n")
	var stdout bytes.Buffer
	out := output{stdout: &stdout, stderr: io.Discard, json: true}
	if err := logsCommand(t.Context(), nil, out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout.String(), "private") || strings.Contains(stdout.String(), "person") {
		t.Fatal("credentials appeared in JSON Lines")
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected three JSON Lines, got %q", lines)
	}
	for i, line := range lines {
		var row logLine
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		if i == 0 && (row.Service != "backend" || row.Level != "ERROR" || row.Message != "api stopped" || !strings.Contains(row.Error, "bind failed")) {
			t.Fatalf("slog fields missing: %+v", row)
		}
		if i == 1 && (row.Service != "frontend" || row.Message != "Vite port busy") {
			t.Fatalf("text line: %+v", row)
		}
	}
	got, err := recentLog(filepath.Join(dir, "backend.log"), "backend", 20)
	if err != nil || strings.Contains(got, "private") || !strings.Contains(got, "ERROR api stopped: bind failed") {
		t.Fatalf("failure report: %q %v", got, err)
	}
}

func TestLogsProjectSlogFieldsIndependently(t *testing.T) {
	const line = ` {"level":"WARN","msg":"operation failed","duration_ms":1.5,"code":403,"error":{"detail":"private"},"internal":"private"}`
	var stdout bytes.Buffer
	out := output{stdout: &stdout}
	if err := writeLogLine(out, "backend", line); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != "[backend] WARN operation failed code=403 1.5ms\n" {
		t.Fatalf("unexpected text projection %q", got)
	}
	stdout.Reset()
	out.json = true
	if err := writeLogLine(out, "backend", line); err != nil {
		t.Fatal(err)
	}
	var row logLine
	if err := json.Unmarshal(stdout.Bytes(), &row); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout.String(), "private") || row.Message != "operation failed" || row.Duration != "1.5" || row.Code != "403" || row.Error != "" {
		t.Fatalf("unexpected JSON projection %q", stdout.String())
	}
}

func TestLogFollowTailZeroSkipsInitialPartialLine(t *testing.T) {
	path := writeRun(t, t.TempDir(), "backend", "old\npassword=")
	l := logCursor{path: path, name: "backend", tail: 0}
	var stdout bytes.Buffer
	out := output{stdout: &stdout}
	if err := l.read(out, true); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, part := range []string{"pri", "vate\nready\n"} {
		if _, err := f.WriteString(part); err != nil {
			t.Fatal(err)
		}
		if err := l.read(out, true); err != nil {
			t.Fatal(err)
		}
	}
	if got := stdout.String(); got != "[backend] ready\n" {
		t.Fatalf("unexpected output after a partial credential: %q", got)
	}
}

func TestLogFollowRotationAndIncompleteLines(t *testing.T) {
	dir := t.TempDir()
	path := writeRun(t, dir, "frontend", "ignored\n")
	l := logCursor{path: path, name: "frontend", tail: 0}
	var stdout bytes.Buffer
	out := output{stdout: &stdout}
	read := func() {
		t.Helper()
		if err := l.read(out, true); err != nil {
			t.Fatal(err)
		}
	}
	read()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"password=pri", "vate\npartial"} {
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
		read()
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	writeRun(t, dir, "frontend", "new service running on 5173\n")
	read()
	read()
	if got := stdout.String(); got != "[frontend] password=[redacted]\n[frontend] new service running on 5173\n" {
		t.Fatalf("unexpected stream: %q", got)
	}
}

func TestLogFollowCancellationDrainsStartup(t *testing.T) {
	dir := logCheckout(t)
	path := writeRun(t, dir, "backend", strings.Repeat("x", 9000)+"\nstartup failed")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr bytes.Buffer
	out := output{stdout: &stdout, stderr: &stderr}
	if err := followStartup(ctx, path, "backend", out); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 || !strings.HasSuffix(stderr.String(), "[backend] startup failed\n") {
		t.Fatal("startup log must drain to stderr")
	}
	if err := logsCommand(ctx, []string{"-f", "all", "--tail", "1"}, out); err != nil || stdout.String() != "[backend] startup failed\n" {
		t.Fatalf("cancelled follow with missing frontend: %v %q", err, stdout.String())
	}
	if got, err := recentLog(path, "backend", 2); err != nil || !strings.HasPrefix(got, "[backend] "+strings.Repeat("x", 9000)) {
		t.Fatalf("truncated long line: len=%d err=%v", len(got), err)
	}
}

func TestLogsInvalidArguments(t *testing.T) {
	logCheckout(t)
	for _, args := range [][]string{{"--tail"}, {"--tail", "-1"}, {"--tail=x"}, {"--follow", "--previous"}, {"backend", "frontend"}, {"../other"}, {"--unknown"}} {
		if err := logsCommand(t.Context(), args, output{stdout: io.Discard, stderr: io.Discard}); err == nil {
			t.Errorf("unexpected success with args %v", args)
		}
	}
}

func TestRedactDiagnostics(t *testing.T) {
	for _, input := range []string{
		"DATABASE_URL=private", "redis://:private@localhost", "https://user:private@host",
		"Authorization: Basic private", "Cookie: foo=private; bar=private",
		"client_secret=private access_token=private", "API_KEY='private value'",
		`{"password": "private value"}`, "Bearer private", "po\x1b[31mrt\x1b[0m\r\x00",
	} {
		if got := redact(input); strings.Contains(got, "private") || strings.ContainsAny(got, "\x1b\r\x00") {
			t.Errorf("unsafe diagnostic %q", got)
		}
	}
	if got := redact("DATABASE_URL is invalid\nconnection refused"); got != "DATABASE_URL is invalid\nconnection refused" {
		t.Fatalf("lost diagnostic: %q", got)
	}
}
