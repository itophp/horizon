//go:build integration

package tests

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/identity"
)

func TestRuntimeUpgradeIgnoresUnrelatedLegacyDefinition(t *testing.T) {
	handler, pool, _ := iamFixture(t, func(_ *identity.Service, pool *pgxpool.Pool, _ *genidentity.AccountRecord) {
		tag, err := pool.Exec(t.Context(), "UPDATE runtime_installations SET version='2.0.3', revision=2 WHERE tenant_id='tenant-a' AND plugin_id='com.horizon.projects'")
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("fixture installation: %v %v", tag, err)
		}
	})
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	readMenu := func() bool {
		t.Helper()
		menus := decodeData[struct{ Items []struct{ Key, Route string } }](t, client.invoke(t, "navigation.menu.read", map[string]any{}, true))
		for _, item := range menus.Items {
			if item.Key == "projects/project.list" && item.Route == "/projects" {
				return true
			}
		}
		return false
	}
	checkSucceeded(t, client.invoke(t, "project.create", map[string]any{"code": "MENU-UPGRADE", "name": "Project before upgrade"}, true))
	tag, err := pool.Exec(t.Context(), "UPDATE runtime_application_heads SET compatibility='incompatible' WHERE tenant_id='tenant-a' AND application_id='projects' AND published_version='2.0.3.0'")
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("fixture definition: %v %v", tag, err)
	}
	if readMenu() {
		t.Fatal("incompatible project definition unexpectedly rendered a menu")
	}
	// An unrelated managed definition can retain a permission from an older deployment.
	tag, err = pool.Exec(t.Context(), `WITH legacy AS (
		INSERT INTO runtime_application_versions
			(tenant_id, application_id, version, parent_version, base_digest, definition, digest, source, created_by)
		SELECT v.tenant_id, v.application_id, '1.0.0.99', v.version, v.base_digest,
		       v.definition || jsonb_build_object('permission', 'access:manage'),
		       'legacy-' || v.digest, 'deployment', 0
		FROM runtime_application_heads h JOIN runtime_application_versions v
		  ON (h.tenant_id,h.application_id,h.published_version)=(v.tenant_id,v.application_id,v.version)
		WHERE h.tenant_id='tenant-a' AND h.application_id='iam-governance'
		RETURNING tenant_id, application_id, version
	)
	UPDATE runtime_application_heads h SET published_version=legacy.version
	FROM legacy WHERE (h.tenant_id,h.application_id)=(legacy.tenant_id,legacy.application_id)`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("unrelated legacy definition: %v %v", tag, err)
	}

	checkSucceeded(t, client.invoke(t, "application.runtime.installation.upgrade", map[string]any{"pluginId": "com.horizon.projects", "version": "2.0.4", "revision": 2}, true))
	if !readMenu() {
		t.Fatal("project menu missing after upgrade")
	}
	var published, parent string
	if err := pool.QueryRow(t.Context(), `SELECT h.published_version,v.parent_version
		FROM runtime_application_heads h JOIN runtime_application_versions v ON (v.tenant_id,v.application_id,v.version)=(h.tenant_id,h.application_id,h.published_version)
		WHERE h.tenant_id='tenant-a' AND h.application_id='projects'`).Scan(&published, &parent); err != nil || published != "2.0.4.0" || parent != "2.0.3.0" {
		t.Fatalf("upgrade should preserve published history: published=%q, parent=%q, err=%v", published, parent, err)
	}
	var name string
	if err := pool.QueryRow(t.Context(), "SELECT name FROM projects WHERE tenant_id='tenant-a' AND code='MENU-UPGRADE'").Scan(&name); err != nil || name != "Project before upgrade" {
		t.Fatalf("upgrade should preserve project records: name=%q, err=%v", name, err)
	}
}
