//go:build integration

package tests

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/notifications"
	"horizon/internal/repository/dbgen"
)

// Only the external SMTP attempt is replaced in the success and timeout cases.
// Publication still resolves the real deployment's sender in PostgreSQL.
type announcementRecorder struct {
	governance.MailTransport
	messages []governance.MailMessage
	err      error
}

func (r *announcementRecorder) SendMail(_ context.Context, message governance.MailMessage) error {
	r.messages = append(r.messages, message)
	return r.err
}

func announcementMailboxInput(address string) map[string]any {
	return map[string]any{
		"name": "Company announcements", "mode": "send", "emailAddress": address, "password": "test-only",
		"smtpHost": "blocked.example.test", "smtpPort": 465, "smtpTls": "tls",
	}
}

func verifyAnnouncementChannel(t *testing.T, q *dbgen.Queries, box int64) {
	t.Helper()
	// Simulate a successful prior connection test without contacting a provider.
	if _, err := q.MailChannelVerificationUpdate(t.Context(), dbgen.MailChannelVerificationUpdateParams{
		TenantID: "tenant-a", MailboxID: box, Direction: "send", VerificationStatus: "ok",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAnnouncementMailboxDelivery(t *testing.T) {
	t.Setenv("MAIL_ALLOWED_ENDPOINTS", "")
	ctx := t.Context()
	_, pool, root := iamFixture(t)
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey:   []byte("01234567890123456789012345678901"),
		PublicWorkspace: "tenant-a",
		PublicURL:       "https://console.example.test",
		StorageRoot:     t.TempDir(),
	})
	handler := deploymentHandler(app.System{}, core, iam)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	worker := notifications.New(core)
	transport := core.MailTransport
	if transport == nil {
		t.Fatal("deployment did not register the application mail transport")
	}
	const address = "announcements@example.test"
	const recipientAddress = "recipient@example.test"
	recipient := decodeData[genidentity.AccountRecord](t, admin.invoke(t, "identity.account.create", map[string]any{
		"username": "notice-recipient", "fullName": "Notice recipient", "email": recipientAddress,
		"initialStatus": "active", "password": accountCompletionPassword,
	}, true))
	dept := assignNotificationDepartment(t, pool, recipient.ID)
	seedTenantRole(t, pool, "tenant-a", "notice-reader", root.ID, recipient.ID, []*genidentity.PermissionGrant{
		{Permission: "notification.inbox.mark_read", Effect: "allow", Scope: "OWN"},
	})
	publisherID := createIAMGovernanceUser(t, admin, "notice-publisher")
	seedTenantRole(t, pool, "tenant-a", "publish-only", root.ID, publisherID, []*genidentity.PermissionGrant{
		{Permission: "notification.send", Effect: "allow", Scope: "ALL"},
	})
	publisher := loginTenantIAM(t, handler, "notice-publisher", "tenant-a")
	publish := func(key string) int64 {
		t.Helper()
		sent := decodeData[notifications.SentNotification](t, publisher.invoke(t, "notification.send", map[string]any{
			"title": key, "clientKey": key, "markdown": "Review the **announcement**.", "email": true,
			"targets": []map[string]any{{"kind": "account", "id": recipient.ID}, {"kind": "department", "id": dept}},
		}, true))
		if sent.RecipientCount != 1 {
			t.Fatalf("overlapping audiences were not deduplicated: %d recipients", sent.RecipientCount)
		}
		return sent.ID
	}
	process := func(id int64, status, code string) {
		t.Helper()
		if err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
		var gotStatus, gotCode string
		var attempts int
		err := pool.QueryRow(ctx, `SELECT d.status, d.error_code, d.attempts FROM gov_deliveries d
			JOIN gov_notifications n ON n.tenant_id=d.tenant_id AND n.id=d.message_id
			WHERE n.tenant_id='tenant-a' AND n.announcement_id=$1 AND d.channel='smtp'`, id).Scan(&gotStatus, &gotCode, &attempts)
		if err != nil || gotStatus != status || gotCode != code || attempts != 1 {
			t.Fatalf("announcement %d expected %s/%s, got %s/%s after %d attempts: %v", id, status, code, gotStatus, gotCode, attempts, err)
		}
	}

	// A notification queued before binding must keep using workspace SMTP.
	before := publish("before-binding")
	connect := func(address string) int64 {
		t.Helper()
		connected := checkIAMInvocation(t, admin.invoke(t, "notification.mailbox.onboard", announcementMailboxInput(address), true))
		id := int64(connected["id"].(float64))
		verifyAnnouncementChannel(t, core.Q, id)
		checkSucceeded(t, admin.invoke(t, "notification.mailbox.enable", map[string]any{"id": id}, true))
		return id
	}
	box := connect(address)
	binding := func(enabled bool) map[string]any {
		return map[string]any{"mailboxId": box, "enabled": enabled}
	}
	checkStatus(t, publisher.invoke(t, "notification.mailbox.bind", binding(true), true), http.StatusForbidden)
	checkStatus(t, publisher.invoke(t, "notification.mailbox.list", map[string]any{}, true), http.StatusForbidden)
	statusInput := map[string]any{"id": box}
	checkSucceeded(t, admin.invoke(t, "notification.mailbox.bind", binding(true), true))
	if publish("before-binding") != before {
		t.Fatal("replay after changing the binding created another announcement")
	}
	process(before, "skipped", "smtp_disabled")

	// The real SMTP adapter must honor the deployment allowlist, even if a
	// credential was previously verified. A failure must not change routes.
	blocked := publish("blocked")
	process(blocked, "pending", "smtp_failed")
	if _, err := pool.Exec(ctx, `UPDATE gov_deliveries SET next_attempt_at=now()+interval '1 day' WHERE tenant_id='tenant-a' AND status='pending'`); err != nil {
		t.Fatal(err)
	}
	disabled := publish("disabled")
	checkSucceeded(t, admin.invoke(t, "notification.mailbox.disable", statusInput, true))
	process(disabled, "failed", "sender_unavailable")
	process(publish("already-disabled"), "failed", "sender_unavailable")
	checkSucceeded(t, admin.invoke(t, "notification.mailbox.enable", statusInput, true))
	unbound := publish("unbound")
	checkSucceeded(t, admin.invoke(t, "notification.mailbox.bind", binding(false), true))
	process(unbound, "failed", "sender_unavailable")
	process(publish("after-unbinding"), "skipped", "smtp_disabled")
	checkSucceeded(t, admin.invoke(t, "notification.mailbox.bind", binding(true), true))
	replaced := publish("replaced")
	replacement := connect("replacement@example.test")
	checkSucceeded(t, admin.invoke(t, "notification.mailbox.bind", map[string]any{"mailboxId": replacement, "enabled": true}, true))
	process(replaced, "failed", "sender_unavailable")
	checkSucceeded(t, admin.invoke(t, "notification.mailbox.bind", binding(true), true))
	missing := publish("transport-unavailable")
	core.MailTransport = nil
	process(missing, "failed", "sender_unavailable")
	core.MailTransport = transport
	pinned := governance.MailSender{ID: box, Address: address}
	route := governance.MailRoute{
		TenantID: "tenant-a", OwnerInstallation: notifications.MailOwnerInstallation, Purpose: notifications.AnnouncementMailPurpose,
	}
	for _, other := range []governance.MailRoute{
		{TenantID: "tenant-b", OwnerInstallation: route.OwnerInstallation, Purpose: route.Purpose},
		{TenantID: route.TenantID, OwnerInstallation: "builtin:other", Purpose: route.Purpose},
		{TenantID: route.TenantID, OwnerInstallation: route.OwnerInstallation, Purpose: "other"},
	} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			sender, err := transport.ResolveMailSender(ctx, tx, other)
			if sender != nil {
				return errors.New("resolved a sender outside the application route")
			}
			return err
		})
		// Another tenant has no binding. Unknown installations or purposes
		// cannot be treated as an unbound, authorized route.
		if other.TenantID == route.TenantID {
			if !errors.Is(err, governance.ErrMailSenderUnavailable) {
				t.Fatalf("unexpected result for unknown route %+v: %v", other, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		if err := transport.SendMail(ctx, governance.MailMessage{Route: other, Sender: pinned}); !errors.Is(err, governance.ErrMailSenderUnavailable) {
			t.Fatalf("out-of-scope transport returned %v for %+v", err, other)
		}
	}

	recorder := &announcementRecorder{MailTransport: transport}
	core.MailTransport = recorder
	process(publish("sent"), "sent", "")
	if len(recorder.messages) != 1 {
		t.Fatalf("expected one delivery, got %d", len(recorder.messages))
	}
	msg := recorder.messages[0]
	if msg.Route != route || msg.Sender != pinned || msg.To != recipientAddress || msg.Subject != "sent" || msg.MessageID == "" ||
		!strings.Contains(msg.Markdown, "https://console.example.test/notifications?message=") {
		t.Errorf("unexpected routed announcement: %+v", msg)
	}
	recorder.err = governance.ErrMailAmbiguous
	process(publish("timeout"), "failed", "smtp_ambiguous")
	if err := worker.ProcessOnce(ctx); err != nil || len(recorder.messages) != 2 {
		t.Fatalf("timeout must not automatically resend: %v", err)
	}
	if err := worker.SendIAMChallenge(ctx, "tenant-a", recipientAddress, "registration", "123456", "test"); err == nil || len(recorder.messages) != 2 {
		t.Fatal("IAM challenges must still use the workspace SMTP configuration")
	}
	muted := publish("muted")
	reader := loginTenantIAM(t, handler, recipient.Username, "tenant-a")
	inbox := reader.invoke(t, "notification.inbox.read", map[string]any{}, true)
	checkSucceeded(t, inbox)
	if strings.Contains(inbox.Body.String(), address) || strings.Contains(inbox.Body.String(), "blocked.example.test") {
		t.Fatal("internal application mail transport details leaked into notification inbox")
	}
	checkSucceeded(t, reader.invoke(t, "settings.preferences.update", map[string]any{
		"changes": []map[string]string{{"key": "notifications.email", "operation": "set", "value": "false"}},
	}, true))
	process(muted, "skipped", "preference_disabled")
	if len(recorder.messages) != 2 {
		t.Fatal("recipient email preference was ignored")
	}
	var jobs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbound_deliveries WHERE tenant_id='tenant-a'`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("application mail transport created a second delivery queue: %d rows, %v", jobs, err)
	}
}

func TestAnnouncementMailboxAuthorities(t *testing.T) {
	t.Setenv("MAIL_ALLOWED_ENDPOINTS", "")
	h := newProjectHarness(t)
	manager := h.account(t, "notice-manager", "notification.mailbox.onboard", "notification.mailbox.list",
		"notification.mailbox.enable", "notification.mailbox.update", "notification.mailbox.credential.replace",
		"notification.mailbox.connection.test", "notification.mailbox.bind")
	publisher := h.account(t, "notice-publisher", "notification.send")
	sender := h.account(t, "notice-sender", "notification.mailbox.send")
	personal := h.account(t, "personal-sender", "mail.message.send", "mail.shared.list",
		"mail.shared.credential.replace", "mail.shared.onboard", "mail.shared.enable")
	deny := func(actor projectActor, action string, input map[string]any, code string) {
		t.Helper()
		res, err := h.call(t, actor, action, input)
		rejected(t, res, err, code)
	}
	const address = "team@example.test"
	input := announcementMailboxInput(address)
	input["mode"] = "receive"
	deny(manager, "notification.mailbox.onboard", input, "invalid")
	delete(input, "mode")
	box := rowID(t, h.ok(t, manager, "notification.mailbox.onboard", input))
	bind := map[string]any{"mailboxId": box, "enabled": true}
	deny(manager, "notification.mailbox.bind", bind, "conflict")
	deny(sender, "notification.mailbox.bind", bind, "forbidden")
	deny(personal, "notification.mailbox.list", nil, "forbidden")
	rotate := map[string]any{"mailboxId": box, "purpose": "smtp", "password": "new-secret"}
	deny(personal, "mail.shared.credential.replace", rotate, "not_found")
	type mailbox struct {
		ID, Revision int64
		Status, Mode string
		Bound        bool
	}
	type listing struct{ Items []mailbox }
	if got := decodePayload[listing](t, h.ok(t, personal, "mail.shared.list", nil).Data); len(got.Items) != 0 {
		t.Fatal("notification mailbox exposed to shared mailbox managers")
	}
	settings := func() mailbox {
		t.Helper()
		list := decodePayload[listing](t, h.ok(t, manager, "notification.mailbox.list", nil).Data)
		if len(list.Items) != 1 || list.Items[0].ID != box || list.Items[0].Mode != "send" {
			t.Fatalf("unexpected notification mailbox list: %+v", list)
		}
		return list.Items[0]
	}
	h.ok(t, manager, "notification.mailbox.update", map[string]any{
		"id": box, "revision": settings().Revision, "name": "Renamed", "emailAddress": address,
		"smtpHost": "blocked.example.test", "smtpPort": 465, "smtpTls": "tls",
	})
	test := h.ok(t, manager, "notification.mailbox.connection.test", map[string]any{"mailboxId": box, "direction": "send"})
	if got := decodePayload[struct{ Status string }](t, test.Data); got.Status != "failed" {
		t.Fatal("an unlisted SMTP host passed the connection check")
	}
	verifyAnnouncementChannel(t, dbgen.New(h.pool), box)
	h.ok(t, manager, "notification.mailbox.enable", map[string]any{"id": box})
	h.ok(t, manager, "notification.mailbox.bind", bind)
	// A verified mailbox with the same address in a different scope cannot
	// be substituted via either the binding capability or a direct send.
	shared := rowID(t, h.ok(t, personal, "mail.shared.onboard", announcementMailboxInput(address)))
	verifyAnnouncementChannel(t, dbgen.New(h.pool), shared)
	h.ok(t, personal, "mail.shared.enable", map[string]any{"id": shared})
	deny(manager, "notification.mailbox.bind", map[string]any{"mailboxId": shared, "enabled": true}, "conflict")
	if !settings().Bound {
		t.Fatal("invalid replacement lost the existing binding")
	}

	// Direct email and publishing an in-app announcement are independent.
	// No mailbox membership or personal email permission was granted here.
	message := map[string]any{
		"clientKey": "notice-direct", "subject": "Direct email", "markdown": "Approved content",
		"to": []any{map[string]any{"address": "recipient@example.test"}},
	}
	for _, actor := range []projectActor{manager, publisher, personal} {
		deny(actor, "notification.mailbox.send", message, "forbidden")
	}
	deny(sender, "notification.send", map[string]any{
		"title": "Unauthorized announcement", "markdown": "content",
		"targets": []any{map[string]any{"kind": "account", "id": publisher.id}},
	}, "forbidden")
	message["mailboxId"] = box
	deny(sender, "mail.message.send", message, "forbidden")
	deny(personal, "mail.message.send", message, "not_found")
	message["mailboxId"] = shared
	deny(sender, "notification.mailbox.send", message, "not_found")
	delete(message, "mailboxId")
	sent := decodePayload[struct{ DeliveryID int64 }](t, h.ok(t, sender, "notification.mailbox.send", message).Data)
	var queued bool
	err := h.pool.QueryRow(t.Context(), `SELECT d.status='queued' AND d.submitted_by=$2 AND d.mailbox_id=$3
		   AND d.owner_installation=$4 AND d.owner_purpose=$5 AND m.from_address=$6
		   AND NOT EXISTS (SELECT 1 FROM mail_mailbox_members WHERE mailbox_id=$3)
		   AND NOT EXISTS (SELECT 1 FROM gov_announcements)
		FROM mail_outbound_deliveries d JOIN mail_messages m ON m.tenant_id=d.tenant_id AND m.id=d.message_id
		WHERE d.tenant_id='tenant-a' AND d.id=$1`, sent.DeliveryID, sender.id, box,
		notifications.MailOwnerInstallation, notifications.AnnouncementMailPurpose, address).Scan(&queued)
	if err != nil || !queued {
		t.Fatalf("direct email did not use the bound sender and submitting authority: %v", err)
	}
	// The worker must authorize the original application action. The blocked
	// endpoint is reached with that permission alone, then denied on revocation.
	worker := sharedDispatchWorker(t, "mail.outbound.process")
	attempt := func(key, wantCode string) {
		t.Helper()
		res, err := h.callWith(t, worker, "mail.outbound.process", map[string]any{"id": sent.DeliveryID}, key, contracts.OriginEvent)
		succeeded(t, res, err)
		var code string
		if err := h.pool.QueryRow(t.Context(), "SELECT error_code FROM mail_outbound_deliveries WHERE id=$1", sent.DeliveryID).Scan(&code); err != nil || code != wantCode {
			t.Fatalf("direct email worker error=%s want=%s: %v", code, wantCode, err)
		}
	}
	attempt("notice-allowed", "unavailable")
	if tag, err := h.pool.Exec(t.Context(), `UPDATE iam_context_role_grants g SET revoked_at=now()
		FROM iam_roles r WHERE g.tenant_id=r.tenant_id AND g.role_id=r.id AND r.tenant_id='tenant-a' AND r.code=$1`, sender.name); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("failed to revoke application role: %v", err)
	}
	if _, err := h.pool.Exec(t.Context(), "UPDATE mail_outbound_deliveries SET next_attempt_at=now() WHERE id=$1", sent.DeliveryID); err != nil {
		t.Fatal(err)
	}
	attempt("notice-revoked", "permission_revoked")
	h.ok(t, manager, "notification.mailbox.credential.replace", rotate)
	if settings().Status != "unverified" {
		t.Fatal("credential rotation left the mailbox active")
	}
	deny(manager, "notification.mailbox.bind", bind, "conflict")
}

func TestAnnouncementMailboxBindingConcurrentReplacement(t *testing.T) {
	t.Setenv("MAIL_ALLOWED_ENDPOINTS", "")
	h := newProjectHarness(t)
	manager := h.account(t, "announcement-manager", "notification.mailbox.onboard", "notification.mailbox.bind", "notification.mailbox.enable")
	boxes := map[string]int64{}
	for _, name := range []string{"first", "second"} {
		box := rowID(t, h.ok(t, manager, "notification.mailbox.onboard", announcementMailboxInput(name+"@example.test")))
		verifyAnnouncementChannel(t, dbgen.New(h.pool), box)
		h.ok(t, manager, "notification.mailbox.enable", map[string]any{"id": box})
		boxes[name] = box
	}
	start := make(chan struct{})
	results := make(chan error, len(boxes))
	for key, id := range boxes {
		go func() {
			<-start
			_, err := h.callWith(t, manager, "notification.mailbox.bind", map[string]any{
				"mailboxId": id, "enabled": true,
			}, "concurrent-announcement-"+key, contracts.OriginHumanUI)
			results <- err
		}()
	}
	close(start)
	for range boxes {
		if err := <-results; err != nil {
			t.Errorf("concurrent binding failed: %v", err)
		}
	}
	var bound int
	err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM mail_application_bindings
		WHERE tenant_id='tenant-a' AND owner_installation=$1 AND purpose=$2`,
		notifications.MailOwnerInstallation, notifications.AnnouncementMailPurpose).Scan(&bound)
	if err != nil || bound != 1 {
		t.Fatalf("expected exactly one sender, got %d: %v", bound, err)
	}
}
