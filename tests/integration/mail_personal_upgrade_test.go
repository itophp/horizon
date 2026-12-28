//go:build integration

package tests

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"horizon/applications/mail"
	"horizon/deployment"
	"horizon/deployment/database"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestMailPersonalUpgradePreservesData(t *testing.T) {
	// iamFixture already starts the mail plugin. Seed the deployment's original
	// owner-only tables before that hook so this exercises a genuine upgrade.
	ctx := t.Context()
	dsn := isolatedIAMDatabase(t)
	if _, err := database.Initialize(ctx, dsn, database.Options{SkipAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var ownerRequired bool
	if err := pool.QueryRow(ctx, `SELECT attnotnull FROM pg_attribute
		WHERE attrelid='mail_mailboxes'::regclass AND attname='owner_account_id'`).Scan(&ownerRequired); err != nil || !ownerRequired {
		t.Fatalf("expected owner-only schema before plugin start: %v", err)
	}
	root, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-a", "root-admin", accountCompletionPassword, deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	harness := projectHarnessForPool(t, pool, root)
	core := governance.New(pool, harness.iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), PublicWorkspace: "tenant-a", StorageRoot: t.TempDir(),
	})
	h := &mailHarness{projectHarness: harness, core: core}
	owner := h.account(t, "personal-owner", "mail:configure", "mail:read", "mail:send")
	box := h.seedMailbox(t, owner, "personal@example.test", true)
	if _, err = pool.Exec(ctx, "UPDATE mail_mailboxes SET status='active',revision=revision+1 WHERE id=$1", box); err != nil {
		t.Fatal(err)
	}
	var read, unread, sent, delivery int64
	err = pool.QueryRow(ctx, `WITH messages AS (
		INSERT INTO mail_messages(tenant_id,mailbox_id,owner_account_id,direction,folder,provider_uid,subject,body_text,read_at)
		VALUES ('tenant-a',$1,$2,'inbound','inbox','old-1','Read','History',now()),
		       ('tenant-a',$1,$2,'inbound','inbox','old-2','Unread','New message',NULL),
		       ('tenant-a',$1,$2,'outbound','sent','old-3','Pending','Queued message',NULL)
		RETURNING id,provider_uid
	) SELECT max(id) FILTER (WHERE provider_uid='old-1'), max(id) FILTER (WHERE provider_uid='old-2'),
	         max(id) FILTER (WHERE provider_uid='old-3') FROM messages`, box, owner.id).Scan(&read, &unread, &sent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO mail_message_recipients(tenant_id,message_id,kind,address)
		VALUES ('tenant-a',$1,'to','recipient@example.test')`, sent); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO mail_outbound_deliveries(tenant_id,mailbox_id,message_id,submitted_by)
		VALUES ('tenant-a',$1,$2,$3) RETURNING id`, box, sent, owner.id).Scan(&delivery); err != nil {
		t.Fatal(err)
	}

	// Compare every original column, including the sealed credentials, exact
	// read timestamp and retry schedule, without printing secrets on failure.
	snapshot := func() string {
		t.Helper()
		var rows string
		err := pool.QueryRow(ctx, `SELECT jsonb_build_object(
			'boxes', (SELECT jsonb_agg(to_jsonb(b) - 'created_by' - 'owner_installation' - 'owner_purpose' ORDER BY id) FROM mail_mailboxes b),
			'credentials', (SELECT jsonb_agg(c ORDER BY id) FROM mail_credentials c),
			'channels', (SELECT jsonb_agg(c ORDER BY id) FROM mail_channels c),
			'messages', (SELECT jsonb_agg(m ORDER BY id) FROM mail_messages m),
			'recipients', (SELECT jsonb_agg(r ORDER BY id) FROM mail_message_recipients r),
			'deliveries', (SELECT jsonb_agg(to_jsonb(d) - 'identity_binding_id' - 'owner_installation' - 'owner_purpose' ORDER BY id) FROM mail_outbound_deliveries d)
		)::text`).Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := snapshot()
	plugin := mail.Plugin{Module: mail.New(core, mail.Options{})}
	for i := range 2 {
		if err := plugin.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if snapshot() != before {
			t.Fatalf("personal records changed on start %d", i+1)
		}
	}

	// Reconcile the managed application installation as in iamFixture before
	// exercising the tenant's capabilities through the deployment Gateway.
	deploymentHandler(app.System{}, core, h.iam)
	settings := decodePayload[struct {
		DefaultSend bool
		Channels    []struct{ Protocol string }
	}](t, h.ok(t, owner, "mail.mailbox.get", map[string]any{"id": box}).Data)
	if !settings.DefaultSend || len(settings.Channels) != 2 || settings.Channels[0].Protocol != "pop3" || settings.Channels[1].Protocol != "smtp" {
		t.Fatalf("personal sending default or channels changed: %+v", settings)
	}
	get := map[string]any{"id": read}
	message := decodePayload[struct {
		BodyText     string
		Read, Shared bool
	}](t, h.ok(t, owner, "mail.message.get", get).Data)
	if !message.Read || message.Shared || message.BodyText != "History" {
		t.Fatal("personal message lost its content, privacy or read state")
	}
	result, err := h.call(t, h.root, "mail.message.get", get)
	rejected(t, result, err, "not_found")
	count := func() int {
		return decodePayload[struct{ Count int }](t, h.ok(t, owner, "mail.message.unread.count", nil).Data).Count
	}
	if count() != 1 {
		t.Fatal("unread count changed after upgrade")
	}
	h.ok(t, owner, "mail.message.flag.update", map[string]any{"id": unread, "read": true})
	var personal bool
	err = pool.QueryRow(ctx, `SELECT m.read_at IS NOT NULL AND b.created_by IS NULL AND b.owner_installation='' AND b.owner_purpose='' AND NOT EXISTS (SELECT 1 FROM mail_application_bindings)
		AND NOT EXISTS (SELECT 1 FROM mail_mailbox_members) AND NOT EXISTS (SELECT 1 FROM mail_message_reads)
		FROM mail_messages m JOIN mail_mailboxes b ON b.id=m.mailbox_id WHERE m.id=$1`, unread).Scan(&personal)
	if err != nil || !personal || count() != 0 {
		t.Fatalf("personal mailbox no longer uses the original read state: %v", err)
	}
	queue := decodePayload[struct {
		Items []struct {
			ID, MessageID int64
			Status        string
		}
	}](t, h.ok(t, owner, "mail.delivery.list", nil).Data)
	if len(queue.Items) != 1 || queue.Items[0].ID != delivery || queue.Items[0].MessageID != sent || queue.Items[0].Status != "queued" {
		t.Fatalf("personal delivery missing after upgrade: %+v", queue.Items)
	}
	h.ok(t, owner, "mail.delivery.cancel", map[string]any{"id": delivery})
}
