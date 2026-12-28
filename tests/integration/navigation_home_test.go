//go:build integration

package tests

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"horizon/deployment/database"
	gen "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/navigation"
	"horizon/internal/repository/dbgen"
)

func readHomeLayout(t *testing.T, c iamClient) navigation.HomeLayout {
	t.Helper()
	layout := decodeData[navigation.HomeLayout](t, c.invoke(t, "navigation.home.read", map[string]any{}, true))
	if layout.Revision == "" || layout.Widgets == nil || layout.Items == nil || layout.Defaults == nil {
		t.Fatalf("incomplete layout: %+v", layout)
	}
	return layout
}

func layoutEdit(revision string, items []navigation.HomeSlot) map[string]any {
	return map[string]any{"revision": revision, "items": items}
}

func TestNavigationHomeLayout(t *testing.T) {
	handler, pool, root := iamFixture(t)
	client := loginTenantIAM(t, handler, root.Username, "tenant-a")
	ctx := t.Context()
	initial := readHomeLayout(t, client)
	mail := navigation.HomeSlot{Key: "mail.unread", Version: "1.0.0", Size: "half"}
	project := navigation.HomeSlot{Key: "projects.mine", Version: "1.0.0", Size: "half"}
	if !slices.Equal(initial.Items, initial.Defaults) || !slices.Equal(initial.Defaults, []navigation.HomeSlot{mail, project}) {
		t.Fatalf("unexpected initial recommendations: %+v", initial)
	}
	project.Size = "full"
	selected := []navigation.HomeSlot{project, mail}
	edit := layoutEdit(initial.Revision, selected)
	checkStatus(t, client.invoke(t, "navigation.home.save", edit, false), http.StatusForbidden)
	checkStatus(t, client.invoke(t, "navigation.home.read", map[string]any{"accountId": root.ID}, true), http.StatusBadRequest)
	request := map[string]any{"input": edit, "idempotencyKey": "home-initial-save"}
	saved := invokeCapability(t, client, "navigation.home.save", request)
	replay := invokeCapability(t, client, "navigation.home.save", request)
	if saved.Status != "succeeded" || len(saved.EventIds) != 1 || !replay.Replayed || replay.InvocationID != saved.InvocationID {
		t.Fatalf("save and replay: %+v, %+v", saved, replay)
	}
	current := readHomeLayout(t, client)
	if current.Revision == initial.Revision || saved.Data.(map[string]any)["revision"] != current.Revision ||
		!slices.Equal(current.Items, selected) || !slices.Equal(current.Defaults, initial.Defaults) {
		t.Fatalf("layout change was not persisted: %+v", current)
	}
	fail := func(input map[string]any, code string) {
		t.Helper()
		response := client.invoke(t, "navigation.home.save", input, true)
		result := decodeBody[gen.CapabilityResult](t, response)
		if result.Status != "failed" || result.ErrorCode != code {
			t.Fatalf("expected failed %s: %s", code, response.Body)
		}
	}
	fail(edit, "conflict")
	fail(layoutEdit(current.Revision, []navigation.HomeSlot{project, project}), "invalid")
	invalid := project
	invalid.Version = "2.0.0"
	fail(layoutEdit(current.Revision, []navigation.HomeSlot{invalid}), "invalid")
	invalid = project
	invalid.Size = "extra"
	fail(layoutEdit(current.Revision, []navigation.HomeSlot{invalid}), "invalid")

	toggle := func(enabled bool) {
		t.Helper()
		tag, err := pool.Exec(ctx, "UPDATE runtime_application_states SET enabled=$1 WHERE tenant_id='tenant-a' AND application_id='projects'", enabled)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("toggle projects: %v, %v", tag, err)
		}
	}
	toggle(false)
	partial := readHomeLayout(t, client)
	if partial.Revision == current.Revision || !slices.Equal(partial.Items, []navigation.HomeSlot{mail}) ||
		!slices.Equal(partial.Defaults, partial.Items) || len(partial.Widgets) != 1 || partial.Widgets[0].Key != mail.Key {
		t.Fatalf("disabled application remains visible: %+v", partial)
	}
	empty := []navigation.HomeSlot{}
	fail(layoutEdit(current.Revision, empty), "conflict")
	checkStatus(t, client.invoke(t, "navigation.home.save", layoutEdit(partial.Revision, selected), true), http.StatusForbidden)
	checkSucceeded(t, client.invoke(t, "navigation.home.save", layoutEdit(partial.Revision, empty), true))
	blank := readHomeLayout(t, client)
	if len(blank.Items) != 0 || len(blank.Defaults) != 1 {
		t.Fatalf("explicitly empty layout repopulated: %+v", blank)
	}
	toggle(true)
	fail(layoutEdit(blank.Revision, empty), "conflict")
	if restored := readHomeLayout(t, client); !slices.Equal(restored.Items, []navigation.HomeSlot{project}) {
		t.Fatalf("hidden preference was lost: %+v", restored)
	}
	var version, events int
	if err := pool.QueryRow(ctx, `SELECT revision,
	    (SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type='navigation.home.saved')
	    FROM runtime_home_layouts WHERE tenant_id='tenant-a' AND account_id=$1`, root.ID).Scan(&version, &events); err != nil || version != 2 || events != 2 {
		t.Fatalf("only two accepted writes should persist: revision=%d events=%d err=%v", version, events, err)
	}
}

func TestNavigationHomeLayoutRevocation(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	id := createIAMGovernanceUser(t, admin, "home-reader")
	seedTenantRole(t, pool, "tenant-a", "home-reader-base", root.ID, id, []*genidentity.PermissionGrant{
		{Permission: "identity.accounts.read", Scope: "ALL", Effect: "allow"},
	})
	reader := loginTenantIAM(t, handler, "home-reader", "tenant-a")
	initial := readHomeLayout(t, reader)
	if len(initial.Widgets)+len(initial.Items)+len(initial.Defaults) != 0 {
		t.Fatalf("unexpected widgets before grant: %+v", initial)
	}
	role := checkIAMInvocation(t, admin.invoke(t, "identity.role.create", map[string]any{
		"name": "Home project reader", "code": "home-project", "description": "", "status": "active",
		"grants": []map[string]any{{"permission": "project.list", "effect": "allow", "scope": "ALL"}},
	}, true))
	grant := func() map[string]any {
		t.Helper()
		return checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.create", map[string]any{
			"accountId": id, "roleId": role["id"], "minutes": 30, "reason": "Verify home widget authorization",
		}, true))
	}
	active := grant()
	allowed := readHomeLayout(t, reader)
	if len(allowed.Items) != 1 || allowed.Items[0].Key != "projects.mine" {
		t.Fatalf("grant did not expose the expected widget: %+v", allowed)
	}
	allowed.Items[0].Size = "full"
	checkSucceeded(t, reader.invoke(t, "navigation.home.save", layoutEdit(allowed.Revision, allowed.Items), true))
	checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.revoke", map[string]any{"id": active["id"]}, true))
	revoked := readHomeLayout(t, reader)
	if len(revoked.Widgets)+len(revoked.Items)+len(revoked.Defaults) != 0 {
		t.Fatalf("revoked widget leaked: %+v", revoked)
	}
	checkStatus(t, reader.invoke(t, "navigation.home.save", layoutEdit(revoked.Revision, allowed.Items), true), http.StatusForbidden)
	checkSucceeded(t, reader.invoke(t, "navigation.home.save", layoutEdit(revoked.Revision, revoked.Items), true))
	grant()
	if restored := readHomeLayout(t, reader); !slices.Equal(restored.Items, allowed.Items) {
		t.Fatalf("restoring a grant should restore its saved preference: %+v", restored)
	}
	if adminLayout := readHomeLayout(t, admin); !slices.Equal(adminLayout.Items, adminLayout.Defaults) {
		t.Fatalf("another account's edits leaked: %+v", adminLayout)
	}
}

func TestNavigationHomeLayoutUpgradeAndConcurrency(t *testing.T) {
	handler, pool, root := iamFixture(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "DROP TABLE runtime_home_layouts"); err != nil {
		t.Fatal(err)
	}
	upgrade := func() {
		t.Helper()
		if created, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{}); created || err != nil {
			t.Fatalf("upgrade should preserve existing installation: %t %v", created, err)
		}
	}
	upgrade()
	client := loginTenantIAM(t, handler, root.Username, "tenant-a")
	// Competing drafts on both the initial insert and the next update must
	// produce one commit and one conflict, regardless of transaction ordering.
	for range 2 {
		before := readHomeLayout(t, client)
		if len(before.Defaults) < 2 {
			t.Fatalf("need two concurrent choices: %+v", before)
		}
		start := make(chan struct{})
		responses := make(chan *httptest.ResponseRecorder, 2)
		for i := range 2 {
			go func() {
				<-start
				responses <- client.request(t, http.MethodPost, "/api/capabilities/navigation.home.save", map[string]any{
					"input":          layoutEdit(before.Revision, before.Defaults[i:i+1]),
					"idempotencyKey": before.Revision + "-" + before.Defaults[i].Key,
				}, true)
			}()
		}
		close(start)
		var success, conflict int
		for range 2 {
			response := <-responses
			checkStatus(t, response, http.StatusOK)
			result := decodeBody[gen.CapabilityResult](t, response)
			switch {
			case result.Status == "succeeded" && len(result.EventIds) == 1:
				success++
			case result.Status == "failed" && result.ErrorCode == "conflict":
				conflict++
			default:
				t.Fatalf("unexpected concurrent save: %s", response.Body)
			}
		}
		if success != 1 || conflict != 1 {
			t.Fatalf("concurrent saves: success=%d conflict=%d", success, conflict)
		}
	}
	upgrade()
	var owner dbgen.HomeLayoutParams
	if err := pool.QueryRow(ctx, `SELECT tenant_id, account_id, identity_binding_id, acting_organization_id, portal
	    FROM runtime_home_layouts WHERE tenant_id='tenant-a' AND account_id=$1`, root.ID).
		Scan(&owner.TenantID, &owner.AccountID, &owner.IdentityBindingID, &owner.ActingOrganizationID, &owner.Portal); err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	for _, change := range []func(*dbgen.HomeLayoutParams){
		func(p *dbgen.HomeLayoutParams) { p.TenantID = "tenant-b" },
		func(p *dbgen.HomeLayoutParams) { p.AccountID++ },
		func(p *dbgen.HomeLayoutParams) { p.IdentityBindingID += "-other" },
		func(p *dbgen.HomeLayoutParams) { p.ActingOrganizationID++ },
		func(p *dbgen.HomeLayoutParams) { p.Portal += "-other" },
	} {
		other := owner
		change(&other)
		if _, err := q.HomeLayout(ctx, other); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("read crossed scope %+v: %v", other, err)
		}
		if row, err := q.SaveHomeLayout(ctx, dbgen.SaveHomeLayoutParams{
			TenantID: other.TenantID, AccountID: other.AccountID, IdentityBindingID: other.IdentityBindingID,
			ActingOrganizationID: other.ActingOrganizationID, Portal: other.Portal, Items: []byte("[]"),
		}); err != nil || row.Revision != 1 {
			t.Fatalf("write crossed scope %+v: %+v %v", other, row, err)
		}
	}
	if row, err := q.HomeLayout(ctx, owner); err != nil || row.Revision != 2 || len(readHomeLayout(t, client).Items) != 1 {
		t.Fatalf("upgrade or unrelated edits changed saved layout: %+v %v", row, err)
	}
}
