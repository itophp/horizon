//go:build integration

package tests

import (
	"testing"

	genidentity "horizon/foundation/gen/identity"
)

// A business record remains a plugin-owned reference in this example. The two
// bindings deliberately belong to the SAME login/principal, unlike the supplier
// isolation fixture, which uses two people.
func TestIAMSamePersonBindingIndependence(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	const username = "binding-owner"
	account := checkIAMInvocation(t, admin.invoke(t, "identity.account.create", map[string]any{
		"username": username, "fullName": "Binding owner", "initialStatus": "active", "password": accountCompletionPassword,
	}, true))
	role := checkIAMInvocation(t, admin.invoke(t, "identity.role.create", map[string]any{
		"name": "Binding owner", "code": "binding-owner", "description": "", "status": "active",
		"grants": []map[string]any{
			{"permission": "example.record.create", "scope": "ALL", "effect": "allow"},
			{"permission": "example.record.get", "scope": "ALL", "effect": "allow"},
			{"permission": "example.record.archive", "scope": "ALL", "effect": "allow"},
		},
	}, true))
	grantRole := func(binding any) map[string]any {
		t.Helper()
		input := map[string]any{"accountId": account["id"], "roleId": role["id"], "minutes": 30, "reason": "Verify independent identity bindings"}
		if binding != nil {
			input["bindingId"] = binding
		}
		return checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.create", input, true))
	}
	baseGrant := grantRole(nil)
	owner := loginTenantIAM(t, handler, username, "tenant-a")
	newBinding := func(identityType, title string) (any, any) {
		t.Helper()
		reference := checkIAMInvocation(t, owner.invoke(t, "example.record.create", map[string]any{"title": title}, true))
		binding := checkIAMInvocation(t, owner.invoke(t, "identity.binding.claim", map[string]any{
			"identityType": identityType, "version": "1.0.0", "entityId": reference["id"],
		}, true))
		grantRole(binding["id"])
		return reference["id"], binding["id"]
	}
	employeeRecord, employeeID := newBinding("com.horizon.example.employee", "Employee reference")
	customerRecord, customerID := newBinding("com.horizon.example.customer-contact", "Customer contact reference")
	selectBinding := func(client iamClient, binding any) iamClient {
		t.Helper()
		selected := client.request(t, "POST", "/api/auth/identity", map[string]any{
			"identityBindingId": binding,
		}, true)
		checkStatus(t, selected, 200)
		profile := decodeBody[genidentity.SessionProfile](t, selected)
		if profile.Account == nil || profile.Account.ID != int64(account["id"].(float64)) || profile.IdentityBindingID == nil || *profile.IdentityBindingID != binding {
			t.Fatal("binding selection changed the person's account or binding")
		}
		client.csrf = profile.CsrfToken
		return client
	}
	employee := selectBinding(loginTenantIAM(t, handler, username, "tenant-a"), employeeID)
	customer := selectBinding(loginTenantIAM(t, handler, username, "tenant-a"), customerID)
	checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.revoke", baseGrant, true))
	// A member with two authorized bindings can choose either, or explicitly
	// enter the base identity without inheriting the bindings' permissions.
	choosing := loginIAM(t, handler, username)
	pending := choosing.request(t, "GET", "/api/auth/me", nil, false)
	checkStatus(t, pending, 200)
	if profile := decodeBody[genidentity.SessionProfile](t, pending); profile.Account != nil || len(profile.Permissions) != 0 {
		t.Fatal("login selected a binding without a choice")
	}
	options := choosing.request(t, "GET", "/api/auth/identities", nil, false)
	checkStatus(t, options, 200)
	if list := decodeBody[[]genidentity.SignInIdentity](t, options); len(list) != 3 || list[0].IdentityBindingID != nil {
		t.Fatal("base identity or authorized binding missing from the identity selector")
	}
	selectBase := func(client iamClient) {
		t.Helper()
		selected := client.request(t, "POST", "/api/auth/identity", map[string]any{}, true)
		checkStatus(t, selected, 200)
		base := decodeBody[genidentity.SessionProfile](t, selected)
		checkRolelessMember(t, &base, "tenant-a", username)
		client.csrf = base.CsrfToken
		checkStatus(t, client.invoke(t, "example.record.get", map[string]any{"id": customerRecord}, true), 403)
	}
	selectBase(choosing)
	baseGrant = grantRole(nil)
	var principals int
	if err := pool.QueryRow(t.Context(), `SELECT count(DISTINCT principal_id) FROM iam_identity_bindings
WHERE id IN ($1::uuid, $2::uuid)`, employeeID, customerID).Scan(&principals); err != nil || principals != 1 {
		t.Fatalf("fixture is not the same principal: %d %v", principals, err)
	}
	checkIAMInvocation(t, owner.invoke(t, "example.record.archive", map[string]any{"id": employeeRecord}, true))
	checkStatus(t, employee.request(t, "GET", "/api/auth/me", nil, false), 401)
	checkStatus(t, customer.request(t, "GET", "/api/auth/me", nil, false), 200)
	checkIAMInvocation(t, customer.invoke(t, "example.record.get", map[string]any{"id": customerRecord}, true))
	// Even an existing customer session cannot switch back to the invalid binding.
	checkStatus(t, customer.request(t, "POST", "/api/auth/identity", map[string]any{
		"identityBindingId": employeeID,
	}, true), 403)
	// A new login still has the valid customer identity, not just a cached session.
	fresh := selectBinding(loginTenantIAM(t, handler, username, "tenant-a"), customerID)
	checkIAMInvocation(t, fresh.invoke(t, "example.record.get", map[string]any{"id": customerRecord}, true))
	checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.revoke", baseGrant, true))
	single := loginTenantIAM(t, handler, username, "tenant-a")
	me := single.request(t, "GET", "/api/auth/me", nil, false)
	checkStatus(t, me, 200)
	if profile := decodeBody[genidentity.SessionProfile](t, me); profile.IdentityBindingID == nil || *profile.IdentityBindingID != customerID {
		t.Fatal("login lost the single authorized binding")
	}
	selectBase(single)
}
