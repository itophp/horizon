//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	genidentity "horizon/foundation/gen/identity"

	gencap "horizon/foundation/gen/capability"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestRuntimeLifecycleEnforcedAcrossEntries(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	invoke := func(name string, input map[string]any) map[string]any {
		t.Helper()
		result := invokeCapability(t, root, name, map[string]any{"input": input, "idempotencyKey": fmt.Sprintf("lifecycle-%s-%v", name, input)})
		if result.Status != "succeeded" {
			t.Fatalf("%s: %+v", name, result)
		}
		return result.Data.(map[string]any)
	}
	catalog := invoke("application.runtime.installation.list", map[string]any{})
	installed := map[string]string{}
	for _, raw := range catalog["items"].([]any) {
		item := raw.(map[string]any)
		installed[item["pluginId"].(string)] = item["version"].(string)
	}
	projectVersion := installed["com.horizon.projects"]
	if installed["builtin:articles"] != "" || installed["com.horizon.drive"] != "" || projectVersion == "" {
		t.Fatal(catalog)
	}
	project := createProjectFixture(t, root, map[string]any{"code": "LIFE", "name": "Lifecycle"}, "lifecycle-project").Data.(map[string]any)
	id := project["id"]
	invoke("application.runtime.installation.disable", map[string]any{"pluginId": "com.horizon.projects", "revision": 1})
	checkStatus(t, root.invoke(t, "project.get", map[string]any{"id": id}, true), 503)
	// A direct call and metadata resolution both deny a disabled source.
	denied := decodeBody[gencap.CapabilityResult](t, root.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "projects"}, true))
	if denied.Status != "failed" || denied.ErrorCode != "not_found" {
		t.Fatal(denied)
	}
	invoke("application.runtime.installation.enable", map[string]any{"pluginId": "com.horizon.projects", "revision": 2})
	invoke("project.get", map[string]any{"id": id})
	conflict := decodeBody[gencap.CapabilityResult](t, root.invoke(t, "application.runtime.installation.disable", map[string]any{"pluginId": "com.horizon.projects", "revision": 1}, true))
	if conflict.Status != "failed" || conflict.ErrorCode != "conflict" {
		t.Fatal(conflict)
	}
	invoke("application.runtime.application.disable", map[string]any{"pluginId": "com.horizon.projects", "applicationId": "projects", "revision": 3})
	checkStatus(t, root.invoke(t, "project.get", map[string]any{"id": id}, true), 503)
	invoke("application.runtime.application.enable", map[string]any{"pluginId": "com.horizon.projects", "applicationId": "projects", "revision": 4})
	invoke("application.runtime.installation.uninstall", map[string]any{"pluginId": "com.horizon.projects", "revision": 5})
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM projects WHERE tenant_id='tenant-a' AND code='LIFE'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	invoke("application.runtime.installation.install", map[string]any{"pluginId": "com.horizon.projects", "version": projectVersion})
	checkStatus(t, root.invoke(t, "project.get", map[string]any{"id": id}, true), 503)
	invoke("application.runtime.installation.enable", map[string]any{"pluginId": "com.horizon.projects", "revision": 7})
	invoke("project.get", map[string]any{"id": id})
	definition := invoke("application.runtime.resolve", map[string]any{"applicationId": "projects"})
	if definition["schemaVersion"] != "3.0" {
		t.Fatal(definition["schemaVersion"])
	}
	// A reinstall retains the individual application's disabled flag; enabling
	// its package cannot silently re-enable an administrator-disabled application.
	invoke("application.runtime.application.disable", map[string]any{"pluginId": "com.horizon.projects", "applicationId": "projects", "revision": 8})
	invoke("application.runtime.installation.uninstall", map[string]any{"pluginId": "com.horizon.projects", "revision": 9})
	reinstalled := invokeCapability(t, root, "application.runtime.installation.install", map[string]any{"input": map[string]any{"pluginId": "com.horizon.projects", "version": projectVersion}, "idempotencyKey": "second-reinstall"})
	if reinstalled.Status != "succeeded" {
		t.Fatal(reinstalled)
	}
	invoke("application.runtime.installation.enable", map[string]any{"pluginId": "com.horizon.projects", "revision": 11})
	checkStatus(t, root.invoke(t, "project.get", map[string]any{"id": id}, true), 503)
	invoke("application.runtime.application.enable", map[string]any{"pluginId": "com.horizon.projects", "applicationId": "projects", "revision": 12})
	invoke("project.get", map[string]any{"id": id})
}

func TestRuntimeContextAndStaleUIReference(t *testing.T) {
	handler, _, _ := iamFixture(t)
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, input map[string]any) map[string]any {
		t.Helper()
		r := invokeCapability(t, client, name, map[string]any{"input": input, "idempotencyKey": fmt.Sprintf("context-%s-%d", name, time.Now().UnixNano())})
		if r.Status != "succeeded" {
			t.Fatal(r)
		}
		return r.Data.(map[string]any)
	}
	project := createProjectFixture(t, client, map[string]any{"name": "Safe title", "code": "STALE"}, "context-project").Data.(map[string]any)
	definition := call("application.runtime.resolve", map[string]any{"applicationId": "projects"})
	context := call("application.runtime.context.resolve", map[string]any{"applicationId": "projects", "pageId": "project.detail", "recordId": project["id"], "metadataVersion": definition["metadataVersion"]})
	raw, err := json.Marshal(context)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "ownerId") || !strings.Contains(string(raw), "Safe title") {
		t.Fatal(string(raw))
	}
	call("application.runtime.installation.disable", map[string]any{"pluginId": "com.horizon.projects", "revision": 1})
	call("application.runtime.installation.enable", map[string]any{"pluginId": "com.horizon.projects", "revision": 2})
	update := func(snapshot map[string]any, title string) *httptest.ResponseRecorder {
		t.Helper()
		return client.request(t, "POST", "/api/capabilities/project.update", map[string]any{
			"version": "1.0.0", "idempotencyKey": "project-" + title,
			"input": map[string]any{"id": project["id"], "name": title, "priority": "normal"},
			"runtime": map[string]any{"applicationId": "projects", "pageId": "project.list",
				"metadataVersion": snapshot["metadataVersion"], "installationRevision": snapshot["installationRevision"]},
		}, true)
	}
	checkStatus(t, update(definition, "Stale"), http.StatusConflict)
	current := call("project.get", map[string]any{"id": project["id"]})
	if current["name"] != "Safe title" {
		t.Fatal(current)
	}
	fresh := call("application.runtime.resolve", map[string]any{"applicationId": "projects"})
	checkSucceeded(t, update(fresh, "Fresh"))
	if call("project.get", map[string]any{"id": project["id"]})["name"] != "Fresh" {
		t.Fatal("freshly resolved form failed to save")
	}
}

func TestRuntimeUpgradeWithRetiredApplication(t *testing.T) {
	_, pool, _ := iamFixture(t, func(_ *identity.Service, pool *pgxpool.Pool, _ *genidentity.AccountRecord) {
		// Reproduce the pre-upgrade tenant before Runtime publishes its first baseline.
		if _, err := pool.Exec(t.Context(), `UPDATE runtime_installations SET version='2.0.0' WHERE tenant_id='tenant-a' AND plugin_id='com.horizon.projects'`); err != nil {
			t.Fatal(err)
		}
	})
	seedRetiredApplications(t, pool)
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		PublicWorkspace: "tenant-a",
		EncryptionKey:   []byte("01234567890123456789012345678901"),
		StorageRoot:     t.TempDir(),
	})
	admin := loginTenantIAM(t, deploymentHandler(app.System{}, core, iam), "root-admin", "tenant-a")
	var revision int64
	if err := pool.QueryRow(t.Context(), `SELECT revision FROM runtime_installations
		WHERE tenant_id='tenant-a' AND plugin_id='com.horizon.projects'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	checkSucceeded(t, admin.invoke(t, "application.runtime.installation.upgrade", map[string]any{
		"pluginId": "com.horizon.projects", "version": "2.0.3", "revision": revision,
	}, true))
	project := decodeData[map[string]any](t, admin.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "projects"}, true))
	raw, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	if project["applicationVersion"] != "2.0.3.0" || !strings.Contains(string(raw), `"name":"aiRisk"`) {
		t.Fatal("upgraded project definition is missing the AI risk column")
	}
	var published string
	if err := pool.QueryRow(t.Context(), `SELECT published_version FROM runtime_application_heads
		WHERE tenant_id='tenant-a' AND application_id='articles'`).Scan(&published); err != nil || published != "2.0.0.0" {
		t.Fatalf("retired application history changed: %q, %v", published, err)
	}
}
