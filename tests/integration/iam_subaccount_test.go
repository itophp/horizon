//go:build integration

package tests

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"horizon/deployment"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestIAMSubaccountSignedInvocation(t *testing.T) {
	fixture, pool, root := iamFixture(t)
	const origin = "http://console.test"
	const password = "TestOnly!2026Secure"
	const name = "example.record.create"
	const ref = name + "@1.0.0"
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a", PublicURL: origin})
	handler := deploymentHandler(app.System{}, core, iam)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	account := checkIAMInvocation(t, admin.invoke(t, "identity.account.create", map[string]any{
		"username": "subaccount-owner", "fullName": "Subaccount owner", "initialStatus": "active", "password": password,
	}, true))
	parentID := int64(account["id"].(float64))
	role := checkIAMInvocation(t, admin.invoke(t, "identity.role.create", map[string]any{
		"name": "Subaccount API", "code": "subaccount-api", "status": "active", "description": "",
		"grants": []map[string]any{{"permission": name, "effect": "allow", "scope": "OWN"}},
	}, true))
	grant := checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.create", map[string]any{
		"accountId": parentID, "roleId": role["id"], "minutes": 120, "reason": "Subaccount API integration test",
	}, true))
	owner := loginTenantIAM(t, handler, "subaccount-owner", "tenant-a")
	assertNotOwned := func(response *httptest.ResponseRecorder) {
		t.Helper()
		checkStatus(t, response, http.StatusOK)
		result := decodeBody[contracts.Result](t, response)
		if result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" {
			t.Fatalf("ownership boundary returned %+v", result)
		}
	}
	create := func(mode string, refs []string) string {
		t.Helper()
		return checkIAMInvocation(t, owner.invoke(t, "identity.subaccount.create", map[string]any{
			"name": mode, "mode": mode, "capabilities": refs,
		}, true))["id"].(string)
	}
	inheritID := create("inherit", []string{})
	selectedID := create("selected", []string{ref})
	restrictedID := create("selected", []string{})
	register := func(parent string) (string, ed25519.PrivateKey) {
		t.Helper()
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.MarshalPKIXPublicKey(public)
		if err != nil {
			t.Fatal(err)
		}
		payload := map[string]any{"id": parent, "source": "integration test", "neverExpires": true,
			"publicKey": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), "password": password}
		key := checkIAMInvocation(t, owner.invoke(t, "identity.subaccount.key.register", payload, true))
		if key["expiresAt"] != nil {
			t.Fatal("permanent key has an expiration")
		}
		assertNotOwned(admin.invoke(t, "identity.subaccount.key.register", payload, true))
		return key["id"].(string), private
	}
	inheritKey, inheritSigner := register(inheritID)
	selectedKey, selectedSigner := register(selectedID)
	restrictedKey, restrictedSigner := register(restrictedID)
	other, err := identity.BootstrapWithTenantProvisioning(t.Context(), pool, "tenant-subaccount-b", "subaccount-other", password, deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	otherOwner := loginTenantIAM(t, fixture, other.Username, "tenant-subaccount-b")
	assertNotOwned(otherOwner.invoke(t, "identity.subaccount.key.revoke", map[string]any{
		"id": inheritID, "keyId": inheritKey,
	}, true))
	request := func(key, nonce string, signer ed25519.PrivateKey) *http.Request {
		target := origin + "/api/capabilities/signed/" + name
		body := []byte(`{"version":"1.0.0","idempotencyKey":"business-retry","input":{"title":"Signed example record"}}`)
		now := time.Now().Unix()
		digest := sha256.Sum256(body)
		contentDigest := "sha-256=:" + base64.StdEncoding.EncodeToString(digest[:]) + ":"
		params := fmt.Sprintf(`("@method" "@target-uri" "content-digest");created=%d;expires=%d;keyid="%s";nonce="%s";alg="ed25519"`, now, now+60, key, nonce)
		base := fmt.Sprintf("\"@method\": POST\n\"@target-uri\": %s\n\"content-digest\": %s\n\"@signature-params\": %s", target, contentDigest, params)
		r := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Content-Digest", contentDigest)
		r.Header.Set("X-Tenant-ID", "tenant-subaccount-b")
		r.Header.Set("Signature-Input", "sig1="+params)
		r.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(ed25519.Sign(signer, []byte(base)))+":")
		return r
	}
	call := func(r *http.Request, status int) contracts.Result {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		checkStatus(t, w, status)
		return decodeBody[contracts.Result](t, w)
	}
	first := call(request(inheritKey, "unique-inherit-nonce", inheritSigner), http.StatusOK)
	if first.Status != contracts.StatusSucceeded || first.Replayed {
		t.Fatalf("inherit invocation: %+v", first)
	}
	call(request(inheritKey, "unique-inherit-nonce", inheritSigner), http.StatusUnauthorized)
	retry := call(request(inheritKey, "unique-retry-nonce", inheritSigner), http.StatusOK)
	if !retry.Replayed || retry.InvocationID != first.InvocationID {
		t.Fatal("retry bypassed business idempotency")
	}
	left := request(inheritKey, "concurrent-same-nonce", inheritSigner)
	right := request(inheritKey, "concurrent-same-nonce", inheritSigner)
	right.Header = left.Header.Clone()
	statuses := make(chan int, 2)
	for _, signed := range []*http.Request{left, right} {
		go func() {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, signed)
			statuses <- w.Code
		}()
	}
	a, b := <-statuses, <-statuses
	if !(a == http.StatusOK && b == http.StatusUnauthorized || b == http.StatusOK && a == http.StatusUnauthorized) {
		t.Fatalf("concurrent signature replay returned %d and %d", a, b)
	}
	selected := call(request(selectedKey, "unique-selected-nonce", selectedSigner), http.StatusOK)
	if selected.Status != contracts.StatusSucceeded || selected.InvocationID == first.InvocationID {
		t.Fatal("selected subaccount did not have independent idempotency")
	}
	call(request(restrictedKey, "unique-restricted-nonce", restrictedSigner), http.StatusForbidden)
	call(request(inheritKey, "unique-inherit-fake", selectedSigner), http.StatusUnauthorized)
	var audited bool
	if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM iam_security_events
        WHERE tenant_id='tenant-a' AND account_id=$1 AND resource_id=$2 AND authority->>'keyId'=$3
          AND authority->>'origin'='api' AND outcome='allowed')`, parentID, inheritID, inheritKey).Scan(&audited); err != nil || !audited {
		t.Fatalf("missing account/key audit association: %v", err)
	}
	checkIAMInvocation(t, owner.invoke(t, "identity.subaccount.key.revoke", map[string]any{"id": inheritID, "keyId": inheritKey}, true))
	call(request(inheritKey, "unique-after-revoke", inheritSigner), http.StatusUnauthorized)
	checkIAMInvocation(t, owner.invoke(t, "identity.subaccount.setStatus", map[string]any{"id": selectedID, "status": "disabled"}, true))
	call(request(selectedKey, "unique-after-disable", selectedSigner), http.StatusUnauthorized)
	checkIAMInvocation(t, owner.invoke(t, "identity.subaccount.setStatus", map[string]any{"id": selectedID, "status": "active"}, true))
	call(request(selectedKey, "unique-after-enable", selectedSigner), http.StatusOK)
	checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.revoke", map[string]any{"id": grant["id"]}, true))
	call(request(selectedKey, "unique-after-permission-loss", selectedSigner), http.StatusForbidden)
}
