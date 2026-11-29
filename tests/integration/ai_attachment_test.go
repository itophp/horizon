//go:build integration

package tests

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"horizon/deployment"
	genai "horizon/foundation/gen/ai"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/identity"
)

func TestWorkbenchRestoresPrivateAttachment(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	const content = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l0QAAAAASUVORK5CYII="
	const name = "chart.png"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), content) {
			t.Error("model did not receive the source image")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"test","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"Chart received."},"finish_reason":"stop"}]}`))
	}))
	t.Cleanup(upstream.Close)
	saveAIConfig(t, owner, 0, map[string]any{
		"assistant.enabled": true, "agent.enabled": true,
		"aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token",
		"aiModels.deepseek.type": "multimodal",
	})
	response := owner.request(t, "POST", "/api/ai/runs", map[string]any{
		"sessionId": "persisted-image", "question": "Describe the image.",
		"attachment": map[string]string{"name": name, "content": content},
	}, true)
	checkStatus(t, response, 201)
	run := decodeBody[genai.AIRun](t, response)
	if run.HasAttachment == nil || !*run.HasAttachment || run.Status != "completed" {
		t.Fatalf("run did not persist its attachment: %+v", run)
	}
	history := owner.request(t, "GET", "/api/ai/runs?sessionId=persisted-image", nil, false)
	checkStatus(t, history, 200)
	runs := decodeBody[[]genai.AIRun](t, history)
	if len(runs) != 1 || runs[0].HasAttachment == nil || !*runs[0].HasAttachment || strings.Contains(history.Body.String(), content) {
		t.Fatal("history should identify the attachment without embedding its bytes")
	}
	path := fmt.Sprintf("/api/ai/runs/%d/attachment", run.ID)
	response = owner.request(t, "GET", path, nil, false)
	checkStatus(t, response, 200)
	file := decodeBody[genai.AIAttachment](t, response)
	if file.Name != name || file.Content != content || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("attachment response did not preserve the private source file")
	}
	var sealed string
	if err := pool.QueryRow(t.Context(), "SELECT payload FROM orch_checkpoints WHERE tenant_id = 'tenant-a' AND run_id = $1 AND checkpoint_key = 'workbench:attachment'", run.ID).Scan(&sealed); err != nil || !strings.HasPrefix(sealed, "enc:v1:") || strings.Contains(sealed, content) {
		t.Fatalf("attachment was not encrypted at rest: %v", err)
	}

	created := owner.invoke(t, "identity.account.create", map[string]any{
		"username": "attachment-reader", "fullName": "Attachment reader", "initialStatus": "active", "password": "TestOnly!2026Secure",
	}, true)
	checkSucceeded(t, created)
	reader := decodeData[genidentity.AccountRecord](t, created)
	seedTenantRole(t, pool, "tenant-a", "attachment-reader", admin.ID, reader.ID, []*genidentity.PermissionGrant{
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	other := loginTenantIAM(t, handler, reader.Username, "tenant-a")
	checkStatus(t, other.request(t, "GET", path, nil, false), 404)

	if _, err := identity.BootstrapWithTenantProvisioning(t.Context(), pool, "tenant-b", "attachment-tenant-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant); err != nil {
		t.Fatal(err)
	}
	otherTenant := loginTenantIAM(t, handler, "attachment-tenant-admin", "tenant-b")
	checkStatus(t, otherTenant.request(t, "GET", path, nil, false), 404)

	// The same account cannot read a run from another department context.
	if _, err := pool.Exec(t.Context(), "UPDATE ai_runs SET department_id = department_id + 1 WHERE tenant_id = 'tenant-a' AND id = $1", run.ID); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, owner.request(t, "GET", path, nil, false), 404)
	history = owner.request(t, "GET", "/api/ai/runs?sessionId=persisted-image", nil, false)
	checkStatus(t, history, 200)
	runs = decodeBody[[]genai.AIRun](t, history)
	if len(runs) != 1 || runs[0].HasAttachment != nil {
		t.Fatal("history exposed attachment metadata outside the active context")
	}
}
