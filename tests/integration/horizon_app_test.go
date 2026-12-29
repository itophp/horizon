//go:build integration

package tests

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	businessmcp "horizon/foundation/integrations/mcp"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/appcli"
)

func TestMCPHorizonAppCLI(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	server := httptest.NewServer(handler)
	defer server.Close()
	issue := func(refs []string) string {
		t.Helper()
		args := map[string]any{"name": "app-cli", "password": "TestOnly!2026Secure", "days": 1}
		if refs != nil {
			args["allowedCapabilities"] = refs
		}
		return decodeData[businessmcp.MCPTokenCreated](t, owner.invoke(t, "mcp.token.create", args, true)).Secret
	}
	first := issue([]string{"project.create@2.0.0", "project.list@1.0.0", "application.runtime.data.read@1.0.0"})
	second := issue([]string{"project.create@2.0.0", "project.create@1.0.0", "application.runtime.data.read@1.0.0"})
	personal := issue(nil)
	cfg := filepath.Join(t.TempDir(), "horizon-app.yaml")
	t.Setenv("HORIZON_TEST_ENDPOINT", server.URL+"/mcp")
	t.Setenv("HORIZON_TEST", first)
	run := func(want int, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		got := appcli.Run(t.Context(), append([]string{"--config", cfg, "--json"}, args...), strings.NewReader(""), &out, &diag)
		for _, secret := range []string{first, second, personal} {
			if strings.Contains(out.String()+diag.String(), secret) {
				t.Fatal("credential printed")
			}
		}
		if got != want {
			t.Fatalf("%s: exit %d want %d, diagnostics %s, output %.400s", args[0], got, want, diag.String(), out.String())
		}
		return out.String()
	}
	run(0, "init", "--profile", "test", "--endpoint", server.URL+"/mcp", "--token-env", "HORIZON_TEST")
	content, err := os.ReadFile(cfg)
	if err != nil || bytes.Contains(content, []byte(first)) {
		t.Fatal("unsafe project configuration")
	}
	list := run(0, "capability", "list", "--app", "projects")
	var catalog []struct{ Name, Version string }
	if err := json.Unmarshal([]byte(list), &catalog); err != nil || len(catalog) != 2 || catalog[0].Name != "project.create" || catalog[0].Version != "2.0.0" || catalog[1].Name != "project.list" {
		t.Fatal(list)
	}
	run(1, "call", "project.create@1.0.0", "--key", "not-allowed")
	create := []string{"call", "project_create", "--input", `{"name":"CLI project","code":"CLI02"}`, "--key", "cli-workflow"}
	var accepted contracts.Result
	if err := json.Unmarshal([]byte(run(3, create...)), &accepted); err != nil || accepted.InvocationID == "" || accepted.Status != "executing" {
		t.Fatalf("missing asynchronous receipt: %v", err)
	}
	t.Setenv("HORIZON_TEST", second)
	run(1, "invocation", "get", accepted.InvocationID)
	read := []string{"call", "application.runtime.data.read", "--input", `{"applicationId":"projects","pageId":"project.list","providerId":"projects","input":{}}`}
	if denied := run(1, read...); !strings.Contains(denied, "forbidden") {
		t.Fatal("provider must also be granted", denied)
	}
	pinned := run(0, "call", "project.create@1.0.0", "--input", `{"name":"Pinned","code":"CLI01"}`, "--key", "cli-direct")
	if !strings.Contains(pinned, "succeeded") {
		t.Fatal(pinned)
	}
	if err := projectHarnessForPool(t, pool, root).engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HORIZON_TEST", first)
	run(0, read...)
	var completed contracts.Result
	if err := json.Unmarshal([]byte(run(0, "invocation", "wait", accepted.InvocationID, "--timeout", "5s")), &completed); err != nil || completed.Status != "succeeded" || completed.InvocationID != accepted.InvocationID || completed.Data != nil {
		t.Fatal("wrong completion receipt")
	}
	var replay contracts.Result
	if err := json.Unmarshal([]byte(run(0, create...)), &replay); err != nil || replay.InvocationID != accepted.InvocationID || !replay.Replayed {
		t.Fatal("workflow duplicated")
	}
	t.Setenv("HORIZON_TEST", second)
	history := run(0, "invocation", "list", "--limit", "5")
	if strings.Contains(history, accepted.InvocationID) || !strings.Contains(history, "project.create") || strings.Contains(history, "CLI01") {
		t.Fatal("history leaked data or crossed token boundaries")
	}
	t.Setenv("HORIZON_TEST", personal)
	detail := run(0, "capability", "get", "project.create@1.0.0")
	if !strings.Contains(detail, "outputSchema") || !strings.Contains(detail, "inputSchema") {
		t.Fatal("missing remote contract")
	}
	run(0, "call", "project_list", "--input", `{"pageSize":2}`)
}
