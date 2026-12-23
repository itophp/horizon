//go:build integration

package tests

import (
	"slices"
	"testing"

	"horizon/applications/approval/routing"
	identityapp "horizon/applications/identity"
	"horizon/deployment"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestApprovalRoutingDirectory(t *testing.T) {
	h := newProjectHarness(t)
	dept := createMembershipTestDepartment(t, h, h.root, "Engineering", "eng")
	applicant := h.account(t, "approval-applicant")
	first := h.account(t, "approval-team-one")
	second := h.account(t, "approval-team-two", "example.record.create", "example.record.list")
	outside := h.account(t, "approval-unassigned")
	for _, actor := range []projectActor{applicant, first, second} {
		h.ok(t, h.root, "identity.departmentMembership.add", map[string]any{"departmentId": dept.ID, "accountId": actor.id})
	}
	roleID := rowID(t, h.ok(t, h.root, "identity.role.create", map[string]any{
		"name": "Purchasing", "code": "purchasing", "description": "", "status": "active",
		"grants": []any{map[string]any{"permission": "identity.accounts.read", "effect": "allow", "scope": "ALL"}},
	}))
	grant := func(actor projectActor) string {
		t.Helper()
		input := map[string]any{"accountId": actor.id, "roleId": roleID, "minutes": 15, "reason": "Approval routing fixture"}
		return decodePayload[struct{ ID string }](t, h.ok(t, h.root, "identity.roleGrant.create", input).Data).ID
	}
	branches := []routing.Branch{{
		ID: "eng", When: routing.Condition{OrganizationID: dept.OrganizationID, DepartmentID: dept.ID},
		Nodes: []routing.Node{{Selector: "iam_role", Scope: "applicant_organization", RoleID: roleID, Mode: "any"}},
	}}
	directory := identityapp.ParticipantDirectory{DB: h.pool}
	expectMembers := func(want ...int64) {
		t.Helper()
		path, err := routing.Resolve(applicant.ctx, directory, dept.ID, branches)
		if len(want) == 0 {
			if issue := contracts.IssueOf(err); issue == nil || issue.Reason != "participantCount" {
				t.Fatalf("expected unresolved role, got %+v %v", path, err)
			}
			return
		}
		if err != nil || len(path.Nodes) != 1 || !slices.Equal(path.Nodes[0].AccountIDs, want) {
			t.Fatalf("want %v, got %+v %v", want, path, err)
		}
	}
	current := grant(first)
	grant(outside)
	// Keep the effective grant outside the IAM administration list's most
	// recent 100 records. A history-page lookup would lose the approver.
	if _, err := h.pool.Exec(t.Context(), `INSERT INTO iam_context_role_grants
		(tenant_id, principal_id, role_id, granted_by, reason, expires_at, revoked_at)
		SELECT tenant_id, principal_id, role_id, granted_by, reason, expires_at, now()
		FROM iam_context_role_grants CROSS JOIN generate_series(1,101) WHERE id=$1::uuid`, current); err != nil {
		t.Fatal(err)
	}
	ref := rowID(t, h.ok(t, second, "example.record.create", map[string]any{"title": "Approval routing contact"}))
	// Background principals have no interactive claim session. Seed the
	// verified binding and its scoped grant separately from base grants.
	var binding string
	if err := h.pool.QueryRow(t.Context(), `INSERT INTO iam_identity_bindings
		(tenant_id,principal_id,identity_type,identity_version,revocation_event,entity_id)
		SELECT tenant_id,principal_id,'com.horizon.example.supplier-contact','1.0.0','example.record.archived',$1
		FROM iam_active_account_subjects WHERE tenant_id='tenant-a' AND account_id=$2 RETURNING id::text`, ref, second.id).Scan(&binding); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(t.Context(), `INSERT INTO iam_context_role_grants
		(tenant_id,principal_id,identity_binding_id,role_id,granted_by,reason,expires_at)
		SELECT tenant_id,principal_id,id,$2,$3,'Scoped fixture',now()+interval '15 minutes'
		FROM iam_identity_bindings WHERE id=$1::uuid`, binding, roleID, h.root.id); err != nil {
		t.Fatal(err)
	}
	expectMembers(first.id) // A binding-specific grant does not extend the base directory.
	expired := grant(second)
	expectMembers(first.id, second.id)
	if _, err := h.pool.Exec(t.Context(), `UPDATE iam_context_role_grants
        SET created_at = now() - interval '15 minutes',expires_at = now() - interval '1 minute'
        WHERE id = $1::uuid`, expired); err != nil {
		t.Fatal(err)
	}
	expectMembers(first.id)
	h.ok(t, h.root, "identity.roleGrant.revoke", map[string]any{"id": current})
	expectMembers()

	other, err := identity.BootstrapWithTenantProvisioning(t.Context(), h.pool, "tenant-b", "other-approval-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := h.iam.PrincipalForTask(t.Context(), "tenant-b", other.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := projectActor{id: other.ID, ctx: identity.WithPrincipal(t.Context(), principal)}
	sameName := createMembershipTestDepartment(t, h, foreign, dept.Name, dept.Code)
	h.ok(t, foreign, "identity.departmentMembership.add", map[string]any{"accountId": other.ID, "departmentId": sameName.ID})
	for _, test := range []struct {
		actor      projectActor
		department int64
	}{{applicant, sameName.ID}, {foreign, dept.ID}, {outside, dept.ID}} {
		if _, err := routing.Resolve(test.actor.ctx, directory, test.department, branches); contracts.Code(err) != "forbidden" {
			t.Fatalf("out of scope assignment: %v", err)
		}
	}
	branches[0].Nodes = []routing.Node{{Selector: "account", Mode: "single", AccountID: first.id}}
	branches[0].CC = []routing.Copy{{Selector: "account", AccountID: other.ID}}
	if _, err := routing.Resolve(applicant.ctx, directory, dept.ID, branches); contracts.IssueOf(err) == nil || contracts.IssueOf(err).Field != "cc[0]" {
		t.Fatalf("foreign CC was not rejected: %v", err)
	}
	branches[0].CC = nil
	if _, err := routing.Resolve(applicant.ctx, directory, dept.ID, branches); err != nil {
		t.Fatal(err)
	}
	h.ok(t, h.root, "identity.departmentMembership.remove", map[string]any{"accountId": applicant.id, "departmentId": dept.ID})
	if _, err := routing.Resolve(applicant.ctx, directory, dept.ID, branches); contracts.Code(err) != "forbidden" {
		t.Fatalf("stale assignment: %v", err)
	}
}
