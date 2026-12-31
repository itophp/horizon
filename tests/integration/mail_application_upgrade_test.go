//go:build integration

package tests

import (
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"horizon/applications/mail"
	"horizon/deployment"
	"horizon/deployment/database"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/notifications"
)

func TestMailApplicationUpgradePreservesBoundSender(t *testing.T) {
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
	root, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-a", "root-admin", accountCompletionPassword, deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	harness := projectHarnessForPool(t, pool, root)
	core := governance.New(pool, harness.iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), PublicWorkspace: "tenant-a", StorageRoot: t.TempDir(),
	})
	h := &mailHarness{projectHarness: harness, core: core}
	plugin := mail.Plugin{Module: mail.New(core, mail.Options{})}
	for _, name := range []string{"00002_shared.sql", "00003_message_access.sql"} {
		raw, err := fs.ReadFile(plugin.SchemaSource(), name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	var bound, other, sent int64
	err = pool.QueryRow(ctx, `WITH boxes AS (
		INSERT INTO mail_mailboxes(tenant_id,created_by,name,email_address,announcement_sender,status)
		VALUES ('tenant-a',$1,'Company','company@example.test',true,'disabled'),
		       ('tenant-a',$1,'Recruitment','hr@example.test',false,'active')
		RETURNING id,announcement_sender
	) SELECT max(id) FILTER (WHERE announcement_sender), max(id) FILTER (WHERE NOT announcement_sender) FROM boxes`, root.ID).Scan(&bound, &other)
	if err != nil {
		t.Fatal(err)
	}
	// A legacy dual-purpose box keeps its records, but the notification
	// settings page and connection endpoints must only see its SMTP channel.
	h.seedChannels(t, bound, "company@example.test", "smtp", "pop3")
	if _, err = pool.Exec(ctx, `INSERT INTO mail_mailbox_members(tenant_id,mailbox_id,account_id,can_read,can_download,can_send,can_read_sent)
		VALUES ('tenant-a',$1,$2,true,true,true,true)`, bound, root.ID); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO mail_messages(tenant_id,mailbox_id,direction,folder,provider_uid,subject,body_text)
		VALUES ('tenant-a',$1,'outbound','sent','original','Previous message','Original body') RETURNING id`, bound).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO mail_message_reads(tenant_id,message_id,account_id) VALUES ('tenant-a',$1,$2)`, sent, root.ID); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var data string
		if err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
			(SELECT jsonb_agg(to_jsonb(b)-'announcement_sender'-'owner_installation'-'owner_purpose' ORDER BY id) FROM mail_mailboxes b),
			(SELECT jsonb_agg(c ORDER BY id) FROM mail_credentials c),
			(SELECT jsonb_agg(c ORDER BY id) FROM mail_channels c),
			(SELECT jsonb_agg(m ORDER BY id) FROM mail_messages m),
			(SELECT jsonb_agg(r ORDER BY id) FROM mail_message_reads r),
			(SELECT jsonb_agg(a ORDER BY id) FROM mail_mailbox_members a))::text`).Scan(&data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := snapshot()
	// A deployment missing the old owner mapping must roll back even when
	// the bound sender is disabled. Otherwise queued announcements can drift.
	if err = plugin.Start(ctx); err == nil {
		t.Fatal("upgraded a bound mailbox without a deployment owner")
	}
	// Check only the schema migrated by Plugin.Start. The test search path also includes public.
	var intact bool
	if err = pool.QueryRow(ctx, `SELECT announcement_sender AND to_regclass(format('%I.mail_application_bindings', current_schema())) IS NULL
		FROM mail_mailboxes WHERE id=$1`, bound).Scan(&intact); err != nil || !intact || snapshot() != before {
		t.Fatalf("failed upgrade changed the legacy binding: %v", err)
	}
	for _, instance := range deployment.BuiltinPlugins(core).Plugins() {
		if p, ok := instance.(mail.Plugin); ok {
			plugin = p
		}
	}
	if err = plugin.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deploymentHandler(app.System{}, core, h.iam)
	type boxes struct {
		Items []struct {
			ID       int64
			Bound    bool
			Status   string
			Channels []struct{ Direction string }
		}
	}
	list := func(name string) boxes {
		t.Helper()
		return decodePayload[boxes](t, h.ok(t, h.root, name, nil).Data)
	}
	if got := list("notification.mailbox.list"); len(got.Items) != 1 || got.Items[0].ID != bound || !got.Items[0].Bound || got.Items[0].Status != "disabled" ||
		len(got.Items[0].Channels) != 1 || got.Items[0].Channels[0].Direction != "send" {
		t.Fatalf("notification settings changed: %+v", got)
	}
	if got := list("mail.shared.list"); len(got.Items) != 1 || got.Items[0].ID != other {
		t.Fatalf("unbound shared mailbox incorrectly transferred: %+v", got)
	}
	if err = pool.QueryRow(ctx, `SELECT owner_installation=$1 AND purpose=$2 FROM mail_application_bindings WHERE mailbox_id=$3`,
		notifications.MailOwnerInstallation, notifications.AnnouncementMailPurpose, bound).Scan(&intact); err != nil || !intact || snapshot() != before {
		t.Fatalf("upgrade changed original records or route: %v", err)
	}
	get := map[string]any{"id": sent}
	result, err := h.call(t, h.root, "mail.message.get", get)
	rejected(t, result, err, "not_found")
	message := decodePayload[struct {
		BodyText string
		Read     bool
	}](t, h.ok(t, h.root, "notification.mailbox.message.get", get).Data)
	if !message.Read || message.BodyText != "Original body" {
		t.Fatal("original sent message or read receipt lost")
	}
	h.ok(t, h.root, "notification.mailbox.bind", map[string]any{"mailboxId": bound, "enabled": false})
	if err = plugin.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if got := list("notification.mailbox.list"); len(got.Items) != 1 || got.Items[0].Bound || snapshot() != before {
		t.Fatal("restart reapplied the old binding or changed the original records")
	}
}
