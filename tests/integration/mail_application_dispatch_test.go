//go:build integration

package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"horizon/applications/mail"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/system/files"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/maildb"
)

func applicationMemberHarness(t *testing.T) (*mailHarness, mail.Application, mail.Application) {
	t.Helper()
	h := newMailHarness(t)
	hiring := mail.Application{Installation: "builtin:fixture-recruitment", Purpose: "intake", Prefix: "recruitment.mailbox", Mode: "both", Platform: true}
	other := mail.Application{Installation: hiring.Installation, Purpose: "referrals", Prefix: "referral.mailbox", Mode: "both", Platform: true}
	different := mail.Application{Installation: "builtin:fixture-support", Purpose: hiring.Purpose, Prefix: "support.mailbox", Mode: "receive", Platform: true}
	m := mail.New(h.core, mail.Options{})
	entries := append(m.Entries(), h.core.Logos.(*files.Service).Entries()...)
	for _, a := range []mail.Application{hiring, other, different} {
		entries = append(entries, m.ApplicationEntries(a)...)
	}
	bindMailApplicationFixture(t, h, m, entries)
	return h, hiring, other
}

func receiverSchedule(t *testing.T, a mail.Application) maildb.ReceiveDueIDsParams {
	t.Helper()
	data, err := json.Marshal([]map[string]any{{"installation": a.Installation, "purpose": a.Purpose, "platform": a.Platform}})
	if err != nil {
		t.Fatal(err)
	}
	return maildb.ReceiveDueIDsParams{TenantID: "tenant-a", Receivers: data}
}

func TestMailApplicationSendOnlyFolderScope(t *testing.T) {
	h := newMailHarness(t)
	app := mail.Application{Installation: "builtin:fixture-recruitment", Purpose: "outreach", Prefix: "outreach.mailbox", Mode: "send", Platform: true}
	m := mail.New(h.core, mail.Options{})
	bindMailApplicationFixture(t, h, m, append(m.Entries(), m.ApplicationEntries(app)...))
	reader := h.account(t, "outreach-reader", app.Prefix+".message.list", app.Prefix+".message.get", app.Prefix+".message.flag.update")
	box := applicationDispatchBox(t, h, reader, app)
	// An older dual-direction mailbox may contain inbox history after transfer.
	msg, err := dbgen.New(h.pool).MailMessageCreate(t.Context(), dbgen.MailMessageCreateParams{
		TenantID: "tenant-a", MailboxID: box, Direction: "inbound", Folder: "inbox", ProviderUid: "old-inbox",
		FromAddress: "candidate@example.test", OccurredAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []map[string]any{{}, {"folder": "inbox"}, {"mailboxId": box}} {
		r, err := h.call(t, reader, app.Prefix+".message.list", input)
		rejected(t, r, err, "invalid")
	}
	list := h.ok(t, reader, app.Prefix+".message.list", map[string]any{"folder": "sent"})
	if decodePayload[struct{ Total int }](t, list.Data).Total != 0 {
		t.Fatal("inbox appeared in the send-only mailbox")
	}
	r, err := h.call(t, reader, app.Prefix+".message.get", map[string]any{"id": msg.ID})
	rejected(t, r, err, "not_found")
	r, err = h.call(t, reader, app.Prefix+".message.flag.update", map[string]any{"id": msg.ID, "read": true})
	rejected(t, r, err, "conflict")
}

func bindMailApplicationFixture(t *testing.T, h *mailHarness, m *mail.Module, entries []registry.Entry) {
	t.Helper()
	catalog := registry.New(entries)
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	h.iam.BindAuthorizationCatalog(catalog)
	h.gw = gateway.New(gateway.Options{
		Registry: catalog, Identity: h.iam, Pool: h.pool,
		Approvals: approval.NewStore(h.pool), Audit: audit.NewStore(h.pool), Events: eventhub.NewStore(h.pool),
	})
	(mail.Plugin{Module: m}).AttachGateway(h.gw)
}

// Seed a verified binding without contacting an external mail server. The
// original owner is deliberately left as a stale legacy mailbox member.
func applicationDispatchBox(t *testing.T, h *mailHarness, creator projectActor, app mail.Application) int64 {
	t.Helper()
	ctx := t.Context()
	box := h.mailbox(t, creator, app.Purpose+"@example.test", false)
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE mail_mailboxes SET owner_account_id=NULL,created_by=$2,owner_installation=$3,owner_purpose=$4 WHERE id=$1", []any{box, creator.id, app.Installation, app.Purpose}},
		{"UPDATE mail_channels SET verification_status='ok' WHERE mailbox_id=$1", []any{box}},
		{"INSERT INTO mail_mailbox_members(tenant_id,mailbox_id,account_id,can_read,can_read_sent,can_send,can_download) VALUES('tenant-a',$1,$2,true,true,true,true)", []any{box, creator.id}},
		{"INSERT INTO mail_application_bindings(tenant_id,owner_installation,purpose,mailbox_id) VALUES('tenant-a',$1,$2,$3)", []any{app.Installation, app.Purpose, box}},
	} {
		if _, err := h.pool.Exec(ctx, step.sql, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	return box
}

func TestMailApplicationHistoryAndReceiptIsolation(t *testing.T) {
	h, app, other := applicationMemberHarness(t)
	ctx := t.Context()
	creator := h.account(t, "app-creator", "mail:send", "mail:read")
	box := applicationDispatchBox(t, h, creator, app)
	q := dbgen.New(h.pool)
	row, err := q.MailMessageCreate(ctx, dbgen.MailMessageCreateParams{
		TenantID: "tenant-a", MailboxID: box, Direction: "inbound", Folder: "inbox", ProviderUid: "app-inbound", FromAddress: "candidate@example.test",
		Subject: "Application", BodyText: "Private application", OccurredAt: pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	permissions := []string{app.Prefix + ".message.list", app.Prefix + ".message.get", app.Prefix + ".message.flag.update", app.Prefix + ".message.unread.count"}
	reader := h.account(t, "app-reader", permissions...)
	peer := h.account(t, "app-peer", permissions...)
	outsider := h.account(t, "app-other", other.Prefix+".message.get", other.Prefix+".message.flag.update", "support.mailbox.message.get")
	get := map[string]any{"id": row.ID}
	flag := map[string]any{"id": row.ID, "read": true}
	check := func(actor projectActor, want int) {
		t.Helper()
		got := decodePayload[struct{ Count int }](t, h.ok(t, actor, app.Prefix+".message.unread.count", nil).Data)
		list := decodePayload[struct {
			Total int
			Items []struct{ Read bool }
		}](t, h.ok(t, actor, app.Prefix+".message.list", map[string]any{"folder": "inbox"}).Data)
		message := decodePayload[struct{ Read, CanSend, CanDownload bool }](t, h.ok(t, actor, app.Prefix+".message.get", get).Data)
		if got.Count != want || list.Total != 1 || len(list.Items) != 1 || list.Items[0].Read != (want == 0) || message.Read != (want == 0) || message.CanSend || message.CanDownload {
			t.Fatalf("unexpected permissions or receipt for %s: %+v %+v %+v", actor.name, got, list, message)
		}
	}
	check(reader, 1)
	h.ok(t, reader, app.Prefix+".message.flag.update", flag)
	check(reader, 0)
	check(peer, 1)
	for _, denial := range []struct {
		actor projectActor
		cap   string
		input map[string]any
		code  string
	}{
		{creator, "mail.message.get", get, "not_found"},
		{creator, "mail.message.flag.update", flag, "conflict"},
		{creator, app.Prefix + ".message.get", get, "forbidden"},
		{outsider, other.Prefix + ".message.get", get, "not_found"},
		{outsider, "support.mailbox.message.get", get, "not_found"},
		{outsider, other.Prefix + ".message.flag.update", flag, "conflict"},
		{reader, app.Prefix + ".message.get", map[string]any{"id": row.ID, "ownerInstallation": app.Installation}, "invalid"},
	} {
		res, err := h.call(t, denial.actor, denial.cap, denial.input)
		rejected(t, res, err, denial.code)
	}
	res, err := h.callWith(t, reader, app.Prefix+".message.get", get, "", contracts.OriginAgent)
	succeeded(t, res, err)
	if v := decodePayload[struct{ Read, CanSend, CanDownload bool }](t, res.Data); !v.Read || v.CanSend || v.CanDownload {
		t.Fatalf("agent received wrong application mailbox scope: %+v", v)
	}
	res, err = h.callWith(t, creator, app.Prefix+".message.get", get, "", contracts.OriginAgent)
	rejected(t, res, err, "forbidden")
	modelReader := reader
	modelReader.ctx = gateway.WithModelContext(reader.ctx)
	res, err = h.call(t, modelReader, app.Prefix+".message.get", get)
	succeeded(t, res, err)
	legacyOptions := decodePayload[struct{ Items []any }](t, h.ok(t, creator, "mail.mailbox.options", nil).Data)
	if len(legacyOptions.Items) != 0 {
		t.Fatal("application mailbox disclosed through legacy membership")
	}
	receive := maildb.New(h.pool)
	due, err := receive.ReceiveDueIDs(ctx, receiverSchedule(t, app))
	if err != nil || len(due) != 1 {
		t.Fatalf("active application receive schedule: %+v %v", due, err)
	}
	channel, err := receive.ReceiveDue(ctx, maildb.ReceiveDueParams{TenantID: "tenant-a", ID: due[0].ID, Protocol: "pop3"})
	if err != nil || channel.OwnerInstallation != app.Installation || channel.OwnerPurpose != app.Purpose {
		t.Fatalf("invalid incoming owner: %v", err)
	}
	if _, err = h.pool.Exec(ctx, "DELETE FROM mail_application_bindings WHERE mailbox_id=$1", box); err != nil {
		t.Fatal(err)
	}
	due, err = receive.ReceiveDueIDs(ctx, receiverSchedule(t, app))
	if err != nil || len(due) != 0 {
		t.Fatal("unbound mailbox still scheduled")
	}
	check(reader, 0)
	check(peer, 1)
}

func TestMailApplicationOutboxAndAttachmentIsolation(t *testing.T) {
	h, app, other := applicationMemberHarness(t)
	ctx := t.Context()
	creator := h.account(t, "creator", "mail:send", "mail:read")
	box := applicationDispatchBox(t, h, creator, app)
	otherBox := applicationDispatchBox(t, h, creator, other)
	sender := h.account(t, "app-sender", app.Prefix+".send", app.Prefix+".attachment.upload", app.Prefix+".delivery.list", "file.upload", "file.content.read", other.Prefix+".send")
	peer := h.account(t, "app-reviewer", app.Prefix+".message.list", app.Prefix+".message.get", app.Prefix+".attachment.read", app.Prefix+".delivery.list", other.Prefix+".attachment.read")
	legacy := h.account(t, "legacy", "mail:send", "mail:read", app.Prefix+".send", app.Prefix+".attachment.upload", "file.upload")
	personal := h.mailbox(t, legacy, "personal@example.test", false)
	upload := map[string]any{"name": "report.txt", "content": base64.StdEncoding.EncodeToString([]byte("private report"))}
	submit := func(actor projectActor, cap string, mailboxID, fileID int64, key string) (*contracts.Result, error) {
		t.Helper()
		in := map[string]any{"clientKey": key, "subject": "Status", "markdown": "Report", "to": []any{map[string]any{"address": "recipient@example.test"}}}
		if mailboxID != 0 {
			in["mailboxId"] = mailboxID
		}
		if fileID != 0 {
			in["fileIds"] = []any{fileID}
		}
		return h.call(t, actor, cap, in)
	}
	type choices struct{ Items []struct{ ID int64 } }
	options := decodePayload[choices](t, h.ok(t, sender, app.Prefix+".options", nil).Data)
	if len(options.Items) != 1 || options.Items[0].ID != box {
		t.Fatalf("unexpected sender options: %+v", options)
	}
	id := rowID(t, h.ok(t, sender, app.Prefix+".attachment.upload", upload))
	result, err := h.call(t, sender, "file.content.read", map[string]any{"id": id})
	rejected(t, result, err, "not_found")
	result, err = submit(sender, other.Prefix+".send", otherBox, id, "wrong-app")
	rejected(t, result, err, "not_found")
	result, err = submit(sender, app.Prefix+".send", otherBox, 0, "wrong-id")
	rejected(t, result, err, "not_found")
	result, err = submit(creator, "mail.message.send", box, 0, "legacy-member")
	rejected(t, result, err, "not_found")
	legacyFile := rowID(t, h.ok(t, legacy, app.Prefix+".attachment.upload", upload))
	result, err = submit(legacy, "mail.message.send", personal, legacyFile, "export")
	rejected(t, result, err, "not_found")
	result, err = submit(legacy, app.Prefix+".send", box, id, "foreign-owner")
	rejected(t, result, err, "not_found")
	upload["mailboxId"] = personal
	personalFile := rowID(t, h.ok(t, legacy, "mail.attachment.upload", upload))
	result, err = submit(legacy, app.Prefix+".send", box, personalFile, "personal-file")
	rejected(t, result, err, "not_found")
	result, err = submit(sender, app.Prefix+".send", 0, id, "accepted")
	sent := decodePayload[struct{ MessageID, DeliveryID int64 }](t, succeeded(t, result, err).Data)
	for _, check := range []struct {
		actor projectActor
		count int
	}{{sender, 1}, {peer, 0}} {
		deliveries := decodePayload[choices](t, h.ok(t, check.actor, app.Prefix+".delivery.list", nil).Data)
		if len(deliveries.Items) != check.count {
			t.Fatalf("unexpected %s deliveries: %+v", check.actor.name, deliveries)
		}
	}
	message := decodePayload[struct {
		Attachments []struct{ ID int64 }
		CanDownload bool
	}](t, h.ok(t, peer, app.Prefix+".message.get", map[string]any{"id": sent.MessageID}).Data)
	if !message.CanDownload || len(message.Attachments) != 1 {
		t.Fatalf("missing team attachment: %+v", message)
	}
	download := map[string]any{"messageId": sent.MessageID, "attachmentId": message.Attachments[0].ID}
	content := decodePayload[files.FileContent](t, h.ok(t, peer, app.Prefix+".attachment.read", download).Data)
	if string(content.Content) != "private report" {
		t.Fatal("wrong team attachment")
	}
	result, err = h.call(t, peer, other.Prefix+".attachment.read", download)
	rejected(t, result, err, "not_found")
	result, err = h.call(t, creator, "mail.attachment.read", download)
	rejected(t, result, err, "not_found")

	process := func(id int64, attempt int, status, code string) {
		t.Helper()
		worker := sharedDispatchWorker(t, "mail.outbound.process")
		res, err := h.callWith(t, worker, "mail.outbound.process", map[string]any{"id": id}, fmt.Sprintf("app-%d-%d", id, attempt), contracts.OriginEvent)
		succeeded(t, res, err)
		var actualStatus, actualCode string
		if err = h.pool.QueryRow(ctx, "SELECT status,error_code FROM mail_outbound_deliveries WHERE id=$1 AND owner_installation=$2 AND owner_purpose=$3", id, app.Installation, app.Purpose).Scan(&actualStatus, &actualCode); err != nil || actualStatus != status || actualCode != code {
			t.Fatalf("outbound attempt %d: %s/%s %v", attempt, actualStatus, actualCode, err)
		}
	}
	// No endpoints are allowed by this fixture. Reaching SMTP confirms the
	// original app grant and private upload were both accepted on the worker.
	process(sent.DeliveryID, 1, "queued", "unavailable")
	result, err = submit(legacy, app.Prefix+".send", box, legacyFile, "revoked")
	revoked := decodePayload[struct{ DeliveryID int64 }](t, succeeded(t, result, err).Data)
	tag, err := h.pool.Exec(ctx, `UPDATE iam_context_role_grants g SET revoked_at=now()
		FROM iam_roles r WHERE r.tenant_id=g.tenant_id AND r.id=g.role_id
		  AND r.tenant_id='tenant-a' AND r.code=$1`, legacy.name)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("failed to revoke the submitter role: %v", err)
	}
	process(revoked.DeliveryID, 1, "failed", "permission_revoked")
	if _, err = h.pool.Exec(ctx, "DELETE FROM mail_application_bindings WHERE mailbox_id=$1", box); err != nil {
		t.Fatal(err)
	}
	if _, err = h.pool.Exec(ctx, "UPDATE mail_outbound_deliveries SET next_attempt_at=now() WHERE id=$1", sent.DeliveryID); err != nil {
		t.Fatal(err)
	}
	process(sent.DeliveryID, 2, "failed", "permission_revoked")
	if len(decodePayload[choices](t, h.ok(t, sender, app.Prefix+".options", nil).Data).Items) != 0 {
		t.Fatal("unbound sender offered")
	}
	result, err = submit(sender, app.Prefix+".send", 0, 0, "unbound")
	rejected(t, result, err, "not_found")
	h.ok(t, peer, app.Prefix+".attachment.read", download)
}

func TestMailApplicationTrustedCaller(t *testing.T) {
	const trusted, untrusted = "recruitment.candidate.read", "recruitment.preview.read"
	h := newMailHarness(t)
	ctx := t.Context()
	app := mail.Application{
		Installation: "builtin:fixture-recruitment", Purpose: "intake", Prefix: "recruitment.mailbox",
		Mode: "both", Callers: []string{trusted + "@1.0.0"},
	}
	if _, err := h.pool.Exec(ctx, "INSERT INTO runtime_installations(tenant_id,plugin_id,version,status) VALUES('tenant-a',$1,'1.0.0','enabled')", app.Installation); err != nil {
		t.Fatal(err)
	}
	m := mail.New(h.core, mail.Options{})
	entries := append(m.Entries(), m.ApplicationEntries(app)...)
	child := app.Prefix + ".message.get"
	var message contracts.Definition
	for _, e := range entries {
		if e.Definition.Name == child {
			message = e.Definition
		}
	}
	// Both handlers try to claim a human origin. Only the actual versioned
	// parent in the invocation context may access the application message.
	parent := func(name, version string) registry.Entry {
		d := message
		d.Name, d.Version, d.Executor = name, version, "go:"+name
		return registry.Entry{Definition: d, Handler: contracts.Handler{Execute: func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
			r, err := h.gw.Invoke(ctx, gateway.Request{Name: child, Version: "1.0.0", Input: in, Origin: contracts.OriginHumanUI})
			if err != nil {
				return contracts.Output{}, err
			}
			if r.Status != contracts.StatusSucceeded {
				return contracts.Output{}, contracts.Problem(r.ErrorCode)
			}
			return contracts.Output{Data: r.Data}, nil
		}}}
	}
	entries = append(entries, parent(trusted, "1.0.0"), parent(trusted, "1.0.1"), parent(untrusted, "1.0.0"))
	bindMailApplicationFixture(t, h, m, entries)

	reader := h.account(t, "trusted-reader", trusted, untrusted, child, app.Prefix+".send")
	partial := h.account(t, "parent-only", trusted)
	box := applicationDispatchBox(t, h, reader, app)
	messageRow, err := dbgen.New(h.pool).MailMessageCreate(ctx, dbgen.MailMessageCreateParams{
		TenantID: "tenant-a", MailboxID: box, Direction: "inbound", Folder: "inbox", ProviderUid: "trusted-parent",
		FromAddress: "applicant@example.test", Subject: "Private", BodyText: "Applicant history", OccurredAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"id": messageRow.ID}
	got := decodePayload[struct{ BodyText string }](t, h.ok(t, reader, trusted, input).Data)
	agent, err := h.callWith(t, reader, trusted, input, "", contracts.OriginAgent)
	succeeded(t, agent, err)
	if decodePayload[struct{ BodyText string }](t, agent.Data).BodyText != got.BodyText {
		t.Fatal("agent did not receive the same authorized child result")
	}
	if got.BodyText != "Applicant history" {
		t.Fatal("authorized parent failed to read the source")
	}
	for _, denial := range []struct {
		actor  projectActor
		name   string
		origin contracts.Origin
	}{
		{reader, untrusted, contracts.OriginHumanUI},
		{reader, child, contracts.OriginCapability},
		{reader, untrusted, contracts.OriginAgent},
		{partial, trusted, contracts.OriginAgent},
		{partial, trusted, contracts.OriginHumanUI},
	} {
		r, err := h.callWith(t, denial.actor, denial.name, input, "", denial.origin)
		rejected(t, r, err, "forbidden")
	}
	r, err := h.gw.Invoke(reader.ctx, gateway.Request{Name: trusted, Version: "1.0.1", Input: input, Origin: contracts.OriginHumanUI})
	rejected(t, r, err, "forbidden")

	send := map[string]any{"clientKey": "pending", "subject": "Message", "markdown": "Hello", "to": []any{map[string]any{"address": "recipient@example.test"}}}
	receipt := decodePayload[struct{ DeliveryID int64 }](t, h.ok(t, reader, app.Prefix+".send", send).Data)
	if _, err = h.pool.Exec(ctx, "UPDATE runtime_installations SET status='disabled' WHERE tenant_id='tenant-a' AND plugin_id=$1", app.Installation); err != nil {
		t.Fatal(err)
	}
	if due, err := maildb.New(h.pool).ReceiveDueIDs(ctx, receiverSchedule(t, app)); err != nil || len(due) != 0 {
		t.Fatalf("disabled application still scheduled for receive: %+v %v", due, err)
	}
	for _, capability := range []string{child, trusted} {
		r, err := h.call(t, reader, capability, input)
		rejected(t, r, err, "unavailable")
	}
	send["clientKey"] = "after-disable"
	r, err = h.call(t, reader, app.Prefix+".send", send)
	rejected(t, r, err, "unavailable")
	worker := sharedDispatchWorker(t, "mail.outbound.process")
	r, err = h.callWith(t, worker, "mail.outbound.process", map[string]any{"id": receipt.DeliveryID}, "disabled-outbound", contracts.OriginEvent)
	if status := decodePayload[struct{ Status string }](t, succeeded(t, r, err).Data).Status; status != "failed" {
		t.Fatalf("disabled application outbound status: %s", status)
	}
	var channel int64
	if err = h.pool.QueryRow(ctx, "SELECT id FROM mail_channels WHERE mailbox_id=$1 AND direction='receive'", box).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	worker = sharedDispatchWorker(t, "mail.inbox.sync")
	r, err = h.callWith(t, worker, "mail.inbox.sync", map[string]any{"channelId": channel}, "disabled-inbound", contracts.OriginEvent)
	rejected(t, r, err, "forbidden")
}

func TestMailReceiveScheduleAdvancesPastFailedBatch(t *testing.T) {
	h, app, _ := applicationMemberHarness(t)
	ctx := t.Context()
	for i := 0; i < 20; i++ {
		h.mailbox(t, h.root, fmt.Sprintf("pending-%d@example.test", i), false)
	}
	box := applicationDispatchBox(t, h, h.root, app)
	var next int64
	if err := h.pool.QueryRow(ctx, `UPDATE mail_channels SET next_sync_at=now()-interval '1 minute'
		WHERE mailbox_id=$1 AND direction='receive' RETURNING id`, box).Scan(&next); err != nil {
		t.Fatal(err)
	}
	q := maildb.New(h.pool)
	params := receiverSchedule(t, app)
	batch, err := q.ReceiveDueIDs(ctx, params)
	if err != nil || len(batch) != 20 || batch[19].ID == next {
		t.Fatalf("expected the original due batch: %+v %v", batch, err)
	}
	// A failed connection rolls back both its lease and its due time. No
	// row changes between these calls, but the next due inbox still runs.
	params.AfterChannelID, params.AfterSyncAt = batch[19].ID, batch[19].NextSyncAt
	again, err := q.ReceiveDueIDs(ctx, params)
	if err != nil || len(again) != 20 || again[0].ID != next || again[1].ID != batch[0].ID {
		t.Fatalf("did not advance and wrap around the failed batch: %+v %v", again, err)
	}
}
