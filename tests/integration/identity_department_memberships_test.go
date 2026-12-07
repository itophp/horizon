//go:build integration

package tests

import (
	"slices"
	"testing"

	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func createMembershipTestDepartment(t *testing.T, h *projectHarness, actor projectActor, name, code string) genidentity.DepartmentRecord {
	t.Helper()
	return decodePayload[genidentity.DepartmentRecord](t, h.ok(t, actor, "identity.department.create", map[string]any{
		"name": name, "code": code, "parentId": 0, "manager": "", "description": "", "status": "active",
	}).Data)
}

func TestIdentityDepartmentMemberships(t *testing.T) {
	const add = "identity.departmentMembership.add"
	const remove = "identity.departmentMembership.remove"
	h := newProjectHarness(t)
	member := h.account(t, "department-member")
	addOnly := h.account(t, "department-assignment-manager", add)
	reader := h.account(t, "department-directory-reader", "identity.departments.read")
	accountReader := h.account(t, "department-assignment-account-reader", "identity.accounts.admin.read", "identity.accounts.read")
	first := createMembershipTestDepartment(t, h, h.root, "Operations", "operations")
	second := createMembershipTestDepartment(t, h, h.root, "Engineering", "engineering")

	firstAssignment := map[string]any{"accountId": member.id, "departmentId": first.ID}
	secondAssignment := map[string]any{"accountId": member.id, "departmentId": second.ID}
	assertDenied := func(actor projectActor, capability string, input map[string]any, code string) {
		t.Helper()
		result, err := h.call(t, actor, capability, input)
		rejected(t, result, err, code)
	}
	assertDenied(reader, add, firstAssignment, "forbidden")
	seedTenantRole(t, h.pool, "tenant-a", "assignment-own", h.root.id, member.id, []*genidentity.PermissionGrant{
		{Permission: add, Effect: "allow", Scope: "OWN"},
		{Permission: remove, Effect: "allow", Scope: "OWN"},
	})
	memberPrincipal, err := h.iam.PrincipalForTask(t.Context(), "tenant-a", member.id)
	if err != nil {
		t.Fatal(err)
	}
	member.ctx = identity.WithPrincipal(t.Context(), memberPrincipal)
	assertDenied(member, add, firstAssignment, "forbidden")

	foreignAccount, err := identity.BootstrapWithTenantProvisioning(t.Context(), h.pool, "tenant-b", "other-department-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	foreignPrincipal, err := h.iam.PrincipalForTask(t.Context(), "tenant-b", foreignAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreignActor := projectActor{id: foreignAccount.ID, ctx: identity.WithPrincipal(t.Context(), foreignPrincipal)}
	foreign := createMembershipTestDepartment(t, h, foreignActor, "Foreign team", "foreign")
	for _, capability := range []string{add, remove} {
		assertDenied(h.root, capability, map[string]any{"accountId": foreignAccount.ID, "departmentId": first.ID}, "not_found")
		assertDenied(h.root, capability, map[string]any{"accountId": member.id, "departmentId": foreign.ID}, "not_found")
	}

	const firstAssignmentKey = "integration-first-department-assignment"
	result, err := h.callWith(t, addOnly, add, firstAssignment, firstAssignmentKey, contracts.OriginHumanUI)
	firstResult := succeeded(t, result, err)
	result, err = h.callWith(t, addOnly, add, firstAssignment, firstAssignmentKey, contracts.OriginHumanUI)
	replay := succeeded(t, result, err)
	if !replay.Replayed || replay.InvocationID != firstResult.InvocationID || !slices.Equal(replay.EventIDs, firstResult.EventIDs) {
		t.Fatalf("repeated invocation returned a new result: first=%+v replay=%+v", firstResult, replay)
	}
	h.ok(t, addOnly, add, firstAssignment)
	h.ok(t, h.root, add, secondAssignment)
	assertDenied(addOnly, remove, firstAssignment, "forbidden")
	assertDenied(member, remove, firstAssignment, "forbidden")

	type membership struct {
		DepartmentID int64  `json:"departmentId"`
		Name         string `json:"departmentName"`
	}
	type accountRow struct {
		ID          int64        `json:"id"`
		Memberships []membership `json:"memberships"`
	}
	assertMemberships := func(rows []accountRow, want ...int64) {
		t.Helper()
		index := slices.IndexFunc(rows, func(row accountRow) bool { return row.ID == member.id })
		if index < 0 {
			t.Fatalf("account %d missing from directory", member.id)
		}
		got := make([]int64, 0, len(rows[index].Memberships))
		for _, membership := range rows[index].Memberships {
			got = append(got, membership.DepartmentID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("account %d departments = %v, want %v", member.id, got, want)
		}
	}
	accountDirectory := func(actor projectActor) []accountRow {
		t.Helper()
		return decodePayload[struct {
			Items []accountRow `json:"items"`
		}](t, h.ok(t, actor, "identity.accounts.admin.read", nil).Data).Items
	}
	departmentDirectory := func(actor projectActor) []accountRow {
		t.Helper()
		return decodePayload[struct {
			Accounts []accountRow `json:"accounts"`
		}](t, h.ok(t, actor, "identity.departments.read", nil).Data).Accounts
	}
	accountRows := accountDirectory(h.root)
	assertMemberships(accountRows, first.ID, second.ID)
	memberIndex := slices.IndexFunc(accountRows, func(row accountRow) bool { return row.ID == member.id })
	for _, membership := range accountRows[memberIndex].Memberships {
		if membership.DepartmentID == first.ID && membership.Name != first.Name {
			t.Fatalf("account directory department name = %q, want %q", membership.Name, first.Name)
		}
	}
	assertMemberships(departmentDirectory(h.root), first.ID, second.ID)
	assertMemberships(accountDirectory(accountReader))
	if rows := departmentDirectory(reader); len(rows) != 0 {
		t.Fatalf("department-only reader received account data: %+v", rows)
	}

	h.ok(t, h.root, remove, firstAssignment)
	h.ok(t, h.root, remove, firstAssignment)
	assertMemberships(accountDirectory(h.root), second.ID)
	assertMemberships(departmentDirectory(h.root), second.ID)

	var added, removed, unchangedAdd, unchangedRemove int
	if err := h.pool.QueryRow(t.Context(), `
		SELECT count(*) FILTER (WHERE event_type = 'identity.departmentMembership.added'),
		       count(*) FILTER (WHERE event_type = 'identity.departmentMembership.removed'),
		       count(*) FILTER (WHERE event_type = 'identity.departmentMembership.unchanged' AND payload->>'operation' = 'add'),
		       count(*) FILTER (WHERE event_type = 'identity.departmentMembership.unchanged' AND payload->>'operation' = 'remove')
		FROM cap_outbox
		WHERE tenant_id = 'tenant-a' AND (payload->>'accountId')::bigint = $1`, member.id).Scan(&added, &removed, &unchangedAdd, &unchangedRemove); err != nil {
		t.Fatal(err)
	}
	if added != 2 || removed != 1 || unchangedAdd != 1 || unchangedRemove != 1 {
		t.Fatalf("membership outbox events added=%d removed=%d unchanged add=%d unchanged remove=%d, want 2, 1, 1, 1", added, removed, unchangedAdd, unchangedRemove)
	}
}
