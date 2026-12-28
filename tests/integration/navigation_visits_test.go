//go:build integration

package tests

import (
	"net/http"
	"slices"
	"testing"

	"horizon/deployment/database"
	genidentity "horizon/foundation/gen/identity"
	"horizon/internal/repository/dbgen"
)

func TestNavigationPersonalShortcuts(t *testing.T) {
	handler, pool, root := iamFixture(t)
	client := loginTenantIAM(t, handler, root.Username, "tenant-a")
	read := func(t *testing.T, client iamClient) []string {
		t.Helper()
		result := decodeData[struct {
			Items     []struct{ Key string }
			Shortcuts []string
		}](t, client.request(t, http.MethodPost, "/api/capabilities/navigation.menu.read", map[string]any{
			"version": "3.0.0", "input": map[string]any{},
		}, true))
		if result.Shortcuts == nil || len(result.Shortcuts) != min(len(result.Items), 8) {
			t.Fatalf("incomplete shortcuts %v for %d visible menus", result.Shortcuts, len(result.Items))
		}
		for i, key := range result.Shortcuts {
			if !slices.ContainsFunc(result.Items, func(item struct{ Key string }) bool { return item.Key == key }) ||
				slices.Contains(result.Shortcuts[:i], key) {
				t.Fatalf("invisible or duplicate shortcut %q in %v", key, result.Shortcuts)
			}
		}
		return result.Shortcuts
	}
	if got := read(t, client); len(got) != 8 {
		t.Fatalf("expected eight starter shortcuts, got %v", got)
	}
	const project = "projects/project.list"
	activation := map[string]any{"key": project}
	input := map[string]any{"input": activation, "idempotencyKey": "navigation-personal-visit"}
	first := invokeCapability(t, client, "navigation.menu.visit", input)
	replay := invokeCapability(t, client, "navigation.menu.visit", input)
	if first.Status != "succeeded" || len(first.EventIds) != 1 || !replay.Replayed || replay.InvocationID != first.InvocationID {
		t.Fatalf("expected a single activation: %+v / %+v", first, replay)
	}
	checkSucceeded(t, client.invoke(t, "navigation.menu.visit", map[string]any{"key": "platform/ai"}, true))
	if got := read(t, client); got[0] != "platform/ai" || got[1] != project {
		t.Fatalf("equal visit counts should use latest activation first, got %v", got)
	}
	checkSucceeded(t, client.invoke(t, "navigation.menu.visit", activation, true))
	if got := read(t, client); got[0] != project || got[1] != "platform/ai" {
		t.Fatalf("visit frequency should take priority, got %v", got)
	}
	checkStatus(t, client.invoke(t, "navigation.menu.visit", map[string]any{"key": "projects/project.detail"}, true), http.StatusForbidden)
	checkStatus(t, client.invoke(t, "navigation.menu.visit", activation, false), http.StatusForbidden)

	// The ranking must immediately follow Runtime visibility, even while
	// historical counters for a disabled application are still present.
	tag, err := pool.Exec(t.Context(), "UPDATE runtime_application_states SET enabled=false WHERE tenant_id='tenant-a' AND application_id='projects'")
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("disable project application: %v %v", tag, err)
	}
	checkStatus(t, client.invoke(t, "navigation.menu.visit", activation, true), http.StatusForbidden)
	if got := read(t, client); slices.Contains(got, project) || got[0] != "platform/ai" {
		t.Fatalf("disabled project remained in shortcuts: %v", got)
	}
	var visits, events int
	if err := pool.QueryRow(t.Context(), `SELECT
		(SELECT sum(visit_count) FROM runtime_menu_visits WHERE tenant_id='tenant-a' AND account_id=$1),
		(SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type='navigation.menu.visited')`,
		root.ID).Scan(&visits, &events); err != nil || visits != 3 || events != 3 {
		t.Fatalf("visit replay or rejected visit affected counters/outbox: visits=%d events=%d err=%v", visits, events, err)
	}

	t.Run("ordinary user's shortcuts follow live grants", func(t *testing.T) {
		id := createIAMGovernanceUser(t, client, "menu-visitor")
		seedTenantRole(t, pool, "tenant-a", "menu-visitor-base", root.ID, id, []*genidentity.PermissionGrant{
			{Permission: "identity.accounts.read", Scope: "ALL", Effect: "allow"},
		})
		role := checkIAMInvocation(t, client.invoke(t, "identity.role.create", map[string]any{
			"name": "Visit AI", "code": "visit-ai", "description": "", "status": "active",
			"grants": []map[string]any{{"permission": "assistant:use", "effect": "allow", "scope": "ALL"}},
		}, true))
		grant := checkIAMInvocation(t, client.invoke(t, "identity.roleGrant.create", map[string]any{
			"accountId": id, "roleId": role["id"], "minutes": 30, "reason": "Verify shortcut visibility",
		}, true))
		visitor := loginTenantIAM(t, handler, "menu-visitor", "tenant-a")
		checkStatus(t, visitor.invoke(t, "navigation.menu.visit", map[string]any{"key": "platform/settings"}, true), http.StatusForbidden)
		ai := map[string]any{"key": "platform/ai"}
		checkSucceeded(t, visitor.invoke(t, "navigation.menu.visit", ai, true))
		if got := read(t, visitor); len(got) == 0 || got[0] != "platform/ai" || slices.Contains(got, "platform/settings") {
			t.Fatalf("ordinary account did not get its own authorized shortcuts: %v", got)
		}
		checkIAMInvocation(t, client.invoke(t, "identity.roleGrant.revoke", map[string]any{"id": grant["id"]}, true))
		checkStatus(t, visitor.invoke(t, "navigation.menu.visit", ai, true), http.StatusForbidden)
		if got := read(t, visitor); slices.Contains(got, "platform/ai") {
			t.Fatalf("revoked menu remained in shortcuts: %v", got)
		}
	})
}

func TestMenuVisitUpgradeAndRankingScope(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "DROP TABLE runtime_menu_visits"); err != nil {
		t.Fatal(err)
	}
	upgrade := func() {
		t.Helper()
		if created, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{}); created || err != nil {
			t.Fatalf("upgrade should keep existing installation: %t %v", created, err)
		}
	}
	upgrade()
	// Deliberately high counts outside the active identity, period or menu set
	// must never displace the caller's visible shortcuts.
	if _, err := pool.Exec(ctx, `
		INSERT INTO runtime_menu_visits
			(tenant_id, account_id, identity_binding_id, acting_organization_id, portal, menu_id, visited_on, visit_count, last_visited_at)
		SELECT tenant, $1::bigint + account_offset, binding, org, portal, menu,
		       (now() AT TIME ZONE 'UTC')::date - age_days, visits, now() - age_days * interval '1 day'
		FROM (VALUES
			('tenant-b', 0, 'a', 1, 'p', 'other', 0, 100),
			('tenant-a', 1, 'a', 1, 'p', 'other', 0, 100),
			('tenant-a', 0, 'b', 1, 'p', 'other', 0, 100),
			('tenant-a', 0, 'a', 2, 'p', 'other', 0, 100),
			('tenant-a', 0, 'a', 1, 'q', 'other', 0, 100),
			('tenant-a', 0, 'a', 1, 'p', 'other', 30, 100),
			('tenant-a', 0, 'a', 1, 'p', 'hidden', 0, 100),
			('tenant-a', 0, 'a', 1, 'p', 'frequent', 29, 2),
			('tenant-a', 0, 'a', 1, 'p', 'frequent', 1, 2),
			('tenant-a', 0, 'a', 1, 'p', 'second', 0, 3),
			('tenant-a', 0, 'a', 1, 'p', 'third', 0, 3)
		) AS data(tenant, account_offset, binding, org, portal, menu, age_days, visits)`, root.ID); err != nil {
		t.Fatal(err)
	}
	upgrade()
	got, err := dbgen.New(pool).MenuVisitFrequent(ctx, dbgen.MenuVisitFrequentParams{
		TenantID: "tenant-a", AccountID: root.ID, IdentityBindingID: "a", ActingOrganizationID: 1, Portal: "p",
		MenuIds: []string{"other", "second", "frequent", "third"}, MaxResults: 8,
	})
	if err != nil || !slices.Equal(got, []string{"frequent", "second", "third"}) {
		t.Fatalf("expected isolated thirty-day counts and stable catalog tie-breaks, got %v: %v", got, err)
	}
}
