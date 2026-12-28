//go:build integration

package tests

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"horizon/deployment/database"
	ar "horizon/foundation/kernel/applicationruntime"
)

func TestMenuOrderingOnAnExistingDatabase(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	if _, err := pool.Exec(t.Context(), `DROP TABLE runtime_menu_orders`); err != nil {
		t.Fatal(err)
	}
	upgrade := func() {
		t.Helper()
		created, err := database.Initialize(t.Context(), pool.Config().ConnString(), database.Options{})
		if err != nil || created {
			t.Fatalf("upgrade should preserve the initialized workspace: created=%t, err=%v", created, err)
		}
	}
	upgrade()
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	settings := resolveSystemSettings(t, client)
	providers := settings["protocol"].(map[string]any)["providers"].([]any)
	if !slices.ContainsFunc(providers, func(value any) bool {
		provider := value.(map[string]any)
		return provider["id"] == "navigation-menu" && provider["resultPath"] == "items"
	}) {
		t.Fatal("the settings page must bind the menu list to the ordering panel")
	}
	read := func(version string) []string {
		t.Helper()
		menus := decodeData[struct {
			Items []struct{ Key string }
		}](t, client.request(t, http.MethodPost, "/api/capabilities/navigation.menu.read", map[string]any{
			"version": version, "input": map[string]any{},
		}, true))
		keys := make([]string, 0, len(menus.Items))
		for _, item := range menus.Items {
			keys = append(keys, item.Key)
		}
		return keys
	}
	// Exercise the original flat contracts still pinned by legacy settings.
	before := read("2.0.0")
	for _, key := range []string{"platform/applications", "platform/ai", "platform/knowledge", "platform/ai-settings", "platform/settings", "accounts/accounts.console"} {
		if !slices.Contains(before, key) {
			t.Errorf("missing sidebar menu %s in %v", key, before)
		}
	}
	const first = "platform/settings"
	checkSucceeded(t, client.request(t, http.MethodPost, "/api/capabilities/navigation.menu.order", map[string]any{
		"version": "1.0.0", "idempotencyKey": "legacy-menu-order",
		"input": map[string]any{"orders": []map[string]any{{"key": first, "sort": 1}}},
	}, true))
	upgrade()
	if got := read("2.0.0"); len(got) == 0 || len(got) != len(before) || got[0] != first || !slices.Contains(got, "platform/applications") {
		t.Fatalf("saved order and catalog items should survive another upgrade: %v", got)
	}
	// Grouped navigation preserves the saved order within the original group.
	grouped := read("3.0.0")
	if i := slices.Index(grouped, first); i < 0 || i >= slices.Index(grouped, "platform/applications") {
		t.Fatalf("lost existing settings order inside the configuration group: %v", grouped)
	}
}

func TestManagedMenusReturnAfterPermissionContractUpgrade(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	legacy := []struct {
		id, permission, pluginVersion, version string
	}{
		{"accounts", "accounts:read", "2.3.0", "2.3.0.0"},
		{"organizations", "organizations:read", "2.3.0", "2.3.0.0"},
		{"permissions", "roles:read", "2.3.0", "2.3.0.0"},
		{"mail", "mail:read", "1.1.11", "1.0.10.0"},
		{"ai-settings", "aiConfig:read", "1.0.3", "1.0.3.0"},
		{"automation", "automation:read", "1.0.1", "1.0.1.0"},
	}
	for _, app := range legacy {
		if _, err := pool.Exec(t.Context(), `
			WITH legacy AS (
				INSERT INTO runtime_application_versions (tenant_id, application_id, version, base_digest, definition, digest, source, created_by)
				SELECT v.tenant_id, v.application_id, $4, v.base_digest,
				       v.definition || jsonb_build_object('permission', $2::text, 'pluginVersion', $3::text, 'applicationVersion', $4::text),
				       'legacy-' || v.digest, 'deployment', 0
				FROM runtime_application_heads h JOIN runtime_application_versions v
				  ON (v.tenant_id, v.application_id, v.version) = (h.tenant_id, h.application_id, h.published_version)
				WHERE h.tenant_id = 'tenant-a' AND h.application_id = $1
				RETURNING tenant_id, application_id, version
			)
			UPDATE runtime_application_heads h SET published_version = legacy.version
			FROM legacy WHERE (h.tenant_id, h.application_id) = (legacy.tenant_id, legacy.application_id)`, app.id, app.permission, app.pluginVersion, app.version); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(t.Context(), `
		UPDATE runtime_installations i SET version = legacy.version
		FROM (VALUES ('system.identity', '2.3.0'), ('builtin:mail', '1.1.11'),
		             ('builtin:ai-settings', '1.0.3'), ('builtin:automation', '1.0.1')) AS legacy(plugin_id, version)
		WHERE i.tenant_id = 'tenant-a' AND i.plugin_id = legacy.plugin_id`); err != nil {
		t.Fatal(err)
	}
	applications := func(client iamClient) map[string][]string {
		t.Helper()
		catalog := decodeData[struct {
			Items []struct {
				ID         string
				Navigation []struct{ PageID string }
				Protocol   struct{ Pages []struct{ ID string } }
			}
		}](t, client.invoke(t, "application.runtime.list", map[string]any{}, true))
		visible := make(map[string][]string, len(catalog.Items))
		for _, item := range catalog.Items {
			if item.ID == "ai-settings" {
				for _, page := range item.Protocol.Pages {
					visible[item.ID] = append(visible[item.ID], page.ID)
				}
			}
			for _, nav := range item.Navigation {
				visible[item.ID] = append(visible[item.ID], nav.PageID)
			}
		}
		return visible
	}
	old := applications(loginTenantIAM(t, handler, "root-admin", "tenant-a"))
	for _, app := range legacy {
		if len(old[app.id]) != 0 {
			t.Fatalf("expected %s to be absent before deployment reconciliation", app.id)
		}
	}
	upgraded := loginTenantIAM(t, newRuntimeHandler(pool, "tenant-a"), "root-admin", "tenant-a")
	active := applications(upgraded)
	for _, app := range legacy {
		if len(active[app.id]) == 0 {
			t.Errorf("expected a visible entry for %s after deployment reconciliation", app.id)
		}
	}
	if len(active["runtime-protocol"]) == 0 {
		t.Error("expected the Runtime smoke page to remain in the application catalog")
	}
}

func TestManagedMailMenuBadgeUpgrade(t *testing.T) {
	_, pool, root := iamFixture(t)
	if _, err := pool.Exec(t.Context(), `
		WITH legacy AS (
			INSERT INTO runtime_application_versions (tenant_id, application_id, version, base_digest, definition, digest, source, created_by)
			SELECT v.tenant_id, v.application_id, '1.0.14.0', v.base_digest,
			       (jsonb_set(v.definition, '{protocol,version}', '"1.0.14"')
			         #- '{navigation,2}' #- '{navigation,1}' #- '{navigation,0,badge}'
			         #- '{protocol,navigation,2}' #- '{protocol,navigation,1}'
			         #- '{protocol,navigation,0,badge}' #- '{protocol,providers,-1}')
			         || jsonb_build_object('version', '1.0.14', 'applicationVersion', '1.0.14.0', 'pluginVersion', '1.1.15'),
			       'legacy-' || v.digest, 'deployment', 0
			FROM runtime_application_heads h JOIN runtime_application_versions v
			  ON (v.tenant_id, v.application_id, v.version) = (h.tenant_id, h.application_id, h.published_version)
			WHERE h.tenant_id = 'tenant-a' AND h.application_id = 'mail'
			RETURNING tenant_id, application_id, version
		)
		UPDATE runtime_application_heads h SET published_version = legacy.version
		FROM legacy WHERE (h.tenant_id, h.application_id) = (legacy.tenant_id, legacy.application_id)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		UPDATE runtime_installations SET version = '1.1.15'
		WHERE tenant_id = 'tenant-a' AND plugin_id = 'builtin:mail'`); err != nil {
		t.Fatal(err)
	}
	var prior []byte
	if err := pool.QueryRow(t.Context(), `
		SELECT v.definition FROM runtime_application_heads h JOIN runtime_application_versions v
		  ON (v.tenant_id, v.application_id, v.version) = (h.tenant_id, h.application_id, h.published_version)
		WHERE h.tenant_id = 'tenant-a' AND h.application_id = 'mail'`).Scan(&prior); err != nil {
		t.Fatal(err)
	}
	var before ar.ApplicationV2
	if err := json.Unmarshal(prior, &before); err != nil {
		t.Fatal(err)
	}
	if before.PluginVersion != "1.1.15" || len(before.Navigation) != 1 || before.Navigation[0].Badge != nil {
		t.Fatalf("the previous release should have a menu without a badge: version=%s navigation=%+v", before.PluginVersion, before.Navigation)
	}

	upgraded := loginTenantIAM(t, newRuntimeHandler(pool, "tenant-a"), root.Username, "tenant-a")
	after := decodeData[ar.ApplicationV2](t, upgraded.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "mail"}, true))
	if after.PluginVersion != "1.1.19" || len(after.Navigation) != 2 ||
		after.Navigation[0].PageID != "mail.inbox" || after.Navigation[0].Badge == nil ||
		after.Navigation[1].PageID != "mail.compose-page" || after.Navigation[1].Badge != nil {
		t.Fatalf("the managed upgrade should publish the inbox badge and the compose entry without a third management entry: version=%s navigation=%+v", after.PluginVersion, after.Navigation)
	}
}
