//go:build integration

package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"horizon/deployment"
	gen "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/settings"
)

func TestMailApplicationSettings(t *testing.T) {
	var iam *identity.Service
	handler, pool, _ := iamFixture(t, func(service *identity.Service, _ *pgxpool.Pool, _ *genidentity.AccountRecord) {
		iam = service
	})
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	const key = "mail.sendMaxRecipients"
	catalog := decodeData[ar.InstallationCatalog](t, root.invoke(t, "application.runtime.installation.list", map[string]any{}, true))
	found := false
	for _, state := range catalog.Applications {
		if state.ApplicationID == "mail" && state.Configurable {
			found = true
		}
	}
	if !found {
		t.Fatal("managed mail settings missing from application catalog")
	}
	read := func(app string) settings.SettingsWorkspace {
		t.Helper()
		in := map[string]any{}
		if app != "" {
			in["applicationId"] = app
		}
		return decodeData[settings.SettingsWorkspace](t, root.invoke(t, "settings.workspace.read", in, true))
	}
	check := func(want string) {
		t.Helper()
		w := read("mail")
		if len(w.Definitions) != 6 || len(w.Entries) != 6 {
			t.Fatalf("wrong field count %d/%d", len(w.Definitions), len(w.Entries))
		}
		for _, e := range w.Entries {
			if e.Key == key && e.Value == want {
				return
			}
		}
		t.Fatalf("expected %s = %s", key, want)
	}
	check("200")
	public := read("")
	for _, d := range public.Definitions {
		if strings.HasPrefix(d.Key, "mail.") {
			t.Fatalf("app key in public settings %s", d.Key)
		}
	}
	draftInput := func(app, k, v string, base int64) map[string]any {
		in := map[string]any{"target": map[string]any{"kind": "workspace", "id": 0}, "changes": []map[string]any{{"key": k, "operation": "set", "value": v}}, "baseRevision": base, "reason": "test configuration ownership"}
		if app != "" {
			in["applicationId"] = app
		}
		return in
	}
	for _, in := range []map[string]any{draftInput("", key, "3", public.Revision), draftInput("mail", "branding.name", "\"brand\"", 0), draftInput("mail", key, "201", 0)} {
		result := decodeBody[gen.CapabilityResult](t, root.invoke(t, "settings.draft.create", in, true))
		if result.ErrorCode != "invalid" {
			t.Fatalf("unexpected result %s/%s", result.Status, result.ErrorCode)
		}
	}
	publish := func(app, k, v string) settings.ChangeRecord {
		t.Helper()
		base := read(app).Revision
		draft := decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.create", draftInput(app, k, v, base), true))
		in := map[string]any{"id": draft.ID, "baseRevision": base, "proof": ""}
		if app != "" {
			if base == 0 {
				check("200")
			}
			if result := decodeBody[gen.CapabilityResult](t, root.invoke(t, "settings.draft.publish", in, true)); result.ErrorCode != "conflict" {
				t.Fatalf("wrong scope published %s", result.ErrorCode)
			}
			in["applicationId"] = app
		}
		return decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.publish", in, true))
	}
	first := publish("mail", key, "1")
	check("1")
	send := root.invoke(t, "mail.message.send", map[string]any{"clientKey": "limits-check-key", "mailboxId": 1, "to": []any{map[string]any{"address": "first@example.test"}}, "cc": []any{map[string]any{"address": "second@example.test"}}, "subject": "limit check", "markdown": "sample"}, true)
	if !strings.Contains(send.Body.String(), "recipients") || !strings.Contains(send.Body.String(), "maxItems") {
		t.Fatalf("send did not enforce configured recipient limit: %s", send.Body.String())
	}
	platform := publish("", "branding.name", "\"Platform\"")
	publish("mail", key, "2")
	check("2")
	rollback := func(app string, id int64) {
		t.Helper()
		rev := read(app).Revision
		proof := map[string]any{"password": "TestOnly!2026Secure", "operation": "settings.rollback", "resourceId": id, "revision": rev}
		in := map[string]any{"id": id, "baseRevision": rev, "reason": "revert selected settings"}
		if app != "" {
			in["applicationId"] = app
			proof["applicationId"] = app
		}
		in["proof"] = decodeData[settings.ReauthProof](t, root.invoke(t, "settings.password.verify", proof, true)).Proof
		decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.history.rollback", in, true))
	}
	rollback("", platform.ID)
	check("2")
	rollback("mail", first.ID)
	check("1")
	for _, e := range read("").Entries {
		if e.Key == key || e.Key == "branding.name" && e.Value != "\"Platform\"" {
			t.Fatalf("platform settings affected: %+v", e)
		}
	}

	base := read("mail").Revision
	draft := decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.create", draftInput("mail", key, "3", base), true))
	schedule := func() settings.SettingSchedule {
		t.Helper()
		return decodeData[settings.SettingSchedule](t, root.invoke(t, "settings.schedule.create", map[string]any{
			"applicationId": "mail", "id": draft.ID, "baseRevision": base, "proof": "",
			"scheduledAt": time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339),
		}, true))
	}
	job := schedule()
	list := func(in map[string]any) []settings.SettingSchedule {
		t.Helper()
		return decodeData[[]settings.SettingSchedule](t, root.invoke(t, "settings.schedule.list", in, true))
	}
	owner := map[string]any{"applicationId": "mail"}
	if got := list(owner); len(got) != 1 || got[0].ID != job.ID || len(list(map[string]any{})) != 0 {
		t.Fatal("scheduled mail draft not isolated from platform queue")
	}
	if result := decodeBody[gen.CapabilityResult](t, root.invoke(t, "settings.schedule.cancel", map[string]any{"id": job.ID}, true)); result.ErrorCode != "not_found" {
		t.Fatalf("unexpected cross-scope cancellation result %q", result.ErrorCode)
	}
	decodeData[map[string]any](t, root.invoke(t, "settings.schedule.cancel", map[string]any{"applicationId": "mail", "id": job.ID}, true))
	check("1")

	job = schedule()
	if _, err := pool.Exec(t.Context(), `UPDATE gov_settings_schedules SET scheduled_at = now() WHERE tenant_id = 'tenant-a' AND id = $1`, job.ID); err != nil {
		t.Fatal(err)
	}
	worker := settings.New(governance.New(pool, iam, governance.Options{}))
	if err := worker.ProcessScheduledOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, record := range list(owner) {
		if record.ID == job.ID && record.Status != "published" {
			t.Fatalf("schedule %d: %s %s", job.ID, record.Status, record.ErrorCode)
		}
	}
	check("3")
	exported := decodeData[[]settings.ChangeEntry](t, root.invoke(t, "settings.export.read", map[string]any{}, true))
	for _, entry := range exported {
		if strings.HasPrefix(entry.Key, "mail.") {
			t.Fatal("mail setting leaked through platform export")
		}
	}
	if _, err := identity.BootstrapWithTenantProvisioning(t.Context(), pool, "tenant-b", "second-root", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant); err != nil {
		t.Fatal(err)
	}
	other := loginTenantIAM(t, handler, "second-root", "tenant-b")
	isolated := decodeData[settings.SettingsWorkspace](t, other.invoke(t, "settings.workspace.read", owner, true))
	if isolated.Revision != 0 || len(isolated.History) != 0 || len(isolated.Drafts) != 0 {
		t.Fatal("mail settings history visible in another tenant")
	}
	for _, entry := range isolated.Entries {
		if entry.Key == key {
			if entry.Value != "200" || entry.Overridden {
				t.Fatal("mail setting override visible in another tenant")
			}
			return
		}
	}
	t.Fatal("mail settings not provisioned in second tenant")
}
