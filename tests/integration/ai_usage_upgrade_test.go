//go:build integration

package tests

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestAIUsageBaselineUpgradesPublishedDashboard(t *testing.T) {
	for _, baseline := range []string{"1.0.0", "1.0.1"} {
		t.Run(baseline, func(t *testing.T) { checkAIUsageUpgrade(t, baseline) })
	}
}

func checkAIUsageUpgrade(t *testing.T, baseline string) {
	resolve := func(c iamClient) ar.ApplicationV2 {
		t.Helper()
		return decodeData[ar.ApplicationV2](t, c.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "ai-usage"}, true))
	}
	var previous ar.ApplicationV2
	handler, pool, _ := iamFixture(t, func(_ *identity.Service, pool *pgxpool.Pool, _ *genidentity.AccountRecord) {
		iam := identity.New(pool, false)
		core := governance.New(pool, iam, governance.Options{
			EncryptionKey: []byte("01234567890123456789012345678901"), PublicWorkspace: "tenant-a",
		})
		manager := deployment.BuiltinPlugins(core)
		// Start the historical deployment with only the selected baseline.
		manager.Catalog.Applications = slices.DeleteFunc(manager.Catalog.Applications, func(a ar.ApplicationV2) bool {
			return a.ID == "ai-usage" && a.Version > baseline
		})
		old, stop := transport.HandlerWithRegistration(app.System{}, core, deployment.WithPlugins(core, manager), iam)
		defer stop(t.Context())
		previous = resolve(loginTenantIAM(t, old, "root-admin", "tenant-a"))
		if previous.ApplicationVersion != baseline+".0" || previous.DefinitionDigest == "" {
			t.Fatalf("historical baseline was not active: %s", previous.ApplicationVersion)
		}
	})
	active := resolve(loginTenantIAM(t, handler, "root-admin", "tenant-a"))
	if active.Version != "1.0.2" || active.Source != previous.Source || active.DefinitionDigest == previous.DefinitionDigest {
		t.Fatalf("startup did not activate the new baseline: %s", active.ApplicationVersion)
	}
	var priorDigest, parent, installed, priorInstallation string
	err := pool.QueryRow(t.Context(), `SELECT prior.digest, current.parent_version, i.version, i.previous_version
		FROM runtime_application_versions current
		JOIN runtime_application_versions prior
		  ON (prior.tenant_id, prior.application_id, prior.version)=(current.tenant_id,current.application_id,current.parent_version)
		JOIN runtime_installations i ON i.tenant_id=current.tenant_id AND i.plugin_id='builtin:ai-usage'
		WHERE current.tenant_id='tenant-a' AND current.application_id='ai-usage' AND current.version=$1`, active.ApplicationVersion).
		Scan(&priorDigest, &parent, &installed, &priorInstallation)
	if err != nil || parent != previous.ApplicationVersion || priorDigest != previous.DefinitionDigest || installed != "1.0.2" || priorInstallation != baseline {
		t.Fatalf("installation %q from %q, parent %q, historical digest %q: %v", installed, priorInstallation, parent, priorDigest, err)
	}
}
