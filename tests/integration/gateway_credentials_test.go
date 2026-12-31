//go:build integration

package tests

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
)

func TestGatewayCredentialSession(t *testing.T) {
	handler, pool, root := iamFixture(t)
	h := projectHarnessForPool(t, pool, root)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	p, err := h.iam.Authenticate(t.Context(), admin.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	task := gateway.WithTaskReference(ctx, gateway.TaskReference{RunID: 101, AccountID: p.Account.ID, TenantID: p.TenantID, IdentityBindingID: p.IdentityBindingID})
	const password = "TestOnly!2026Secure"
	id := checkIAMInvocation(t, admin.invoke(t, "identity.account.create", map[string]any{"username": "gateway-freeze", "fullName": "Gateway freeze", "initialStatus": "active", "password": password}, true))["id"]
	target := loginTenantIAM(t, handler, "gateway-freeze", p.TenantID)
	req := gateway.Request{Name: "identity.login.freeze", Version: "1.0.0", Origin: contracts.OriginAgent, Input: contracts.Input{"accountId": id, "reason": "Verify session reauthentication"}, IdempotencyKey: "gateway-freeze"}
	req.Input["proof"] = "model-provided"
	if _, err := h.gw.Invoke(task, req); err == nil {
		t.Fatal("accepted proof in model input")
	}
	delete(req.Input, "proof")
	pending, err := h.gw.Invoke(task, req)
	if err != nil || pending.Status != contracts.StatusAwaitingApproval || pending.Data != nil {
		t.Fatalf("freeze form: %+v %v", pending, err)
	}
	store := approval.NewStore(pool)
	card, err := store.Get(ctx, p.TenantID, pending.ApprovalID)
	if err != nil {
		t.Fatal(err)
	}
	if fields, ok := h.gw.SecureApprovalFields(card, p); !ok || !slices.Equal(fields, []string{"password"}) {
		t.Fatalf("freeze controls %q", fields)
	}
	another := loginTenantIAM(t, handler, root.Username, p.TenantID)
	other, err := h.iam.Authenticate(t.Context(), another.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	if fields, ok := h.gw.SecureApprovalFields(card, other); !ok || len(fields) != 0 {
		t.Fatal("another session could read credential controls")
	}
	if _, err := h.gw.DecideWithSecureInput(identity.WithPrincipal(ctx, other), card.ID, true, "", map[string]string{"password": password}); err == nil {
		t.Fatal("another session could authorize a freeze")
	}
	if _, err := h.gw.DecideWithSecureInput(ctx, card.ID, true, "", map[string]string{"proof": "forged"}); err == nil {
		t.Fatal("allowed proof injection")
	}
	checkStatus(t, target.request(t, "GET", "/api/auth/me", nil, false), 200)
	done, err := h.gw.DecideWithSecureInput(ctx, card.ID, true, "", map[string]string{"password": password})
	if err != nil || done.Status != contracts.StatusSucceeded {
		t.Fatalf("freeze failed: %+v %v", done, err)
	}
	checkStatus(t, target.request(t, "GET", "/api/auth/me", nil, false), 401)
	proof := checkIAMInvocation(t, admin.invoke(t, "identity.login.reauthenticate", map[string]any{"accountId": id, "operation": "restore", "password": password}, true))["proof"]
	checkIAMInvocation(t, admin.invoke(t, "identity.login.restore", map[string]any{"accountId": id, "reason": "Verify same authority", "proof": proof}, true))
	restored := loginTenantIAM(t, handler, "gateway-freeze", p.TenantID)
	checkStatus(t, restored.request(t, "GET", "/api/auth/me", nil, false), 200)

	recipient, err := identity.Bootstrap(ctx, pool, "gateway-other", "gateway-recipient", password)
	if err != nil {
		t.Fatal(err)
	}
	req = gateway.Request{Name: "identity.membership.invite", Version: "1.0.0", Origin: contracts.OriginAgent, Input: contracts.Input{"username": recipient.Username}, IdempotencyKey: "gateway-invite"}
	pending, err = h.gw.Invoke(task, req)
	if err != nil || pending.Status != contracts.StatusAwaitingApproval || pending.Data != nil {
		t.Fatalf("invite delivery: %+v %v", pending, err)
	}
	card, err = store.Get(ctx, p.TenantID, pending.ApprovalID)
	if err != nil {
		t.Fatal(err)
	}
	if fields, ok := h.gw.SecureApprovalFields(card, p); !ok || !slices.Equal(fields, []string{"$receive"}) {
		t.Fatalf("invite controls %q", fields)
	}
	if _, err := h.gw.DecideWithSecureInput(ctx, card.ID, true, "", nil); err == nil {
		t.Fatal("generic decision unexpectedly returned a credential")
	}
	done, err = h.gw.DecideWithSecureInput(ctx, card.ID, true, "", map[string]string{})
	if err != nil || done.Status != contracts.StatusSucceeded {
		t.Fatalf("invite delivery failed: %v", err)
	}
	var delivery struct {
		Code string `json:"code"`
	}
	raw, err := json.Marshal(done.Data)
	if err != nil || json.Unmarshal(raw, &delivery) != nil || delivery.Code == "" {
		t.Fatal("original user did not receive invitation code")
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT string_agg(concat(i.input,i.result,a.arguments),'') FROM cap_invocations i LEFT JOIN cap_approvals a ON a.id=i.approval_id AND a.tenant_id=i.tenant_id WHERE i.tenant_id='tenant-a' AND i.capability IN ('identity.login.reauthenticate','identity.login.freeze','identity.login.restore','identity.membership.invite')`).Scan(&stored); err != nil || strings.Contains(stored, delivery.Code) || strings.Contains(stored, password) || strings.Contains(stored, proof.(string)) {
		t.Fatalf("credential persistence: %v", err)
	}
	replay, err := h.gw.Invoke(task, req)
	if err == nil && (!replay.Replayed || replay.Data != nil) {
		t.Fatal("replayed invitation exposed data or duplicated execution")
	}
	user := loginIAM(t, handler, recipient.Username)
	checkStatus(t, user.request(t, "POST", "/api/auth/invitation", map[string]any{"code": delivery.Code}, true), 204)
}
