package appcli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func testServer(t *testing.T, secret string, calls *atomic.Int32) string {
	t.Helper()
	s := sdk.NewServer(&sdk.Implementation{Name: "app-test", Version: "1"}, &sdk.ServerOptions{PageSize: 1})
	var polls atomic.Int32
	for _, name := range []string{"mcp.context.get", "mcp.invocation.get", "item.read", "item.write"} {
		alias := strings.ReplaceAll(name, ".", "_")
		meta := map[string]any{"name": name, "version": "1.0.0", "tool": alias, "default": true, "application": "items", "title": "Test", "readOnly": name != "item.write", "idempotencyRequired": name == "item.write"}
		s.AddTool(&sdk.Tool{Name: "app." + alias + ".1.0.0", InputSchema: map[string]any{"type": "object"}, Meta: sdk.Meta{"horizon": meta}}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			result := map[string]any{"invocationId": "id", "status": "succeeded"}
			switch name {
			case "mcp.context.get":
				result["data"] = map[string]any{"accountId": 42, "tenantId": "A", "identityBindingId": "bound"}
			case "mcp.invocation.get":
				if polls.Add(1) > 1 {
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(1500 * time.Millisecond):
						result["data"] = map[string]any{"invocationId": "ongoing", "status": "succeeded"}
					}
				} else {
					result["data"] = map[string]any{"invocationId": "ongoing", "status": "executing"}
				}
			case "item.write":
				calls.Add(1)
				if req.Params.Meta["idempotencyKey"] != "write-once" {
					t.Error("stable key not sent")
				}
				result["status"] = "awaiting_approval"
				result["approvalId"] = 9
			case "item.read":
				calls.Add(1)
				if string(req.Params.Arguments) != `{"answer":42}` {
					t.Errorf("input %s", req.Params.Arguments)
				}
				result["data"] = map[string]any{"id": int64(9007199254740993)}
			}
			b, _ := json.Marshal(result)
			return &sdk.CallToolResult{StructuredContent: result, Content: []sdk.Content{&sdk.TextContent{Text: string(b)}}}, nil
		})
	}
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, &sdk.StreamableHTTPOptions{Stateless: true})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("X-Horizon-App") != "1" {
			t.Error("missing authentication or version header")
			w.WriteHeader(401)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/mcp"
}

func TestProfilesAndCommands(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("HOME", root)
	file := filepath.Join(root, "horizon-app.yaml")
	token := "amcp_" + strings.Repeat("a", 64)
	var calls atomic.Int32
	endpoint := testServer(t, token, &calls)
	run := func(want int, input string, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		code := Run(t.Context(), append([]string{"--config", file}, args...), strings.NewReader(input), &out, &diag)
		if strings.Contains(out.String()+diag.String(), token) {
			t.Fatal("credential exposed")
		}
		if code != want {
			t.Fatalf("command %s exit %d, want %d: %s", args[0], code, want, diag.String())
		}
		return out.String()
	}
	run(0, token, "init", "--profile", "first", "--endpoint", endpoint, "--store", "file", "--token-stdin")
	run(0, token, "init", "--profile", "second", "--endpoint", endpoint, "--store", "file", "--token-stdin")
	run(0, "", "profile", "use", "second")
	cfg, err := readConfig(file)
	if err != nil || cfg.Default != "second" || cfg.Profiles["first"].Identity.Binding != "bound" {
		t.Fatal("profile switch lost binding", err)
	}
	data, err := os.ReadFile(file)
	if err != nil || bytes.Contains(data, []byte(token)) {
		t.Fatal("unsafe public config")
	}
	got := run(0, "", "capability", "list", "--jsonl", "--read-only", "--search", "item.")
	if strings.Count(got, "\n") != 1 || !strings.Contains(got, "item.read") || !json.Valid([]byte(got)) {
		t.Fatal("cursor or filter failure", got)
	}
	if !strings.Contains(run(0, `{"answer":42}`, "call", "item_read", "--stdin"), "9007199254740993") {
		t.Fatal("large ID changed")
	}
	run(1, "", "call", "item.write")
	if receipt := run(4, "", "call", "item.write", "--key", "write-once"); !strings.Contains(receipt, "approvalId") {
		t.Fatal(receipt)
	}
	if receipt := run(3, "", "invocation", "wait", "ongoing", "--timeout", "1500ms"); !strings.Contains(receipt, "executing") {
		t.Fatal("lost last receipt at deadline", receipt)
	}
	run(0, "", "auth", "logout")
	run(1, "", "whoami")
	run(1, token, "auth", "login", "--token-stdin")
	run(0, token, "auth", "login", "--token-stdin", "--endpoint", endpoint)
	other := filepath.Join(root, "other.yaml")
	if err = cfg.save(other); err != nil {
		t.Fatal(err)
	}
	if Run(t.Context(), []string{"--config", other, "whoami"}, nil, io.Discard, io.Discard) != 1 {
		t.Fatal("another project inherited this credential")
	}
	run(0, "", "--profile", "first", "doctor")
	t.Setenv("APP_TOKEN_ENDPOINT", endpoint)
	t.Setenv("APP_TOKEN", token)
	p := cfg.Profiles["second"]
	p.Store = ""
	p.TokenEnv = "APP_TOKEN"
	p.Identity.Binding = "other"
	cfg.Profiles["second"] = p
	if err = cfg.save(file); err != nil {
		t.Fatal(err)
	}
	run(1, "", "call", "item.write", "--key", "write-once")
	if calls.Load() != 2 {
		t.Fatalf("unexpected calls %d", calls.Load())
	}
}

func TestConnectionAndSecretBoundaries(t *testing.T) {
	if _, _, err := parse([]string{"invocation list"}); err == nil {
		t.Fatal("unparsed subcommand accepted")
	}
	if _, err := (options{stdin: true}).readInput(strings.NewReader("{}" + strings.Repeat(" ", 1<<20) + "{}")); err == nil {
		t.Fatal("truncated input executed")
	}
	for _, endpoint := range []string{"http://example.com/mcp", "https://pass@host/mcp", "https://host/mcp?token=secret", "https://host/mcp#frag", "https://host/api", "http://localhost/mcp"} {
		if (profile{Endpoint: endpoint, Store: "file"}).validate() == nil {
			t.Fatal("accepted", endpoint)
		}
	}
	t.Setenv("TEST_TOKEN_ENDPOINT", "https://trusted/mcp")
	t.Setenv("TEST_TOKEN", "fake")
	p := profile{Endpoint: "https://other/mcp", TokenEnv: "TEST_TOKEN"}
	if _, err := p.token("x"); err == nil {
		t.Fatal("project redirected an environment credential")
	}
	var forwarded atomic.Bool
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Store(true) }))
	defer sink.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, sink.URL+"/mcp", 307) }))
	defer source.Close()
	p.Endpoint = source.URL + "/mcp"
	if _, err := connect(t.Context(), p, "fake"); err == nil || forwarded.Load() {
		t.Fatal("redirect followed")
	}
	for _, input := range []string{"null", "true", "[]", "{}{}", "nope"} {
		if _, err := (options{input: input}).readInput(nil); err == nil {
			t.Fatal("invalid JSON object accepted")
		}
	}
	if code := Run(t.Context(), []string{"call", "example", "--input", "{}", "--stdin"}, strings.NewReader("{}"), io.Discard, io.Discard); code != 2 {
		t.Fatal("ambiguous input")
	}
	if _, err := (&remote{catalog: []capability{{Name: "item", Version: "1.0.0"}}}).resolve("item"); err == nil {
		t.Fatal("default request fell back to another version")
	}
}

func TestSystemCredential(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows-specific")
	}
	secret := []byte("temporary-test-token")
	sealed, err := seal(secret)
	if err != nil || bytes.Contains(sealed, secret) {
		t.Fatal("could not protect credential", err)
	}
	plain, err := unseal(sealed)
	if err != nil || !bytes.Equal(plain, secret) {
		t.Fatal("could not restore credential", err)
	}
}
