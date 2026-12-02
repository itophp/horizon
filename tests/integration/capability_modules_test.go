//go:build integration

package tests

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"horizon/deployment/database"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/outbox"

	"horizon/foundation/integrations/mcp"
	"horizon/foundation/system/dictionaries"
	"horizon/foundation/system/files"
	"horizon/foundation/system/notifications"
	"horizon/foundation/system/settings"
	"horizon/internal/repository/dbgen"
)

func assignNotificationDepartment(t *testing.T, pool *pgxpool.Pool, accountID int64) int64 {
	t.Helper()
	var departmentID int64
	if err := pool.QueryRow(t.Context(), `
		WITH department AS (
			INSERT INTO identity_departments(tenant_id, organization_id, name, code, status)
			SELECT tenant_id, id, 'Notification recipients', 'NOTICE-RECIPIENTS', 'active'
			FROM identity_organizations WHERE tenant_id = 'tenant-a'
			RETURNING tenant_id, organization_id, id
		)
		INSERT INTO identity_department_memberships(tenant_id, account_id, organization_id, department_id)
		SELECT tenant_id, $1, organization_id, id FROM department
		RETURNING department_id`, accountID).Scan(&departmentID); err != nil {
		t.Fatal(err)
	}
	return departmentID
}

// TestModuleCapabilitiesClosedLoop proves that the migrated business modules are
// reachable only through the gateway and that their writes publish events. It
// replaces the removed per-module REST suites: the domain behaviour is the same,
// the entry point is now one contract.
func TestModuleCapabilitiesClosedLoop(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	relay := outbox.NewRelay(pool, eventhub.NewHub())

	t.Run("settings draft publishes and emits an event", func(t *testing.T) {
		workspace := decodeData[settings.SettingsWorkspace](t, owner.invoke(t, "settings.workspace.read", map[string]any{
			"targetKind": "workspace", "targetId": 0,
		}, true))
		draft := decodeData[settings.ChangeRecord](t, owner.invoke(t, "settings.draft.create", map[string]any{
			"target":       map[string]any{"kind": "workspace", "id": 0},
			"baseRevision": workspace.Revision,
			"reason":       "capability test rollout",
			"changes":      []map[string]any{{"key": "branding.name", "operation": "set", "value": `"Capability"`}},
		}, true))
		if draft.ID == 0 {
			t.Fatal("draft was not created")
		}
		proof := decodeData[settings.ReauthProof](t, owner.invoke(t, "settings.password.verify", map[string]any{
			"password": "TestOnly!2026Secure", "operation": "settings.publish",
			"resourceId": draft.ID, "revision": workspace.Revision,
		}, true))
		published := decodeData[settings.ChangeRecord](t, owner.invoke(t, "settings.draft.publish", map[string]any{
			"id": draft.ID, "baseRevision": workspace.Revision, "proof": proof.Proof,
		}, true))
		if published.Revision <= workspace.Revision {
			t.Fatalf("revision did not advance: %d -> %d", workspace.Revision, published.Revision)
		}
		assertEvent(t, owner, relay, "settings.published")
	})

	t.Run("file upload is audited and replay safe", func(t *testing.T) {
		const username = "attachment-uploader"
		account := decodeData[genidentity.AccountRecord](t, owner.invoke(t, "identity.account.create", map[string]any{
			"username": username, "fullName": "Attachment uploader", "initialStatus": "active", "password": accountCompletionPassword,
		}, true))
		seedTenantRole(t, pool, "tenant-a", username, root.ID, account.ID, []*genidentity.PermissionGrant{
			{Permission: "file.upload", Effect: "allow", Scope: "OWN"},
			{Permission: "file.list.read", Effect: "allow", Scope: "OWN"},
			{Permission: "file.content.read", Effect: "allow", Scope: "OWN"},
			{Permission: "file.delete", Effect: "allow", Scope: "OWN"},
		})
		uploader := loginTenantIAM(t, handler, username, "tenant-a")
		content := base64.StdEncoding.EncodeToString([]byte("capability content"))
		input := map[string]any{"name": "capability.txt", "purpose": "attachment", "content": content}
		request := map[string]any{"input": input, "idempotencyKey": "upload-capability-attachment"}
		first := uploader.request(t, http.MethodPost, "/api/capabilities/file.upload", request, true)
		checkSucceeded(t, first)
		uploaded := decodeData[files.ManagedFile](t, first)
		if uploaded.ID == 0 || uploaded.Size == 0 {
			t.Fatalf("upload not persisted: %+v", uploaded)
		}
		replay := decodeData[files.ManagedFile](t, uploader.request(t, http.MethodPost, "/api/capabilities/file.upload", request, true))
		if replay.ID != uploaded.ID {
			t.Fatalf("upload replay created a second file: %d, want %d", replay.ID, uploaded.ID)
		}
		listed := decodeData[[]*files.ManagedFile](t, uploader.invoke(t, "file.list.read", map[string]any{}, true))
		if len(listed) == 0 {
			t.Fatal("uploaded file missing from the list")
		}
		downloaded := decodeData[files.FileContent](t, uploader.invoke(t, "file.content.read", map[string]any{"id": uploaded.ID}, true))
		if downloaded.Name != "capability.txt" {
			t.Fatalf("content mismatch: %+v", downloaded)
		}
		checkSucceeded(t, uploader.invoke(t, "file.delete", map[string]any{"id": uploaded.ID}, true))
		var audits int
		if err := pool.QueryRow(t.Context(), `SELECT count(DISTINCT action) FROM gov_audit
			WHERE tenant_id = 'tenant-a' AND actor_id = $1 AND scope_key = $2 AND resource_key = $3
			AND action IN ('files.create', 'files.delete')`, account.ID, fmt.Sprintf("account:%d", account.ID), fmt.Sprintf("file:%d", uploaded.ID)).Scan(&audits); err != nil || audits != 2 {
			t.Fatalf("want upload and deletion audit under the account scope, got %d: %v", audits, err)
		}
		assertEvent(t, owner, relay, "file.uploaded")
	})

	t.Run("notification send reaches the inbox and records the read", func(t *testing.T) {
		const recipientName = "announcement-recipient"
		recipientID := createIAMGovernanceUser(t, owner, recipientName)
		seedTenantRole(t, pool, "tenant-a", recipientName, root.ID, recipientID, []*genidentity.PermissionGrant{
			{Permission: "notification.sent.read", Effect: "allow", Scope: "ALL"},
			{Permission: "notification.inbox.mark_read", Effect: "allow", Scope: "OWN"},
		})
		recipient := loginTenantIAM(t, handler, recipientName, "tenant-a")
		input := map[string]any{
			"targets":  []map[string]any{{"kind": "account", "id": recipientID}},
			"title":    "Capability rollout",
			"markdown": "The **capability** gateway now owns every write.",
			"fileIds":  []int64{}, "email": false,
			"clientKey": "announce-capability-rollout",
		}
		checkStatus(t, owner.invoke(t, "notification.send", input, true), 403)
		departmentID := assignNotificationDepartment(t, pool, recipientID)
		checkStatus(t, recipient.invoke(t, "notification.send", input, true), 403)
		sent := decodeData[notifications.SentNotification](t, owner.invoke(t, "notification.send", input, true))
		if sent.ID == 0 || sent.RecipientCount != 1 {
			t.Fatalf("notification not delivered: %+v", sent)
		}
		replayed := decodeData[notifications.SentNotification](t, owner.invoke(t, "notification.send", input, true))
		if replayed.ID != sent.ID {
			t.Fatalf("replay produced a different announcement: %d, want %d", replayed.ID, sent.ID)
		}
		for _, check := range []struct {
			client iamClient
			count  int
		}{{owner, 1}, {recipient, 0}} {
			messages := decodeData[[]*notifications.SentNotification](t, check.client.invoke(t, "notification.sent.read", map[string]any{}, true))
			if len(messages) != check.count || check.count == 1 && messages[0].ID != sent.ID {
				t.Fatalf("unexpected sent history: %v", messages)
			}
		}
		inbox := func(client iamClient) []*notifications.InboxMessage {
			t.Helper()
			return decodeData[[]*notifications.InboxMessage](t, client.invoke(t, "notification.inbox.read", map[string]any{}, true))
		}
		messages := inbox(recipient)
		if len(messages) != 1 || messages[0].Title != sent.Title || messages[0].Markdown != input["markdown"] || messages[0].Read {
			t.Fatalf("recipient did not receive one unread copy of the reviewed announcement: %+v", messages)
		}
		if len(inbox(owner)) != 0 {
			t.Fatal("sender saw the recipient's inbox item")
		}
		marked := map[string]any{"id": messages[0].ID}
		checkSucceeded(t, recipient.invoke(t, "notification.inbox.mark_read", marked, true))
		if messages := inbox(recipient); len(messages) != 1 || !messages[0].Read {
			t.Fatalf("reading the item was not persisted: %+v", messages)
		}
		var auditCount int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM gov_audit
			WHERE tenant_id = 'tenant-a' AND action = 'notifications.send' AND scope_key = $1 AND resource_key = $2`,
			fmt.Sprintf("account:%d", root.ID), fmt.Sprintf("announcement:%d", sent.ID)).Scan(&auditCount); err != nil || auditCount != 1 {
			t.Fatalf("want one account-scoped send audit, got %d: %v", auditCount, err)
		}
		if _, err := pool.Exec(t.Context(), `DELETE FROM identity_department_memberships WHERE tenant_id = 'tenant-a' AND account_id = $1 AND department_id = $2`, recipientID, departmentID); err != nil {
			t.Fatal(err)
		}
		if len(inbox(recipient)) != 0 {
			t.Fatal("inbox item remained visible after the recipient lost their department assignment")
		}
		assertEvent(t, owner, relay, "notification.sent")
	})

	t.Run("dictionary catalog is readable through the contract", func(t *testing.T) {
		workspace := decodeData[dictionaries.DictionaryWorkspace](t, owner.invoke(t, "dictionary.list.read", map[string]any{
			"targetKind": "workspace", "targetId": 0,
		}, true))
		if workspace.Target == nil || workspace.Target.Kind != "workspace" {
			t.Fatalf("unexpected dictionary scope: %+v", workspace.Target)
		}
	})

	t.Run("mcp token lifecycle runs as capabilities", func(t *testing.T) {
		created := decodeData[mcp.MCPTokenCreated](t, owner.invoke(t, "mcp.token.create", map[string]any{
			"name": "capability acceptance", "password": "TestOnly!2026Secure",
			"days": 1,
		}, true))
		if created.Secret == "" || created.Token.ID == 0 {
			t.Fatal("token secret was not issued")
		}
		tokens := decodeData[[]*mcp.MCPToken](t, owner.invoke(t, "mcp.token.list", map[string]any{}, true))
		if len(tokens) == 0 {
			t.Fatal("issued token missing from the list")
		}
		checkSucceeded(t, owner.invoke(t, "mcp.token.revoke", map[string]any{
			"id": created.Token.ID, "password": "TestOnly!2026Secure",
		}, true))
		assertEvent(t, owner, relay, "mcp.token.created")
	})
}

func TestNotificationSenderScopeUpgradeInitializedSchema(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := t.Context()
	departmentID := assignNotificationDepartment(t, pool, root.ID)
	if _, err := pool.Exec(ctx, `ALTER TABLE gov_announcements ALTER COLUMN department_id SET NOT NULL`); err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	input := dbgen.GovCreateAnnouncementParams{
		TenantID: "tenant-a", SenderID: root.ID, DepartmentID: departmentID, ClientKey: "legacy-department-send",
		Title: "Department notice", Markdown: "Department notice", PayloadHash: "department", Targets: []byte(`[]`), RecipientCount: 1,
	}
	legacy, err := q.GovCreateAnnouncement(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if initialized, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{SkipAdministrator: true}); err != nil || initialized {
			t.Fatalf("schema update initialized=%t: %v", initialized, err)
		}
	}
	input.DepartmentID = 0
	input.ClientKey, input.Title, input.PayloadHash = "workspace-send", "Workspace notice", "workspace"
	workspace, err := q.GovCreateAnnouncement(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []struct {
		departmentID int64
		id           int64
	}{{departmentID, legacy.ID}, {0, workspace.ID}} {
		history, err := q.GovSentAnnouncements(ctx, dbgen.GovSentAnnouncementsParams{
			TenantID: "tenant-a", SenderID: root.ID, DepartmentID: expected.departmentID,
		})
		if err != nil || len(history) != 1 || history[0].ID != expected.id {
			t.Fatalf("sender context %d has unexpected history: %v, %v", expected.departmentID, history, err)
		}
	}
}

func TestNotificationInboxRequiresSessionWithoutInboxGrant(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	const inboxCapability = "notification.inbox.read"
	const username = "inbox-reader"
	account := decodeData[genidentity.AccountRecord](t, owner.invoke(t, "identity.account.create", map[string]any{
		"username": username, "fullName": username, "initialStatus": "active", "password": "TestOnly!2026Secure",
	}, true))
	seedTenantRole(t, pool, "tenant-a", username, root.ID, account.ID, []*genidentity.PermissionGrant{
		{Permission: "identity.accounts.read", Effect: "allow", Scope: "OWN"},
	})
	reader := loginTenantIAM(t, handler, username, "tenant-a")

	_, err := pool.Exec(t.Context(), `
		WITH request AS (
			INSERT INTO iam_temporary_requests(tenant_id, applicant_id, requested_grants, requested_minutes, reason, status)
			VALUES ('tenant-a', $1, '[]', 30, 'Inbox access test', 'rejected') RETURNING id
		), event AS (
			INSERT INTO gov_events(tenant_id, request_id, event, processed)
			SELECT 'tenant-a', id, 'rejected', true FROM request RETURNING id
		)
		INSERT INTO gov_notifications(tenant_id, event_id, recipient_id, payload)
		SELECT 'tenant-a', id, $1, '{"event":"rejected","title":"For the inbox reader","inApp":true}'::jsonb FROM event
		UNION ALL
		SELECT 'tenant-a', id, $2, '{"event":"rejected","title":"For the administrator","inApp":true}' FROM event
	`, account.ID, root.ID)
	if err != nil {
		t.Fatal(err)
	}

	input := map[string]any{}
	inbox := decodeData[[]*notifications.InboxMessage](t, reader.invoke(t, inboxCapability, input, true))
	if len(inbox) != 1 || inbox[0].Title != "For the inbox reader" {
		t.Fatalf("expected only the reader's notification, got %+v", inbox)
	}
	visitor := iamClient{handler: handler}
	checkStatus(t, visitor.invoke(t, inboxCapability, input, false), http.StatusUnauthorized)
	checkStatus(t, visitor.request(t, http.MethodPost, "/api/public/capabilities/"+inboxCapability,
		map[string]any{"version": "1.0.0", "input": input}, false), http.StatusNotFound)
}

// assertEvent waits briefly for the relay: the outbox commits with the business
// transaction, so the event is durable before the assertion starts.
func assertEvent(t *testing.T, client iamClient, relay *outbox.Relay, eventType string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := relay.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		response := client.request(t, "GET", "/api/capabilities/events", nil, false)
		checkStatus(t, response, 200)
		events := decodeBody[[]struct {
			Type string `json:"type"`
		}](t, response)
		for _, event := range events {
			if event.Type == eventType {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("event %s was not published", eventType)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
