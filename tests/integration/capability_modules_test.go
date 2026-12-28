//go:build integration

package tests

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"horizon/deployment/database"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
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
	const badge = "notification.inbox.unread.count"
	checkBadge := func(want int) {
		t.Helper()
		result := decodeData[map[string]int](t, reader.invoke(t, badge, input, true))
		if count, ok := result["count"]; !ok || len(result) != 1 || count != want {
			t.Fatalf("unread projection = %v, want %d", result, want)
		}
	}
	checkBadge(1)
	// Include muted, read and reviewer-only rows. The oldest unread row
	// falls outside the window before in-app filtering, matching GovInbox.
	if _, err = pool.Exec(t.Context(), `
		WITH requests AS (
		  INSERT INTO iam_temporary_requests(tenant_id,applicant_id,requested_grants,requested_minutes,reason,status)
		  SELECT 'tenant-a',$1,'[]',30,'Inbox window','rejected' FROM generate_series(1,501) RETURNING id
		), events AS (
		  INSERT INTO gov_events(tenant_id,request_id,event,processed)
		  SELECT 'tenant-a',id,'rejected',true FROM requests RETURNING id
		), numbered AS (SELECT id,row_number() OVER (ORDER BY id) AS n FROM events)
		INSERT INTO gov_notifications(tenant_id,event_id,recipient_id,payload,read_at)
		SELECT 'tenant-a',id,$1,jsonb_build_object('event',CASE WHEN n=501 THEN 'requested' ELSE 'rejected' END,
		       'inApp',n<>1),CASE WHEN n=2 THEN now() END FROM numbered ORDER BY n`, account.ID); err != nil {
		t.Fatal(err)
	}
	checkBadge(498)
	window := decodeData[[]*notifications.InboxMessage](t, reader.invoke(t, inboxCapability, input, true))
	if len(window) != 499 {
		t.Fatalf("unexpected visible messages: %d", len(window))
	}
	visitor := iamClient{handler: handler}
	checkStatus(t, visitor.invoke(t, badge, input, false), http.StatusUnauthorized)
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

func TestSettingsScheduleDepartmentUpgrade(t *testing.T) {
	handler, pool, root := iamFixture(t)
	ctx := t.Context()
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	workspace := decodeData[settings.SettingsWorkspace](t, owner.invoke(t, "settings.workspace.read", map[string]any{
		"targetKind": "workspace", "targetId": 0,
	}, true))
	dept := assignNotificationDepartment(t, pool, root.ID)
	q := dbgen.New(pool)
	create := func(departmentID int64, value string) int64 {
		t.Helper()
		draft := decodeData[settings.ChangeRecord](t, owner.invoke(t, "settings.draft.create", map[string]any{
			"target": map[string]any{"kind": "workspace", "id": 0}, "baseRevision": workspace.Revision, "reason": "Scheduled branding update",
			"changes": []map[string]any{{"key": "branding.name", "operation": "set", "value": value}},
		}, true))
		id, err := q.GovCreateSettingsSchedule(ctx, dbgen.GovCreateSettingsScheduleParams{
			TenantID: "tenant-a", ActorID: root.ID, DepartmentID: departmentID, DraftID: draft.ID, BaseRevision: workspace.Revision,
			DraftHash: "schedule-upgrade", ScheduledAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE gov_settings_schedules ALTER COLUMN department_id SET NOT NULL`); err != nil {
		t.Fatal(err)
	}
	old := create(dept, `"Legacy department"`)
	for range 2 {
		if initialized, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{SkipAdministrator: true}); err != nil || initialized {
			t.Fatalf("schema update initialized=%t: %v", initialized, err)
		}
	}
	current := create(0, `"Workspace"`)
	rows, err := q.GovSettingsSchedules(ctx, dbgen.GovSettingsSchedulesParams{TenantID: "tenant-a", ResourceKey: "settings:workspace:0"})
	if err != nil || len(rows) != 2 || rows[0].ID != current || rows[0].DepartmentID != 0 || rows[1].ID != old || rows[1].DepartmentID != dept {
		t.Fatalf("department projection changed after upgrade: %v, %v", rows, err)
	}
	var missing bool
	if err = pool.QueryRow(ctx, `SELECT department_id IS NULL FROM gov_settings_schedules WHERE tenant_id='tenant-a' AND id=$1`, current).Scan(&missing); err != nil || !missing {
		t.Fatal("missing department must be stored as NULL", err)
	}
	_, err = pool.Exec(ctx, `UPDATE gov_settings_schedules SET department_id=-1 WHERE id=$1`, current)
	var constraint *pgconn.PgError
	if !errors.As(err, &constraint) || constraint.Code != "23503" || constraint.ConstraintName != "gov_settings_schedules_tenant_id_department_id_fkey" {
		t.Fatalf("lost the department foreign key: %v", err)
	}
}

func TestDictionaryOptionsWorkspace(t *testing.T) {
	handler, pool, root := iamFixture(t)
	ctx := t.Context()
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	id := createIAMGovernanceUser(t, owner, "dictionary-reader")
	seedTenantRole(t, pool, "tenant-a", "dictionary-reader", root.ID, id, []*genidentity.PermissionGrant{{Permission: "dictionary.options.read", Scope: "ALL", Effect: "allow"}})
	reader := loginTenantIAM(t, handler, "dictionary-reader", "tenant-a")
	// Current publications use the JSON field names on DictionaryDefinition.
	// Older rows were marshaled directly from Goa types without JSON tags.
	if _, err := pool.Exec(ctx, `INSERT INTO gov_scopes(tenant_id,scope_key,kind,entity_id) VALUES ('tenant-a','workspace:0','workspace',0) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	for code, spec := range map[string]string{
		"visible":    `{"visibility":"shared","kind":"static","status":"active"}`,
		"previous":   `{"Visibility":"shared","Kind":"static","Status":"active"}`,
		"private":    `{"visibility":"management","kind":"static","status":"active"}`,
		"directory":  `{"visibility":"shared","kind":"dynamic","status":"active","provider":"accounts"}`,
		"additional": `{"visibility":"shared","kind":"static","status":"active","consumerPermission":"example.record.list"}`,
	} {
		if _, err := pool.Exec(ctx, `WITH published AS (
			INSERT INTO gov_dictionaries(tenant_id,scope_key,code,spec,revision)
			VALUES ('tenant-a','workspace:0',$1,$2::jsonb,1)
			RETURNING tenant_id,scope_key,id
		) INSERT INTO gov_dictionary_items(tenant_id,scope_key,dictionary_id,code,spec)
			SELECT tenant_id,scope_key,id,'demo','{"code":"demo","labelEn":"Demo","status":"active"}'::jsonb FROM published`, code, spec); err != nil {
			t.Fatal(err)
		}
	}
	get := func(client iamClient, code string) *httptest.ResponseRecorder {
		return client.invoke(t, "dictionary.options.read", map[string]any{"code": code}, true)
	}
	for _, code := range []string{"visible", "previous"} {
		t.Run(code, func(t *testing.T) {
			options := decodeData[[]dictionaries.DictionaryOption](t, get(reader, code))
			if len(options) != 1 || options[0].Label != "Demo" {
				t.Fatalf("missing shared selection: %+v", options)
			}
		})
	}
	t.Run("management and dynamic restrictions", func(t *testing.T) {
		if len(decodeData[[]dictionaries.DictionaryOption](t, get(owner, "private"))) != 1 {
			t.Fatal("manager cannot resolve own dictionary")
		}
		hidden := decodeBody[contracts.Result](t, get(reader, "private"))
		if hidden.Status != contracts.StatusFailed || hidden.ErrorCode != "not_found" || hidden.Data != nil {
			t.Fatal(hidden)
		}
		checkStatus(t, get(reader, "directory"), http.StatusForbidden)
		checkStatus(t, get(reader, "additional"), http.StatusForbidden)
	})
}
