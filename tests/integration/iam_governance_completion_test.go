//go:build integration

package tests

import (
	"testing"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestIAMPolicyDiagnosticsAndSubjectApproval(t *testing.T) {
	handler, pool, root := iamFixture(t)
	author := loginTenantIAM(t, handler, root.Username, "tenant-a")
	reviewerID := createIAMGovernanceUser(t, author, "policy-governance-reviewer")
	grants := []*genidentity.PermissionGrant{{Permission: "access:manage", Effect: "allow", Scope: "ALL"}}
	for _, name := range expandPermissionGroups("access:manage") {
		grants = append(grants, &genidentity.PermissionGrant{Permission: name, Effect: "allow", Scope: "ALL"})
	}
	seedTenantRole(t, pool, "tenant-a", "policy-reviewer", root.ID, reviewerID, grants)

	rule := map[string]any{"action": "identity.roles.read", "resource": "role", "effect": "deny"}
	checked := checkIAMInvocation(t, author.invoke(t, "identity.policy.check", map[string]any{"rules": []any{rule, rule}}, true))
	issue := checked["issues"].([]any)[0].(map[string]any)
	if issue["rule"] != float64(2) || issue["code"] != "conflict" {
		t.Fatalf("duplicate rule did not identify the conflicting row: %v", issue)
	}
	draft := checkIAMInvocation(t, author.invoke(t, "identity.policy.draft", map[string]any{
		"baseVersion": 0, "reason": "Deny a registered role action", "rules": []any{rule},
	}, true))
	contexts := checkIAMInvocation(t, author.invoke(t, "identity.policy.searchContexts", map[string]any{"keyword": "policy-governance-reviewer"}, true))
	items := contexts["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["accountId"] != float64(reviewerID) || items[0].(map[string]any)["username"] != "policy-governance-reviewer" {
		t.Fatalf("eligible context is missing: %v", contexts)
	}
	foreign, err := identity.Bootstrap(t.Context(), pool, "policy-foreign", "policy-other-tenant-admin", accountCompletionPassword)
	if err != nil {
		t.Fatal(err)
	}
	contexts = checkIAMInvocation(t, author.invoke(t, "identity.policy.searchContexts", map[string]any{"keyword": foreign.Username}, true))
	if len(contexts["items"].([]any)) != 0 {
		t.Fatalf("search exposed another tenant: %v", contexts)
	}
	input := map[string]any{"id": draft["id"], "accountId": root.ID, "action": "identity.roles.read", "resource": "role"}
	result := checkIAMInvocation(t, author.invoke(t, "identity.policy.simulate", input, true))
	if result["currentAllowed"] != true || result["proposedReason"] != "policy_deny" || result["proposedConstraints"] == nil {
		t.Fatalf("simulation did not use the registered action: %v", result)
	}
	input["permission"] = "access:manage"
	if result := decodeBody[contracts.Result](t, author.invoke(t, "identity.policy.simulate", input, true)); result.ErrorCode != "invalid" {
		t.Fatalf("simulation accepted a mismatched permission: %+v", result)
	}
	delete(input, "permission")
	input["accountId"] = foreign.ID
	checkStatus(t, author.invoke(t, "identity.policy.simulate", input, true), 403)

	// A second login placed under the author Principal still has its own account ID.
	if _, err := pool.Exec(t.Context(), `UPDATE iam_login_accounts reviewer SET principal_id = author.principal_id
FROM iam_login_accounts author WHERE reviewer.username = 'policy-governance-reviewer' AND author.username = $1`, root.Username); err != nil {
		t.Fatal(err)
	}
	seedTenantRole(t, pool, "tenant-a", "associated-policy-reviewer", root.ID, reviewerID, grants)
	reviewer := loginTenantIAM(t, handler, "policy-governance-reviewer", "tenant-a")
	meta := checkIAMInvocation(t, reviewer.invoke(t, "identity.policy.preview", draft, true))
	if meta["authoredByMe"] != true || meta["createdAt"] == "" || meta["authorName"] == "" {
		t.Fatalf("policy preview lost the author Principal: %v", meta)
	}
	rejected := decodeBody[contracts.Result](t, reviewer.invoke(t, "identity.policy.publish", draft, true))
	if rejected.ErrorCode != "conflict" {
		t.Fatalf("same Principal was allowed to publish: %+v", rejected)
	}
}

func TestIAMAccessReviewRevokesBindingGrantWithoutFallingBackToBaseRole(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	const username = "binding-review-member"
	accountID := createIAMGovernanceUser(t, admin, username)
	seedTenantRole(t, pool, "tenant-a", "binding-review-base", root.ID, accountID, []*genidentity.PermissionGrant{
		{Permission: "example.record.create", Effect: "allow", Scope: "ALL"},
		{Permission: "example.record.get", Effect: "allow", Scope: "ALL"},
	})
	base := loginTenantIAM(t, handler, username, "tenant-a")
	record := checkIAMInvocation(t, base.invoke(t, "example.record.create", map[string]any{"title": "Reviewed binding"}, true))
	binding := checkIAMInvocation(t, base.invoke(t, "identity.binding.claim", map[string]any{
		"identityType": "com.horizon.example.employee", "version": "1.0.0", "entityId": record["id"],
	}, true))

	grantBindingRole := func(roleID any) any {
		t.Helper()
		return checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.create", map[string]any{
			"accountId": accountID, "roleId": roleID, "bindingId": binding["id"],
			"minutes": 30, "reason": "Verify binding-specific access review",
		}, true))["id"]
	}
	createRole := func(code, name, permission string) any {
		t.Helper()
		return checkIAMInvocation(t, admin.invoke(t, "identity.role.create", map[string]any{
			"name": name, "code": code, "description": "", "status": "active",
			"grants": []map[string]any{{"permission": permission, "effect": "allow", "scope": "ALL"}},
		}, true))["id"]
	}
	const reviewedRoleName = "Reviewed record access"
	readRole := createRole("binding-reviewed-read", reviewedRoleName, "example.record.get")
	listRole := createRole("binding-kept-list", "Retained list access", "example.record.list")
	originalGrant := grantBindingRole(readRole)
	listGrant := grantBindingRole(listRole)

	bound := loginTenantIAM(t, handler, username, "tenant-a")
	selected := bound.request(t, "POST", "/api/auth/identity", map[string]any{"identityBindingId": binding["id"]}, true)
	checkStatus(t, selected, 200)
	bound.csrf = decodeBody[genidentity.SessionProfile](t, selected).CsrfToken
	input := map[string]any{"id": record["id"]}
	checkIAMInvocation(t, bound.invoke(t, "example.record.get", input, true))

	reviewID := func(target any) any {
		t.Helper()
		checkIAMInvocation(t, admin.invoke(t, "identity.review.start", map[string]any{}, true))
		queue := checkIAMInvocation(t, admin.invoke(t, "identity.review.list", map[string]any{"status": "pending"}, true))
		for _, raw := range queue["items"].([]any) {
			item := raw.(map[string]any)
			if item["kind"] == "context_role" && item["targetId"] == target {
				if item["principalName"] != username || item["roleName"] != reviewedRoleName {
					t.Fatalf("review omitted the principal or role name: %v", item)
				}
				return item["id"]
			}
		}
		t.Fatalf("no pending review of role assignment %v", target)
		return nil
	}
	decide := func(id any, expected string) {
		t.Helper()
		result := checkIAMInvocation(t, admin.invoke(t, "identity.review.decide", map[string]any{
			"id": id, "decision": "revoke", "reason": "Revoke reviewed contextual access",
		}, true))
		if result["status"] != expected {
			t.Fatalf("review status %v, want %s", result, expected)
		}
	}

	stale := reviewID(originalGrant)
	checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.revoke", map[string]any{"id": originalGrant}, true))
	replacement := grantBindingRole(readRole)
	decide(stale, "superseded")
	checkIAMInvocation(t, bound.invoke(t, "example.record.get", input, true))
	decide(reviewID(replacement), "revoked")
	checkStatus(t, bound.invoke(t, "example.record.get", input, true), 403)
	checkIAMInvocation(t, bound.invoke(t, "example.record.list", map[string]any{}, true))
	checkIAMInvocation(t, base.invoke(t, "example.record.get", input, true))
	checkIAMInvocation(t, admin.invoke(t, "identity.roleGrant.revoke", map[string]any{"id": listGrant}, true))
	checkStatus(t, bound.request(t, "GET", "/api/auth/me", nil, false), 403)
	checkStatus(t, base.request(t, "POST", "/api/auth/identity", map[string]any{"identityBindingId": binding["id"]}, true), 403)
	checkIAMInvocation(t, base.invoke(t, "example.record.get", input, true))
}
