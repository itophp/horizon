//go:build integration

package tests

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func TestMailSharedManagementAndHistory(t *testing.T) {
	h := newMailHarness(t)
	ctx := t.Context()
	admin := h.account(t, "mail-manager", "mail.shared.onboard", "mail.shared.list", "mail.shared.enable",
		"mail.shared.update", "mail.shared.credential.replace", "mail.shared.member.list", "mail.shared.member.search",
		"mail.shared.member.set", "mail:configure", "mail:read")
	member := h.account(t, "new-employee", "mail:configure", "mail:read")
	personal := h.mailbox(t, member, "personal@example.test", true)
	deny := func(actor projectActor, name string, input map[string]any, code string) {
		t.Helper()
		result, err := h.call(t, actor, name, input)
		rejected(t, result, err, code)
	}
	type choice struct {
		ID                                                 int64
		Shared, DefaultSend, CanRead, CanSend, CanDownload bool
		Channels, Password, Credential, Host               any
	}
	options := func(actor projectActor, origin contracts.Origin) []choice {
		t.Helper()
		r, err := h.callWith(t, actor, "mail.mailbox.options", map[string]any{}, "", origin)
		return decodePayload[struct{ Items []choice }](t, succeeded(t, r, err).Data).Items
	}
	deny(member, "mail.shared.list", map[string]any{}, "forbidden")
	inbox := rowID(t, h.ok(t, admin, "mail.shared.onboard", map[string]any{
		"mode": "receive", "name": "Hiring", "emailAddress": "hr@example.test", "password": "test-only",
		"receiveProtocol": "imap", "receiveHost": "imap.example.test", "receivePort": 993, "receiveTls": "tls",
	}))
	outbox := rowID(t, h.ok(t, admin, "mail.shared.onboard", map[string]any{
		"mode": "send", "name": "Announcements", "emailAddress": "announce@example.test", "password": "test-only",
		"smtpHost": "smtp.example.test", "smtpPort": 465, "smtpTls": "tls",
	}))
	type settings struct {
		ID, Revision int64
		Mode, Status string
		Channels     []struct{ Direction, VerificationStatus string }
	}
	list := func() map[int64]settings {
		t.Helper()
		items := decodePayload[struct{ Items []settings }](t, h.ok(t, admin, "mail.shared.list", map[string]any{}).Data).Items
		if len(items) != 2 {
			t.Fatalf("expected two business mailboxes, got %d", len(items))
		}
		m := map[int64]settings{}
		for _, item := range items {
			if len(item.Channels) != 1 || item.Channels[0].Direction != item.Mode {
				t.Fatalf("unexpected channel: %+v", item)
			}
			m[item.ID] = item
		}
		return m
	}
	if m := list(); m[inbox].Mode != "receive" || m[outbox].Mode != "send" {
		t.Fatal("incorrect mailbox modes")
	}
	deny(admin, "mail.mailbox.get", map[string]any{"id": inbox}, "not_found")
	deny(admin, "mail.shared.credential.replace", map[string]any{"mailboxId": personal, "purpose": "smtp", "password": "wrong-scope"}, "not_found")
	deny(member, "mail.mailbox.credential.replace", map[string]any{"mailboxId": outbox, "purpose": "smtp", "password": "wrong-scope"}, "not_found")
	q := dbgen.New(h.pool)
	for id, dir := range map[int64]string{inbox: "receive", outbox: "send"} {
		status := map[string]any{"id": id}
		deny(admin, "mail.shared.enable", status, "conflict")
		if _, err := q.MailChannelVerificationUpdate(ctx, dbgen.MailChannelVerificationUpdateParams{TenantID: "tenant-a", MailboxID: id, Direction: dir, VerificationStatus: "ok"}); err != nil {
			t.Fatal(err)
		}
		h.ok(t, admin, "mail.shared.enable", status)
	}
	settingsBefore := list()[outbox]
	h.ok(t, admin, "mail.shared.update", map[string]any{
		"id": outbox, "revision": settingsBefore.Revision, "name": "New name", "emailAddress": "announce@example.test",
		"smtpHost": "smtp.example.test", "smtpPort": 465, "smtpTls": "tls",
	})
	if m := list()[outbox]; m.Status != "active" || m.Channels[0].VerificationStatus != "ok" {
		t.Fatal("rename invalidated endpoint")
	}
	h.ok(t, admin, "mail.shared.credential.replace", map[string]any{"mailboxId": outbox, "purpose": "smtp", "password": "new-secret"})
	if m := list()[outbox]; m.Status != "unverified" || m.Channels[0].VerificationStatus != "unknown" {
		t.Fatal("rotation did not invalidate old verification")
	}
	deny(admin, "mail.shared.enable", map[string]any{"id": outbox}, "conflict")

	msg, err := q.MailMessageCreate(ctx, dbgen.MailMessageCreateParams{
		TenantID: "tenant-a", MailboxID: inbox, Direction: "inbound", Folder: "inbox", ProviderUid: "history",
		FromAddress: "sender@example.test", Subject: "History", BodyText: "Archive", OccurredAt: pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	get := map[string]any{"id": msg.ID}
	deny(member, "mail.message.get", get, "not_found")
	deny(admin, "mail.message.get", get, "not_found")
	other, err := identity.BootstrapWithTenantProvisioning(ctx, h.pool, "tenant-b", "other-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	type accounts struct{ Items []struct{ AccountID int64 } }
	result := decodePayload[accounts](t, h.ok(t, admin, "mail.shared.member.search", map[string]any{"query": "new-empl"}).Data)
	if len(result.Items) != 1 || result.Items[0].AccountID != member.id {
		t.Fatal("account search failed")
	}
	if len(decodePayload[accounts](t, h.ok(t, admin, "mail.shared.member.search", map[string]any{"query": "other-admin"}).Data).Items) != 0 {
		t.Fatal("cross-tenant account discovery")
	}
	grant := func(id, account int64) map[string]any {
		return map[string]any{"mailboxId": id, "accountId": account, "canRead": true, "canReadSent": false, "canSend": false, "canDownload": false}
	}
	deny(admin, "mail.shared.member.set", grant(inbox, other.ID), "not_found")
	deny(admin, "mail.shared.member.set", grant(personal, member.id), "not_found")
	h.ok(t, admin, "mail.shared.member.set", grant(inbox, member.id))
	members := decodePayload[accounts](t, h.ok(t, admin, "mail.shared.member.list", map[string]any{"mailboxId": inbox}).Data)
	if len(members.Items) != 1 || members.Items[0].AccountID != member.id {
		t.Fatal("incorrect member list")
	}
	h.ok(t, member, "mail.message.get", get)
	if opts := options(member, contracts.OriginHumanUI); len(opts) != 2 || opts[0].ID != personal || !opts[0].DefaultSend || opts[1] != (choice{ID: inbox, Shared: true, CanRead: true}) {
		t.Fatalf("unexpected identities or sensitive projection: %+v", opts)
	}
	if opts := options(member, contracts.OriginAgent); len(opts) != 2 || opts[0].ID != personal || !opts[0].DefaultSend || opts[1] != (choice{ID: inbox, Shared: true, CanRead: true}) {
		t.Fatal("agent mailbox options differ from the member choices")
	}
	if opts := options(admin, contracts.OriginHumanUI); len(opts) != 0 {
		t.Fatal("management grant included mailbox use")
	}
}

func TestMailSingleActionNavigation(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	for _, tc := range []struct{ username, capability, page string }{
		{"sender-only", "mail.message.send", "mail.compose-page"},
		{"operator-only", "notification.mailbox.list", ""},
	} {
		t.Run(tc.username, func(t *testing.T) {
			id := createIAMGovernanceUser(t, admin, tc.username)
			seedTenantRole(t, pool, "tenant-a", tc.username, root.ID, id, []*genidentity.PermissionGrant{
				{Permission: tc.capability, Effect: "allow", Scope: "ALL"},
			})
			user := loginTenantIAM(t, handler, tc.username, "tenant-a")
			response := user.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "mail"}, true)
			if tc.page == "" {
				if result := decodeBody[contracts.Result](t, response); result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" {
					t.Fatal("notification configuration leaked into personal mail navigation")
				}
				return
			}
			app := decodeData[ar.ApplicationV2](t, response)
			if len(app.Navigation) != 1 || app.Navigation[0].PageID != tc.page || app.Navigation[0].Badge != nil {
				t.Fatalf("unexpected navigation for %s: %+v", tc.capability, app.Navigation)
			}
		})
	}
}
