//go:build integration

package tests

import (
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/files"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/maildb"
)

func sharedDispatchBox(t *testing.T, h *mailHarness, creator projectActor) int64 {
	t.Helper()
	box := rowID(t, h.ok(t, creator, "mail.shared.onboard", map[string]any{
		"mode": "both", "name": "Recruitment", "emailAddress": "hr@example.test", "password": "test-only",
		"smtpHost": "smtp.example.test", "smtpPort": 587, "smtpTls": "starttls",
		"pop3Host": "pop.example.test", "pop3Port": 995,
	}))
	// Test fixtures have no allowed external hosts. Simulate successful
	// connection verification without contacting a provider.
	if _, err := h.pool.Exec(t.Context(), "UPDATE mail_mailboxes SET status='active' WHERE tenant_id='tenant-a' AND id=$1", box); err != nil {
		t.Fatal(err)
	}
	return box
}

func sharedDispatchWorker(t *testing.T, name string) projectActor {
	t.Helper()
	p, err := identity.NewPrincipal(&genidentity.AccountRecord{ID: 0, Status: "active"}, "tenant-a",
		[]*genidentity.PermissionGrant{{Permission: name, Effect: "allow", Scope: "ALL"}})
	if err != nil {
		t.Fatal(err)
	}
	return projectActor{ctx: identity.WithPrincipal(t.Context(), p)}
}

func TestMailSharedInboxAccessAndReadReceipts(t *testing.T) {
	h := newMailHarness(t)
	ctx := t.Context()
	creator := h.account(t, "shared-creator", "mail.shared.onboard", "mail:read", "mail:send")
	manager := h.account(t, "shared-manager", "mail.shared.member.set", "mail:read")
	reader := h.account(t, "reader", "mail:read", "mail:send", "file.content.read")
	peer := h.account(t, "peer", "mail:read")
	box := sharedDispatchBox(t, h, creator)
	setMember := func(actor projectActor, read, download bool) {
		t.Helper()
		h.ok(t, manager, "mail.shared.member.set", map[string]any{
			"mailboxId": box, "accountId": actor.id, "canRead": read, "canDownload": download, "canSend": false, "canReadSent": false,
		})
	}
	setMember(reader, true, true)
	setMember(peer, true, false)
	q := dbgen.New(h.pool)
	message, err := q.MailMessageCreate(ctx, dbgen.MailMessageCreateParams{
		TenantID: "tenant-a", MailboxID: box, Direction: "inbound", Folder: "inbox", ProviderUid: "candidate-1", FromAddress: "candidate@example.test",
		Subject: "Application", BodyText: "Private application", OccurredAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	get := map[string]any{"id": message.ID}
	for _, actor := range []projectActor{creator, manager} {
		result, err := h.call(t, actor, "mail.message.get", get)
		rejected(t, result, err, "not_found")
	}
	// The archive owner is only a historical reference. Receiving a new
	// attachment must still work when that account can no longer sign in.
	if _, err = h.pool.Exec(ctx, "UPDATE iam_accounts SET status='inactive' WHERE tenant_id='tenant-a' AND id=$1", creator.id); err != nil {
		t.Fatal(err)
	}
	worker := sharedDispatchWorker(t, "mail.inbox.sync")
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	receive := maildb.New(tx)
	channels, err := receive.ReceiveDueIDs(ctx, maildb.ReceiveDueIDsParams{TenantID: "tenant-a", Receivers: []byte("[]")})
	if err != nil || len(channels) != 1 {
		t.Fatalf("due channels %v: %v", channels, err)
	}
	channel, err := receive.ReceiveDue(ctx, maildb.ReceiveDueParams{TenantID: "tenant-a", ID: channels[0].ID, Protocol: "pop3"})
	if err != nil || channel.OwnerAccountID != 0 || channel.CreatedBy != creator.id {
		t.Fatalf("invalid shared receiver: %v", err)
	}
	archive := h.core.Logos.(*files.Service)
	file, _, err := archive.CreateArchivedInTx(worker.ctx, tx, channel.CreatedBy, "application.txt", "text/plain", "mail_shared_attachment", []byte("private attachment"))
	if err != nil {
		t.Fatal(err)
	}
	var attachmentID int64
	err = tx.QueryRow(ctx, `INSERT INTO mail_message_attachments(tenant_id,message_id,file_id,filename,mime_type,size,disposition)
	  VALUES('tenant-a',$1,$2,$3,$4,$5,'attachment') RETURNING id`, message.ID, file.ID, file.Name, file.Mime, file.Size).Scan(&attachmentID)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	type detail struct{ Shared, CanDownload, CanSend, Read bool }
	if got := decodePayload[detail](t, h.ok(t, reader, "mail.message.get", get).Data); got != (detail{Shared: true, CanDownload: true}) {
		t.Fatalf("unexpected message permissions: %+v", got)
	}
	list := map[string]any{"folder": "inbox", "mailboxId": box, "filters": []any{map[string]any{"key": "read", "condition": "eq", "value": false}}}
	type listing struct {
		Items []struct{ ID int64 }
		Total int
	}
	assertUnread := func(actor projectActor, want int) {
		t.Helper()
		got := decodePayload[listing](t, h.ok(t, actor, "mail.message.list", list).Data)
		count := decodePayload[struct{ Count int }](t, h.ok(t, actor, "mail.message.unread.count", map[string]any{"mailboxId": box}).Data)
		if got.Total != want || len(got.Items) != want || count.Count != want {
			t.Fatalf("%s unread=%d list=%v want=%d", actor.name, count.Count, got, want)
		}
	}
	assertUnread(reader, 1)
	assertUnread(peer, 1)
	assertUnread(manager, 0)
	if got := decodePayload[listing](t, h.ok(t, reader, "mail.message.list", map[string]any{"folder": "inbox"}).Data); got.Total != 0 {
		t.Fatal("business mail entered personal inbox")
	}
	if got := decodePayload[struct{ Count int }](t, h.ok(t, reader, "mail.message.unread.count", nil).Data); got.Count != 0 {
		t.Fatal("business mail entered personal badge")
	}
	apiRead, apiErr := h.callWith(t, reader, "mail.message.get", get, "", contracts.OriginAPI)
	rejected(t, apiRead, apiErr, "not_found")
	h.ok(t, reader, "mail.message.flag.update", map[string]any{"id": message.ID, "read": true})
	assertUnread(reader, 0)
	assertUnread(peer, 1)
	if !decodePayload[detail](t, h.ok(t, reader, "mail.message.get", get).Data).Read || decodePayload[detail](t, h.ok(t, peer, "mail.message.get", get).Data).Read {
		t.Fatal("read status was not isolated per account")
	}
	download := map[string]any{"messageId": message.ID, "attachmentId": attachmentID}
	got := decodePayload[files.FileContent](t, h.ok(t, reader, "mail.attachment.read", download).Data)
	if string(got.Content) != "private attachment" {
		t.Fatal("wrong attachment")
	}
	res, err := h.call(t, peer, "mail.attachment.read", download)
	rejected(t, res, err, "not_found")
	res, err = h.call(t, reader, "file.content.read", map[string]any{"id": file.ID})
	rejected(t, res, err, "not_found")
	// Authorized nested reads reach generation. This fixture has no model.
	for _, action := range []string{"mail.message.analyze", "mail.message.translate"} {
		for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent} {
			res, err = h.callWith(t, reader, action, map[string]any{"id": message.ID, "locale": "en"}, "", origin)
			rejected(t, res, err, "unavailable")
		}
	}
	res, err = h.callWith(t, reader, "mail.message.get", get, "", contracts.OriginAgent)
	succeeded(t, res, err)
	if got := decodePayload[detail](t, res.Data); got != (detail{Shared: true, CanDownload: true, Read: true}) {
		t.Fatalf("shared read scope changed for Agent: %+v", got)
	}
	res, err = h.callWith(t, reader, "mail.attachment.read", download, "", contracts.OriginAgent)
	succeeded(t, res, err)
	if content := decodePayload[files.FileContent](t, res.Data); string(content.Content) != "private attachment" {
		t.Fatal("agent received a different attachment")
	}
	res, err = h.callWith(t, peer, "mail.attachment.read", download, "", contracts.OriginAgent)
	rejected(t, res, err, "not_found")
	setMember(reader, false, false)
	res, err = h.callWith(t, reader, "mail.message.get", get, "", contracts.OriginAgent)
	rejected(t, res, err, "not_found")
	res, err = h.callWith(t, reader, "mail.attachment.read", download, "", contracts.OriginAgent)
	rejected(t, res, err, "not_found")
	res, err = h.call(t, reader, "mail.message.get", get)
	rejected(t, res, err, "not_found")
	res, err = h.call(t, reader, "mail.attachment.read", download)
	rejected(t, res, err, "not_found")
	if _, err = q.MailMessageGet(ctx, dbgen.MailMessageGetParams{TenantID: "tenant-b", ID: message.ID, AccountID: peer.id, SharedAllowed: true}); err == nil {
		t.Fatal("cross-tenant detail was accessible")
	}
}

func TestMailSharedSenderAndRevocation(t *testing.T) {
	h := newMailHarness(t)
	ctx := t.Context()
	manager := h.account(t, "shared-manager", "mail.shared.onboard", "mail.shared.member.set", "mail:send", "mail:read")
	sender := h.account(t, "shared-sender", "mail:send", "mail:read", "file.upload", "file.content.read")
	peer := h.account(t, "peer-sender", "mail:read", "mail:send")
	reviewer := h.account(t, "sent-reviewer", "mail:read")
	box := sharedDispatchBox(t, h, manager)
	setMember := func(actor projectActor, send, sent bool) {
		t.Helper()
		h.ok(t, manager, "mail.shared.member.set", map[string]any{
			"mailboxId": box, "accountId": actor.id, "canRead": false, "canSend": send, "canReadSent": sent, "canDownload": sent,
		})
	}
	setMember(sender, true, false)
	setMember(peer, true, false)
	setMember(reviewer, false, true)
	upload := map[string]any{"mailboxId": box, "name": "greeting.txt", "content": base64.StdEncoding.EncodeToString([]byte("hello"))}
	result, err := h.call(t, peer, "mail.attachment.upload", upload)
	rejected(t, result, err, "forbidden")
	upload["name"] = "wrong.pdf"
	result, err = h.call(t, sender, "mail.attachment.upload", upload)
	rejected(t, result, err, "invalid")
	upload["name"] = "greeting.txt"
	id := rowID(t, h.ok(t, sender, "mail.attachment.upload", upload))
	result, err = h.call(t, sender, "file.content.read", map[string]any{"id": id})
	rejected(t, result, err, "not_found")
	submission := map[string]any{"mailboxId": box, "clientKey": "hello", "subject": "Test", "markdown": "Welcome", "to": []any{map[string]any{"address": "recipient@example.test"}}, "fileIds": []any{id}}
	result, err = h.call(t, manager, "mail.message.send", submission)
	rejected(t, result, err, "not_found")
	result, err = h.call(t, peer, "mail.message.send", submission)
	rejected(t, result, err, "not_found")
	type receipt struct{ MessageID, DeliveryID int64 }
	result, err = h.callWith(t, peer, "mail.message.send", submission, "deny-foreign-attachment", contracts.OriginAgent)
	rejected(t, result, err, "not_found")
	result, err = h.callWith(t, sender, "mail.message.send", submission, "shared-agent-send", contracts.OriginAgent)
	succeeded(t, result, err)
	sent := decodePayload[receipt](t, result.Data)
	replayed, replayErr := h.callWith(t, sender, "mail.message.send", submission, "shared-agent-send", contracts.OriginHumanUI)
	succeeded(t, replayed, replayErr)
	if !replayed.Replayed || decodePayload[receipt](t, replayed.Data) != sent {
		t.Fatal("the same authorized send created a second delivery")
	}
	type detail struct {
		From        string
		Attachments []struct{ ID int64 }
	}
	get := map[string]any{"id": sent.MessageID}
	for _, actor := range []projectActor{peer, manager} {
		result, err = h.call(t, actor, "mail.message.get", get)
		rejected(t, result, err, "not_found")
	}
	message := decodePayload[detail](t, h.ok(t, reviewer, "mail.message.get", get).Data)
	if message.From != "hr@example.test" || len(message.Attachments) != 1 {
		t.Fatalf("invalid sent message: %v", message)
	}
	download := map[string]any{"messageId": sent.MessageID, "attachmentId": message.Attachments[0].ID}
	h.ok(t, reviewer, "mail.attachment.read", download)
	result, err = h.call(t, sender, "mail.attachment.read", download)
	rejected(t, result, err, "not_found")
	for _, check := range []struct {
		actor            projectActor
		sent, deliveries int
	}{{sender, 1, 1}, {reviewer, 1, 0}, {peer, 0, 0}, {manager, 0, 0}} {
		rows := decodePayload[struct{ Total int }](t, h.ok(t, check.actor, "mail.message.list", map[string]any{"mailboxId": box, "folder": "sent"}).Data)
		deliveries := decodePayload[struct{ Items []struct{ ID int64 } }](t, h.ok(t, check.actor, "mail.delivery.list", map[string]any{"mailboxId": box}).Data)
		if rows.Total != check.sent || len(deliveries.Items) != check.deliveries {
			t.Fatalf("unexpected sent/delivery scope for %s", check.actor.name)
		}
	}
	if rows := decodePayload[struct{ Items []any }](t, h.ok(t, sender, "mail.delivery.list", nil).Data); len(rows.Items) != 0 {
		t.Fatal("business delivery exposed in personal list")
	}
	process := func(delivery int64, attempt int, status, code string) {
		t.Helper()
		worker := sharedDispatchWorker(t, "mail.outbound.process")
		res, err := h.callWith(t, worker, "mail.outbound.process", map[string]any{"id": delivery}, fmt.Sprintf("worker-%d-%d", delivery, attempt), contracts.OriginEvent)
		succeeded(t, res, err)
		var state, reason string
		if err := h.pool.QueryRow(ctx, "SELECT status,error_code FROM mail_outbound_deliveries WHERE id=$1", delivery).Scan(&state, &reason); err != nil || state != status || reason != code {
			t.Fatalf("delivery=%d got %s/%s expected %s/%s: %v", delivery, state, reason, status, code, err)
		}
	}
	// Disallowed endpoint queues an automatic retry. Revocation before that
	// retry must terminate it without another network attempt.
	process(sent.DeliveryID, 1, "queued", "unavailable")
	setMember(sender, false, false)
	if _, err = h.pool.Exec(ctx, "UPDATE mail_outbound_deliveries SET next_attempt_at=now() WHERE id=$1", sent.DeliveryID); err != nil {
		t.Fatal(err)
	}
	process(sent.DeliveryID, 2, "failed", "permission_revoked")
	result, err = h.call(t, sender, "mail.delivery.retry", map[string]any{"id": sent.DeliveryID})
	rejected(t, result, err, "conflict")
	result, err = h.call(t, sender, "mail.message.get", get)
	rejected(t, result, err, "not_found")
	delete(submission, "fileIds")
	submission["clientKey"] = "revoked-binding"
	bound := decodePayload[receipt](t, h.ok(t, peer, "mail.message.send", submission).Data)
	// A delivery accepted in a work identity must not run under this user's
	// still-authorized base identity after the binding is revoked.
	tag, err := h.pool.Exec(ctx, `WITH revoked AS (
	    INSERT INTO iam_identity_bindings(tenant_id,principal_id,identity_type,identity_version,revocation_event,entity_id,status,revoked_at)
	    SELECT tenant_id,principal_id,'fixture','1.0.0','fixture.revoked',1,'revoked',now()
	    FROM iam_active_account_subjects WHERE tenant_id='tenant-a' AND account_id=$1 RETURNING id)
	    UPDATE mail_outbound_deliveries d SET identity_binding_id=r.id FROM revoked r WHERE d.id=$2`, peer.id, bound.DeliveryID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("missing revoked identity fixture: %v", err)
	}
	process(bound.DeliveryID, 1, "failed", "permission_revoked")
	submission["clientKey"] = "peer"
	other := decodePayload[receipt](t, h.ok(t, peer, "mail.message.send", submission).Data)
	if _, err = h.pool.Exec(ctx, "UPDATE iam_accounts SET status='inactive' WHERE tenant_id='tenant-a' AND id=$1", peer.id); err != nil {
		t.Fatal(err)
	}
	process(other.DeliveryID, 1, "failed", "permission_revoked")
}
