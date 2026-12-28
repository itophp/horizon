//go:build integration

package tests

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	genidentity "horizon/foundation/gen/identity"
	"horizon/internal/repository/dbgen"
)

func TestNavigationHomeWidgetAccessAndProjection(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	reader := func(name, permission string) (iamClient, int64) {
		t.Helper()
		id := createIAMGovernanceUser(t, admin, name)
		seedTenantRole(t, pool, "tenant-a", name, root.ID, id, []*genidentity.PermissionGrant{
			{Permission: permission, Effect: "allow", Scope: "ALL"},
		})
		return loginTenantIAM(t, handler, name, "tenant-a"), id
	}
	projectReader, memberID := reader("home-projects", "project.list")
	countReader, ownerID := reader("home-mail-count", "mail.message.unread.count")
	const capability = "navigation.home.widget"
	mail := map[string]any{"key": "mail.unread", "version": "1.0.0"}
	projects := map[string]any{"key": "projects.mine", "version": "1.0.0"}
	check := func(actor iamClient, input, want map[string]any) {
		t.Helper()
		// Compare the complete response data, including the absence of IDs,
		// provider fields, owner details and other unrequested data.
		got := decodeData[map[string]any](t, actor.invoke(t, capability, input, true))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected %s projection: got %+v, want %+v", input["key"], got, want)
		}
	}
	checkStatus(t, projectReader.invoke(t, capability, mail, true), http.StatusForbidden)
	checkStatus(t, countReader.invoke(t, capability, projects, true), http.StatusForbidden)
	checkStatus(t, admin.invoke(t, capability, map[string]any{"key": "mail.unread", "version": "2.0.0"}, true), http.StatusForbidden)
	checkStatus(t, admin.invoke(t, capability, map[string]any{"key": "project.list", "version": "1.0.0"}, true), http.StatusForbidden)
	checkStatus(t, admin.invoke(t, capability, map[string]any{
		"key": "projects.mine", "version": "1.0.0", "provider": "mail.unread",
	}, true), http.StatusBadRequest)

	// Reading the aggregate does not grant access to the inbox or its route.
	layout := readHomeLayout(t, countReader)
	if len(layout.Widgets) != 1 || layout.Widgets[0].Key != "mail.unread" || layout.Widgets[0].MenuKey != "" {
		t.Fatalf("count-only grant exposed a destination: %+v", layout.Widgets)
	}
	check(countReader, mail, map[string]any{"count": float64(0)})
	q := dbgen.New(pool)
	box, err := q.MailMailboxCreate(t.Context(), dbgen.MailMailboxCreateParams{
		TenantID: "tenant-a", OwnerAccountID: ownerID, Name: "Home mailbox", EmailAddress: "home@example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.MailMessageCreate(t.Context(), dbgen.MailMessageCreateParams{
		TenantID: "tenant-a", OwnerAccountID: ownerID, MailboxID: box, Direction: "inbound", Folder: "inbox",
		ProviderUid: "home-unread", Subject: "Private message", OccurredAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	check(countReader, mail, map[string]any{"count": float64(1)})
	check(admin, mail, map[string]any{"count": float64(0)})
	checkStatus(t, admin.invoke(t, capability, map[string]any{
		"key": "mail.unread", "version": "1.0.0", "mailboxId": box,
	}, true), http.StatusBadRequest)

	// Even with ALL for the project.list action, the provider still enforces
	// current membership. The card can expose only title, status and due date.
	shared := createProjectFixture(t, admin, map[string]any{
		"name": "Shared project", "code": "HOME-SHARED", "dueDate": "2030-04-15",
	}, "home-shared")
	createProjectFixture(t, admin, map[string]any{"name": "Private project", "code": "HOME-PRIVATE"}, "home-private")
	empty := map[string]any{"rows": []any{}}
	check(projectReader, projects, empty)
	member := map[string]any{"projectId": shared.Data.(map[string]any)["id"], "accountId": memberID}
	checkSucceeded(t, admin.invoke(t, "project.member.add", member, true))
	check(projectReader, projects, map[string]any{"rows": []any{
		map[string]any{"title": "Shared project", "status": "active", "dueDate": "2030-04-15"},
	}})
	checkSucceeded(t, admin.invoke(t, "project.member.remove", member, true))
	check(projectReader, projects, empty)
	tag, err := pool.Exec(t.Context(), "UPDATE runtime_application_states SET enabled=false WHERE tenant_id='tenant-a' AND application_id='projects'")
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("disable projects: %v %v", tag, err)
	}
	checkStatus(t, admin.invoke(t, capability, projects, true), http.StatusForbidden)
	check(countReader, mail, map[string]any{"count": float64(1)})
}
