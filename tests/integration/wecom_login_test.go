//go:build integration

package tests

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"horizon/applications/wecom"
	"horizon/deployment"
	gen "horizon/foundation/gen/identity"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type testLoginExchange struct{ wecom.Login }

func (p testLoginExchange) Exchange(_ context.Context, _, _, code string) (string, error) {
	if code != "verified-code" {
		return "", fmt.Errorf("invalid test code")
	}
	return "member.a", nil
}

func TestWeComManagedLogin(t *testing.T) {
	type obj = map[string]any
	ctx := t.Context()
	handler, pool, _ := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	for _, action := range []struct {
		name  string
		input obj
	}{
		{"install", obj{"pluginId": "builtin:wecom", "version": "1.1.0"}},
		{"enable", obj{"pluginId": "builtin:wecom", "revision": 1}},
	} {
		checkIAMInvocation(t, root.invoke(t, "application.runtime.installation."+action.name, action.input, true))
	}
	opts := governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a", PublicURL: "https://mobile.example"}
	svc := identity.New(pool, false)
	core := governance.New(pool, svc, opts)
	manager := deployment.BuiltinPlugins(core)
	if err := svc.ConfigurePluginPermissions(manager.Catalog); err != nil {
		t.Fatal(err)
	}
	reg := deployment.WithPlugins(core, manager)
	core.RegisterDefinitions(deployment.PluginSettings(manager)...)
	adapter := wecom.Login{Plugin: wecom.New(core)}
	if err := svc.ConfigureManagedLoginProviders(map[string]identity.ManagedLoginProvider{"wecom": testLoginExchange{adapter}}); err != nil {
		t.Fatal(err)
	}
	auth, _ := transport.HandlerWithRegistration(app.System{}, core, reg, svc)
	if err := core.EnsureScope(ctx, core.Q, "tenant-a", governance.Target{Key: "workspace:0", Kind: "workspace"}); err != nil {
		t.Fatal(err)
	}
	set := func(k string, v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if k == "wecom.secret" {
			sealed, err := core.Seal("tenant-a", "workspace:0", k, string(raw))
			if err != nil {
				t.Fatal(err)
			}
			raw, err = json.Marshal(sealed)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := core.Q.GovSetValue(ctx, dbgen.GovSetValueParams{TenantID: "tenant-a", ScopeKey: "workspace:0", ConfigKey: k, ValueJson: raw}); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range wecomTestSettings() {
		set(k, v)
	}
	anonymous := iamClient{handler: auth}
	const prefix = "/api/auth/federation/"
	startBody := obj{"providerId": "managed:wecom", "purpose": "login"}
	checkStatus(t, anonymous.request(t, "POST", prefix+"start", obj{"providerId": "managed:wecom", "purpose": "link"}, false), 400)
	conn, err := adapter.DirectoryForTenant(ctx, pool, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	// A matching login name alone must not be sufficient.
	create := func(name string) int64 {
		return decodeData[gen.AccountRecord](t, root.invoke(t, "identity.account.create", obj{"username": name, "fullName": name, "email": "", "initialStatus": "active", "password": "TestOnly!2026Secure"}, true)).ID
	}
	employee := create("member.a")
	other := create("member.b")
	worker := loginIAM(t, handler, "member.a")
	start := func() (iamClient, obj) {
		t.Helper()
		response := anonymous.request(t, "POST", prefix+"start", startBody, false)
		checkStatus(t, response, 200)
		u, err := url.Parse(decodeBody[gen.FederationStartResult](t, response).AuthorizationURL)
		if err != nil || u.Query().Get("redirect_uri") != "https://mobile.example/login/wecom/callback" {
			t.Fatal("callback mismatch")
		}
		return iamClient{handler: anonymous.handler, cookie: response.Result().Cookies()[0]}, obj{"state": u.Query().Get("state"), "code": "verified-code"}
	}
	browser, payload := start()
	checkStatus(t, browser.request(t, "POST", prefix+"complete", payload, false), 401)
	// The trusted directory association alone enables sign-in. Neither a
	// per-member grant nor a workspace login setting is provisioned.
	if _, err := pool.Exec(ctx, `INSERT INTO identity_wecom_accounts(tenant_id,account_id,corp_key,wecom_userid,department_ids)
		VALUES ('tenant-a',$1,$2,'MEMBER.A','[]')`, employee, conn.CorpKey()); err != nil {
		t.Fatal(err)
	}
	browser, payload = start()
	set("wecom.agentId", "987654321")
	checkStatus(t, browser.request(t, "POST", prefix+"complete", payload, false), 401)
	set("wecom.agentId", wecomTestSettings()["wecom.agentId"])
	browser, payload = start()
	checkStatus(t, anonymous.request(t, "POST", prefix+"complete", payload, false), 400)
	otherBrowser, _ := start()
	checkStatus(t, otherBrowser.request(t, "POST", prefix+"complete", payload, false), 401)
	response := browser.request(t, "POST", prefix+"complete", payload, false)
	checkStatus(t, response, 200)
	profile := decodeBody[gen.FederationCompleteResult](t, response).Profile
	if profile == nil || profile.Account == nil || profile.Account.Username != "member.a" || profile.TenantID != "tenant-a" {
		t.Fatal("unexpected member session")
	}
	session := iamClient{handler: auth, cookie: response.Result().Cookies()[0], csrf: profile.CsrfToken}
	checkStatus(t, browser.request(t, "POST", prefix+"complete", payload, false), 401)
	checkStatus(t, session.request(t, "GET", "/api/auth/me", nil, false), 200)
	// A past successful login is not sufficient if the current enterprise
	// directory no longer links this member. The same UserID in another
	// enterprise must not authorize access.
	changeCorp := func(key string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE identity_wecom_accounts SET corp_key=$1 WHERE tenant_id='tenant-a' AND account_id=$2`, key, employee); err != nil {
			t.Fatal(err)
		}
	}
	changeCorp("other-enterprise")
	browser, payload = start()
	checkStatus(t, browser.request(t, "POST", prefix+"complete", payload, false), 401)
	changeCorp(conn.CorpKey())
	// Activating a factor requires a new challenge, never reusing the OAuth code.
	// The MFA device has its own address and the normal per-device request limit.
	anonymous.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.0.2.24:42000"
		auth.ServeHTTP(w, r)
	})
	enrollment := checkIAMInvocation(t, worker.invoke(t, "identity.mfa.enroll", obj{"password": "TestOnly!2026Secure"}, true))
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrollment["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	var counter int64
	if err = pool.QueryRow(ctx, `SELECT floor(extract(epoch FROM statement_timestamp()) / 30)::bigint`).Scan(&counter); err != nil {
		t.Fatal(err)
	}
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(counter))
	mac := hmac.New(sha1.New, secret)
	mac.Write(ts[:])
	sum := mac.Sum(nil)
	off := int(sum[len(sum)-1] & 15)
	code := fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1000000)
	codes := checkIAMInvocation(t, worker.invoke(t, "identity.mfa.activate", obj{"code": code}, true))
	browser, payload = start()
	challenge := browser.request(t, "POST", prefix+"complete", payload, false)
	checkStatus(t, challenge, 200)
	step := decodeBody[gen.FederationCompleteResult](t, challenge)
	if step.MfaState == nil || step.Profile != nil {
		t.Fatal("missing MFA challenge")
	}
	second := iamClient{handler: browser.handler, cookie: challenge.Result().Cookies()[0]}
	verify := obj{"state": *step.MfaState, "recoveryCode": codes["recoveryCodes"].([]any)[0]}
	checkStatus(t, browser.request(t, "POST", prefix+"second-factor", verify, false), 401)
	done := second.request(t, "POST", prefix+"second-factor", verify, false)
	checkStatus(t, done, 200)
	checkStatus(t, second.request(t, "POST", prefix+"second-factor", verify, false), 401)
	session.cookie = done.Result().Cookies()[0]
	checkStatus(t, session.request(t, "GET", "/api/auth/me", nil, false), 200)
	browser, payload = start()
	challenge = browser.request(t, "POST", prefix+"complete", payload, false)
	checkStatus(t, challenge, 200)
	step = decodeBody[gen.FederationCompleteResult](t, challenge)
	if step.MfaState == nil || step.Profile != nil {
		t.Fatal("missing second device challenge before reassignment")
	}
	second.cookie = challenge.Result().Cookies()[0]
	// The MFA request cannot follow the directory member to a new account.
	if _, err := pool.Exec(ctx, `UPDATE identity_wecom_accounts SET account_id=$1 WHERE tenant_id='tenant-a' AND account_id=$2`, other, employee); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, second.request(t, "POST", prefix+"second-factor", obj{"state": *step.MfaState, "recoveryCode": codes["recoveryCodes"].([]any)[1]}, false), 401)
	browser, payload = start()
	checkStatus(t, browser.request(t, "POST", prefix+"complete", payload, false), 401)
	if _, err := pool.Exec(ctx, `UPDATE identity_wecom_accounts SET account_id=$1 WHERE tenant_id='tenant-a' AND account_id=$2`, employee, other); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE iam_accounts SET status='inactive' WHERE tenant_id='tenant-a' AND id=$1`, employee); err != nil {
		t.Fatal(err)
	}
	browser, payload = start()
	checkStatus(t, browser.request(t, "POST", prefix+"complete", payload, false), 401)
}
