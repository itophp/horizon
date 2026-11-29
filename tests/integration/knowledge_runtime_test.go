//go:build integration

package tests

import (
	"testing"

	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
)

func TestKnowledgeRuntimeIsProvisionedAndProjectsPagePermissions(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	resolve := func(client iamClient) ar.ApplicationV2 {
		t.Helper()
		return decodeData[ar.ApplicationV2](t, client.invoke(t, "application.runtime.resolve", map[string]any{
			"applicationId": "knowledge",
		}, true))
	}

	full := resolve(root)
	if full.Source != "builtin:knowledge" || full.ApplicationVersion != "1.0.0.0" ||
		full.Protocol == nil || len(full.Protocol.Pages) != 2 {
		t.Fatalf("knowledge runtime application not provisioned: %s %s", full.Source, full.ApplicationVersion)
	}
	restarted := loginTenantIAM(t, newRuntimeHandler(pool, "tenant-a"), "root-admin", "tenant-a")
	if again := resolve(restarted); again.DefinitionDigest != full.DefinitionDigest {
		t.Fatal("reconciliation changed the published knowledge baseline")
	}

	reader := decodeData[genidentity.AccountRecord](t, root.invoke(t, "identity.account.create", map[string]any{
		"username": "catalog-reader", "fullName": "Catalog Reader",
		"initialStatus": "active", "password": "TestOnly!2026Secure",
	}, true))
	seedTenantRole(t, pool, "tenant-a", "knowledge-catalog-reader", admin.ID, reader.ID, []*genidentity.PermissionGrant{
		{Permission: "knowledge.query", Effect: "allow", Scope: "ALL"},
	})
	projected := resolve(loginIAM(t, handler, "catalog-reader"))
	if projected.Protocol == nil || len(projected.Protocol.Pages) != 1 || projected.Protocol.Pages[0].Route != "/knowledge" {
		t.Fatalf("query-only account received unexpected knowledge pages: %+v", projected.Protocol)
	}
	if len(projected.Protocol.Providers) != 1 || projected.Protocol.Providers[0].Capability.Name != "knowledge.query" {
		t.Fatalf("query-only account received unexpected providers: %+v", projected.Protocol.Providers)
	}
	if refs := ar.ProtocolPageCapabilityRefs(projected.Protocol.Pages[0]); len(refs) != 0 {
		t.Fatalf("query-only account received actions: %v", refs)
	}
}
