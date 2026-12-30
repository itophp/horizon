//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func TestRuntimeBaselinesWithRetainedSnapshot(t *testing.T) {
	var oldDigest string
	handler, pool, _ := iamFixture(t, func(_ *identity.Service, pool *pgxpool.Pool, _ *genidentity.AccountRecord) {
		// The previous deployment compiled the same package with different
		// capability metadata. Reconciliation must keep that immutable row.
		module := &applicationruntime.Module{}
		(app.CapabilityModules{Registration: deployment.Register(nil), Runtime: module}).Entries()
		for _, source := range module.Versions {
			if source.ID != "projects" || source.PluginVersion != "2.0.7" {
				continue
			}
			source.MetadataVersion = contracts.Digest(contracts.Input{"catalog": "previous"})
			oldDigest = contracts.Digest(contracts.Input{"definition": source})
			raw, err := json.Marshal(source)
			if err != nil {
				t.Fatal(err)
			}
			n, err := dbgen.New(pool).RuntimeRegisterSnapshot(t.Context(), dbgen.RuntimeRegisterSnapshotParams{
				Digest: oldDigest, PluginID: source.Source, PluginVersion: source.PluginVersion,
				ApplicationID: source.ID, BaseVersion: source.Version, Definition: raw, ContractsDigest: source.MetadataVersion,
			})
			if err != nil || n != 1 {
				t.Fatalf("register prior snapshot: %d, %v", n, err)
			}
			return
		}
		t.Fatal("missing historical package")
	})
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	input := map[string]any{"applicationId": "projects"}
	list := decodeData[ar.DefinitionBaselineList](t, client.invoke(t, "application.runtime.definition.baselines", input, true))
	var target string
	for _, item := range list.Items {
		if item.Digest == oldDigest || item.PluginVersion == "2.0.7" {
			t.Fatal("offered a retained snapshot as a trusted rebase target")
		}
		if item.PluginVersion == "2.0.11" {
			target = item.Digest
		}
	}
	if target == "" {
		t.Fatal("missing current baseline")
	}
	input["targetDigest"] = target
	checkSucceeded(t, client.invoke(t, "application.runtime.definition.rebase.check", input, true))
	input["targetDigest"] = oldDigest
	input["revision"] = 1
	for _, name := range []string{"application.runtime.definition.rebase.check", "application.runtime.definition.rebase"} {
		result := invokeCapability(t, client, name, map[string]any{"input": input, "idempotencyKey": "untrusted-" + name})
		if result.Status != "failed" || result.ErrorCode != "unavailable" {
			t.Fatalf("%s accepted or lost the retained snapshot: %+v", name, result)
		}
	}
	if _, err := dbgen.New(pool).RuntimeDefinitionSnapshot(t.Context(), oldDigest); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimePackageHistory(t *testing.T) {
	for _, probe := range []string{"upgrade_then_rollback", "uninstall_then_install_latest"} {
		t.Run(probe, func(t *testing.T) {
			// As in TestRuntimeUpgradeIgnoresUnrelatedLegacyDefinition, simulate
			// an older installation before the deployment builds its first head.
			handler, pool, _ := iamFixture(t, func(_ *identity.Service, pool *pgxpool.Pool, _ *genidentity.AccountRecord) {
				tag, err := pool.Exec(t.Context(), "UPDATE runtime_installations SET version='2.0.4' WHERE tenant_id='tenant-a' AND plugin_id='com.horizon.projects'")
				if err != nil || tag.RowsAffected() != 1 {
					t.Fatalf("prepare fixture: %v %v", tag, err)
				}
			})
			client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
			state := func() (string, string, int64) {
				t.Helper()
				var version, published, status, previous, candidate string
				var revision int64
				err := pool.QueryRow(t.Context(), `SELECT i.version,h.published_version,i.revision,i.status,i.previous_version,h.proposal_version
					FROM runtime_installations i JOIN runtime_application_heads h USING (tenant_id,plugin_id)
					WHERE i.tenant_id='tenant-a' AND i.plugin_id='com.horizon.projects' AND h.application_id='projects'`).
					Scan(&version, &published, &revision, &status, &previous, &candidate)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("package=%s previous=%q status=%s revision=%d published=%s proposal=%q", version, previous, status, revision, published, candidate)
				return version, published, revision
			}
			version, published, revision := state()
			if version != "2.0.4" || published != "2.0.4.0" {
				t.Fatal("unexpected fixture versions")
			}
			command := func(action, target string) {
				t.Helper()
				input := map[string]any{"pluginId": "com.horizon.projects", "revision": revision}
				if target != "" {
					input["version"] = target
				}
				w := client.invoke(t, "application.runtime.installation."+action, input, true)
				version, published, revision = state()
				checkSucceeded(t, w)
				if published != version+".0" {
					t.Fatalf("%s left package %s pointing at %s", action, version, published)
				}
			}
			if probe == "upgrade_then_rollback" {
				var before, after string
				lookup := func(dst *string) {
					if err := pool.QueryRow(t.Context(), `SELECT digest FROM runtime_application_versions WHERE
						tenant_id='tenant-a' AND application_id='projects' AND version='2.0.4.0'`).Scan(dst); err != nil {
						t.Fatal(err)
					}
				}
				lookup(&before)
				command("upgrade", "2.0.7")
				command("rollback", "2.0.4")
				if version != "2.0.4" {
					t.Fatal("rollback did not restore the previous package")
				}
				lookup(&after)
				if before != after {
					t.Fatal("rollback rewrote the immutable revision")
				}
				command("upgrade", "2.0.7")
			} else {
				command("uninstall", "")
				command("install", "2.0.7")
				var status string
				if err := pool.QueryRow(t.Context(), `SELECT status FROM runtime_installations
					WHERE tenant_id='tenant-a' AND plugin_id='com.horizon.projects'`).Scan(&status); err != nil || status != "installed" {
					t.Fatalf("unexpected reinstallation status %q: %v", status, err)
				}
				command("enable", "")
				if version != "2.0.7" {
					t.Fatal("reinstall did not enable the requested package")
				}
			}
			resolved := decodeData[map[string]any](t, client.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "projects"}, true))
			if resolved["applicationVersion"] != published {
				t.Fatalf("resolve returned %v, want %s", resolved["applicationVersion"], published)
			}
		})
	}
}

func TestRuntimeReinstallPreservesPendingAndCustomizedDefinitions(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	app := map[string]any{"applicationId": "projects"}
	call := func(name string, input map[string]any) map[string]any {
		t.Helper()
		return decodeData[map[string]any](t, client.invoke(t, "application.runtime."+name, input, true))
	}
	base := call("definition.get", app)
	call("definition.propose", map[string]any{
		"applicationId": "projects", "baseVersion": base["version"], "revision": base["revision"],
		"changes": []any{map[string]any{"section": "navigation", "id": "project.list", "operation": "upsert", "value": `{"pageId":"project.list","labelKey":"projects:heading","icon":"boxes"}`}},
	})
	proposal := call("definition.get", app)
	for _, publish := range []bool{false, true} {
		if publish {
			call("definition.publish", map[string]any{"applicationId": "projects", "version": proposal["version"], "digest": proposal["digest"], "revision": proposal["revision"]})
		}
		var revision int64
		const plugin = "com.horizon.projects"
		if err := pool.QueryRow(t.Context(), `SELECT revision FROM runtime_installations WHERE tenant_id='tenant-a' AND plugin_id=$1`, plugin).Scan(&revision); err != nil {
			t.Fatal(err)
		}
		call("installation.uninstall", map[string]any{"pluginId": plugin, "revision": revision})
		result := invokeCapability(t, client, "application.runtime.installation.install", map[string]any{"idempotencyKey": fmt.Sprintf("cross-version-%v", publish), "input": map[string]any{"pluginId": plugin, "version": "2.0.4"}})
		if result.Status != "failed" || result.ErrorCode != "conflict" {
			t.Fatalf("unreviewed reinstall with published=%v: %+v", publish, result)
		}
		call("installation.install", map[string]any{"pluginId": plugin, "version": "2.0.11"})
		if err := pool.QueryRow(t.Context(), `SELECT revision FROM runtime_installations WHERE tenant_id='tenant-a' AND plugin_id=$1`, plugin).Scan(&revision); err != nil {
			t.Fatal(err)
		}
		call("installation.enable", map[string]any{"pluginId": plugin, "revision": revision})
		restored := call("definition.get", app)
		if restored["version"] != proposal["version"] || restored["digest"] != proposal["digest"] {
			t.Fatal("lost reviewed tenant definition")
		}
	}
}
