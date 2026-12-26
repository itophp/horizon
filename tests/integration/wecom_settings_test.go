//go:build integration

package tests

import (
	"encoding/json"
	"strings"
	"testing"

	"horizon/applications/wecom/channel"
	gen "horizon/foundation/gen/capability"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/settings"
)

func TestWeComApplicationSettings(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	type obj = map[string]any
	for _, action := range []struct {
		name string
		in   obj
	}{
		{"install", obj{"pluginId": "builtin:wecom", "version": "1.1.0"}},
		{"enable", obj{"pluginId": "builtin:wecom", "revision": 1}},
	} {
		checkIAMInvocation(t, root.invoke(t, "application.runtime.installation."+action.name, action.in, true))
	}
	catalog := decodeData[ar.InstallationCatalog](t, root.invoke(t, "application.runtime.installation.list", obj{}, true))
	found := false
	for _, app := range catalog.Applications {
		if app.ApplicationID == "wecom" && app.Configurable {
			found = true
		}
	}
	if !found {
		t.Fatal("missing WeCom configuration action")
	}
	read := func(in obj) settings.SettingsWorkspace {
		t.Helper()
		res := root.invoke(t, "settings.workspace.read", in, true)
		if strings.Contains(res.Body.String(), "not-real") {
			t.Fatal("secret in workspace")
		}
		return decodeData[settings.SettingsWorkspace](t, res)
	}
	for _, d := range read(obj{}).Definitions {
		if strings.HasPrefix(d.Key, "wecom.") {
			t.Fatal("WeCom in system settings")
		}
	}
	app := obj{"applicationId": "wecom"}
	w := read(app)
	if len(w.Definitions) != 4 {
		t.Fatal("incorrect settings ownership")
	}
	check := func(want bool) {
		t.Helper()
		res := root.invoke(t, "wecom.configuration.check", obj{}, true)
		if strings.Contains(res.Body.String(), "not-real") {
			t.Fatal("secret in check")
		}
		got := decodeData[obj](t, res)
		if got["valid"] != want {
			t.Fatalf("check = %v", got)
		}
	}
	check(false)
	changes := []obj{}
	for k, v := range wecomTestSettings() {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		changes = append(changes, obj{"key": k, "operation": "set", "value": string(raw)})
	}
	in := obj{"baseRevision": w.Revision, "changes": changes, "reason": "configure WeCom", "target": obj{"kind": "workspace", "id": 0}}
	if result := decodeBody[gen.CapabilityResult](t, root.invoke(t, "settings.draft.create", in, true)); result.ErrorCode != "invalid" {
		t.Fatal("accepted WeCom in system settings")
	}
	in["applicationId"] = "wecom"
	draftResult := root.invoke(t, "settings.draft.create", in, true)
	if strings.Contains(draftResult.Body.String(), "not-real") {
		t.Fatal("secret in draft")
	}
	draft := decodeData[settings.ChangeRecord](t, draftResult)
	check(false)
	proof := decodeData[settings.ReauthProof](t, root.invoke(t, "settings.password.verify", obj{"applicationId": "wecom", "password": "TestOnly!2026Secure", "operation": "settings.publish", "resourceId": draft.ID, "revision": w.Revision}, true))
	decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.publish", obj{"applicationId": "wecom", "id": draft.ID, "baseRevision": w.Revision, "proof": proof.Proof}, true))
	check(true)
	if read(app).Revision <= w.Revision {
		t.Fatal("revision not updated")
	}
	core := governance.New(pool, identity.New(pool, false), governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	store := &channel.Store{Core: core}
	tenants, err := store.SyncTenants(t.Context())
	if err != nil || len(tenants) != 1 || tenants[0] != "tenant-a" {
		t.Fatal("incorrect sync tenant scope", err)
	}
	cfg, err := store.Resolve(t.Context(), pool, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.ForOrganization("tenant-a", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Resolve(t.Context(), pool, "tenant-b"); err == nil {
		t.Fatal("cross-tenant access")
	}
	// A draft must leave the current token cache intact. Rotating the Secret
	// replaces the connection without redirecting publications or orders.
	before, err := cfg.ForOrganization("tenant-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	w = read(app)
	in["baseRevision"] = w.Revision
	if _, err := store.ResolveWriter(t.Context(), pool, "tenant-a"); err == nil {
		t.Fatal("directory writes used the approval credential")
	}
	in["changes"] = []obj{{"key": "wecom.secret", "operation": "set", "value": "\"not-real-new\""}, {"key": "wecom.directorySecret", "operation": "set", "value": "\"not-real-writer\""}}
	draft = decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.create", in, true))
	if pending, err := store.Resolve(t.Context(), pool, "tenant-a"); err != nil || pending != cfg {
		t.Fatal("draft affected the live connection", err)
	}
	proof = decodeData[settings.ReauthProof](t, root.invoke(t, "settings.password.verify", obj{"applicationId": "wecom", "password": "TestOnly!2026Secure", "operation": "settings.publish", "resourceId": draft.ID, "revision": w.Revision}, true))
	decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.publish", obj{"applicationId": "wecom", "id": draft.ID, "baseRevision": w.Revision, "proof": proof.Proof}, true))
	updated, err := store.Resolve(t.Context(), pool, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	if next, err := updated.ForKey("tenant-a", before.Key()); err != nil || next == before || next.Revision() != before.Revision() {
		t.Fatal("invalid secret rotation", err)
	}
	var plain bool
	writer, err := store.ResolveWriter(t.Context(), pool, "tenant-a")
	if err != nil || writer.Key() != before.Key() || writer == before {
		t.Fatal("write credential not independently isolated", err)
	}
	if err := pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM gov_values WHERE tenant_id='tenant-a' AND config_key IN ('wecom.secret','wecom.directorySecret') AND value_json::text LIKE '%not-real%')").Scan(&plain); err != nil || plain {
		t.Fatal("expected sealed secret", err)
	}
}
