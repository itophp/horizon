//go:build integration

package tests

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"horizon/deployment/database"
	gen "horizon/foundation/gen/capability"
	"horizon/foundation/system/navigation"
)

func TestNavigationTenantPlacements(t *testing.T) {
	handler, pool, root := iamFixture(t)
	if _, err := pool.Exec(t.Context(), "DROP TABLE runtime_menu_placements"); err != nil {
		t.Fatal(err)
	}
	upgrade := func() {
		t.Helper()
		if created, err := database.Initialize(t.Context(), pool.Config().ConnString(), database.Options{}); err != nil || created {
			t.Fatalf("schema upgrade: %t %v", created, err)
		}
	}
	upgrade()
	client := loginTenantIAM(t, handler, root.Username, "tenant-a")
	read := func() navigation.Bootstrap {
		t.Helper()
		return decodeData[navigation.Bootstrap](t, client.request(t, http.MethodPost, "/api/capabilities/navigation.menu.read", map[string]any{
			"version": "3.0.0", "input": map[string]any{},
		}, true))
	}
	find := func(list navigation.Bootstrap, key string) navigation.MenuItem {
		t.Helper()
		for _, item := range list.Items {
			if item.Key == key {
				return item
			}
		}
		t.Fatalf("missing menu %q", key)
		return navigation.MenuItem{}
	}
	save := func(id, revision, key string) *httptest.ResponseRecorder {
		t.Helper()
		return client.request(t, http.MethodPost, "/api/capabilities/navigation.menu.order", map[string]any{
			"version": "2.0.0", "idempotencyKey": id,
			"input": map[string]any{
				"revision": revision, "orders": []map[string]any{{"key": key, "domain": "system", "group": "configuration", "sort": 1}},
				"domains": []any{}, "groups": []any{},
			},
		}, true)
	}
	const project = "projects/project.list"
	initial := read()
	before := find(initial, project)
	mail := find(initial, "mail/mail.inbox")
	if initial.Revision != "0" || before.Position == nil || mail.Position == nil ||
		before.Position.Domain != "collaboration" || before.Position.Domain != mail.Position.Domain ||
		before.Position.Group != "projects" || mail.Position.Group != "mail" ||
		before.ApplicationID != "projects" || mail.ApplicationID != "mail" {
		t.Fatalf("unexpected plugin menu paths: %+v %+v", before, mail)
	}
	checkSucceeded(t, save("place", initial.Revision, project))
	checkSucceeded(t, save("place", initial.Revision, project))
	upgrade()
	current := read()
	after := find(current, project)
	if current.Revision != "1" || after.Sort != 1 || after.Position.Domain != "system" || after.Position.Group != "configuration" ||
		after.ApplicationID != before.ApplicationID || after.Route != before.Route || after.Position.Recommended != before.Position.Recommended {
		t.Fatalf("placement changed source or failed to persist: %+v %+v", before, after)
	}
	stale := decodeBody[gen.CapabilityResult](t, save("stale", initial.Revision, project))
	if stale.Status != "failed" || stale.ErrorCode != "conflict" {
		t.Fatalf("expected revision conflict, got %+v", stale)
	}
	checkStatus(t, save("hidden", current.Revision, "projects/project.detail"), http.StatusForbidden)
	if _, err := pool.Exec(t.Context(), "UPDATE runtime_application_states SET enabled=false WHERE tenant_id='tenant-a' AND application_id='projects'"); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, save("inactive", current.Revision, project), http.StatusForbidden)
	checkSucceeded(t, save("other", current.Revision, "platform/ai"))
	if _, err := pool.Exec(t.Context(), "UPDATE runtime_application_states SET enabled=true WHERE tenant_id='tenant-a' AND application_id='projects'"); err != nil {
		t.Fatal(err)
	}
	final := read()
	if final.Revision != "2" || find(final, project).Position.Domain != "system" {
		t.Fatal("patch discarded another menu")
	}
	var written, outbox int
	if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM runtime_menu_placements WHERE tenant_id='tenant-a' AND revision=2),
	  (SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type='navigation.menu.ordered')`).Scan(&written, &outbox); err != nil || written != 1 || outbox != 2 {
		t.Fatalf("expected two effective updates: rows=%d events=%d err=%v", written, outbox, err)
	}
}
