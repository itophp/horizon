//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/memory"
	"horizon/internal/repository/dbgen"
)

func TestGroupMemoryUsesFormalReadAndWriteScopes(t *testing.T) {
	h := newProjectHarness(t)
	m := memory.New(h.pool)
	m.AttachIdentity(h.iam)
	h.gw = gateway.New(gateway.Options{Registry: registry.New(m.Entries()), Identity: h.iam, Pool: h.pool,
		Approvals: approval.NewStore(h.pool), Audit: audit.NewStore(h.pool), Events: eventhub.NewStore(h.pool)})
	// IAM roles carry ALL/OWN grants. Department membership is held by
	// the identity application, not by the account record.
	actor := h.account(t, "group-memory-user", "memory:read", "memory:write", "identity.departments.read", "identity.department.update", "identity.organizations.read", "identity.organization.update")
	departmentID := assignNotificationDepartment(t, h.pool, actor.id)
	var organizationID int64
	if err := h.pool.QueryRow(t.Context(), "SELECT organization_id FROM identity_departments WHERE tenant_id='tenant-a' AND id=$1", departmentID).Scan(&organizationID); err != nil {
		t.Fatal(err)
	}
	limited := h.account(t, "group-memory-limited", "memory:read", "memory:write", "identity.department.update")
	seedTenantRole(t, h.pool, "tenant-a", "group-read-own", h.rootAccount.ID, limited.id, []*genidentity.PermissionGrant{{Permission: "identity.departments.read", Effect: "allow", Scope: "OWN"}})
	lp, err := h.iam.PrincipalForTask(t.Context(), "tenant-a", limited.id)
	if err != nil {
		t.Fatal(err)
	}
	limited.ctx = identity.WithPrincipal(t.Context(), lp)
	if !lp.Can("identity.departments.read") || !lp.Can("identity.department.update") || !lp.Can("memory.group.create") {
		t.Fatal("missing limited grant")
	}
	var otherDept int64
	err = h.pool.QueryRow(context.Background(), `INSERT INTO identity_departments(tenant_id,organization_id,name,code,status) VALUES('tenant-a',$1,'Other','OTHER-MEM','active') RETURNING id`, organizationID).Scan(&otherDept)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.pool.Exec(context.Background(), `INSERT INTO memory_events (tenant_id,event_id,event_type,event_version,occurred_at,actor_id,actor_type,source_type,resource_type,resource_id) VALUES ('tenant-a','dept-source','identity.department.updated','1.0',now(),$1,'user','domain_event','department',$2)`, strconv.FormatInt(actor.id, 10), strconv.FormatInt(departmentID, 10))
	if err != nil {
		t.Fatal(err)
	}
	validTo := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond).Format(time.RFC3339Nano)
	own := map[string]any{"scopeType": "department", "scopeId": departmentID, "partition": "business", "memoryType": "note", "title": "Department", "summary": "Private group text", "sourceEventId": "dept-source", "validTo": validTo}
	created := h.ok(t, actor, "memory.group.create", own)
	id := rowID(t, created)
	tx, err := h.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = dbgen.New(tx).MemoryLockGroupDepartment(context.Background(), dbgen.MemoryLockGroupDepartmentParams{TenantID: "tenant-a", ScopeID: strconv.FormatInt(departmentID, 10), ReadAll: true, WriteAll: true, ActorID: actor.id}); err != nil {
		t.Fatal(err)
	}
	// Exercise the precise read/write intersection independently of the IAM
	// grant vocabulary. Broad write access cannot extend the read set.
	scoped := dbgen.MemoryLockGroupDepartmentParams{TenantID: "tenant-a", ScopeID: strconv.FormatInt(departmentID, 10), ReadDepts: []int64{departmentID}, WriteAll: true, ActorID: actor.id}
	if _, err := dbgen.New(tx).MemoryLockGroupDepartment(t.Context(), scoped); err != nil {
		t.Fatal(err)
	}
	scoped.ScopeID = strconv.FormatInt(otherDept, 10)
	if _, err := dbgen.New(tx).MemoryLockGroupDepartment(t.Context(), scoped); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("broader write bypassed narrow read: %v", err)
	}
	contender, err := h.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = contender.Exec(context.Background(), `SET LOCAL lock_timeout='200ms'`); err != nil {
		t.Fatal(err)
	}
	_, err = contender.Exec(context.Background(), `UPDATE identity_departments SET name='Concurrent' WHERE tenant_id='tenant-a' AND id=$1`, departmentID)
	var lockError *pgconn.PgError
	if !errors.As(err, &lockError) || lockError.Code != "55P03" {
		t.Fatalf("department mutation was not blocked: %v", err)
	}
	if err = contender.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	sources := h.ok(t, actor, "memory.group.sources", map[string]any{"scopeType": "department", "scopeId": departmentID, "id": id})
	if len(sources.Data.(map[string]any)["sources"].([]map[string]any)) != 1 {
		t.Fatal("authorized source missing")
	}
	if _, err := h.call(t, h.root, "memory.group.create", map[string]any{"scopeType": "department", "scopeId": otherDept, "partition": "business", "memoryType": "note", "title": "Wrong source", "summary": "", "sourceEventId": "dept-source"}); err == nil {
		t.Fatal("other department source accepted")
	}
	if _, err := h.call(t, limited, "memory.group.create", map[string]any{"scopeType": "department", "scopeId": otherDept, "partition": "business", "memoryType": "note", "title": "Denied", "summary": ""}); err == nil {
		t.Fatal("broader write scope bypassed narrower read scope")
	}
	if _, err := h.call(t, limited, "memory.group.get", map[string]any{"scopeType": "department", "scopeId": otherDept, "id": id}); err == nil {
		t.Fatal("out-of-scope department read succeeded")
	}
	groupMemory, err := h.call(t, actor, "memory.group.get", map[string]any{"scopeType": "department", "scopeId": departmentID, "id": id})
	if err != nil {
		t.Fatal(err)
	}
	if groupMemory.Data.(map[string]any)["validTo"] != validTo {
		t.Fatal("group validity not preserved")
	}
	temporaryActor := h.account(t, "group-memory-temporary", "memory:read")
	temporary, err := identity.Current(temporaryActor.ctx)
	if err != nil {
		t.Fatal(err)
	}
	temporary.TemporaryScopes["identity.departments.read"] = []identity.Scope{{TenantID: "tenant-a", DeptIDs: []int64{departmentID}}}
	if _, err := h.call(t, temporaryActor, "memory.group.get", map[string]any{"scopeType": "department", "scopeId": departmentID, "id": id}); err == nil {
		t.Fatal("temporary resource grant allowed group memory access")
	}
	h.ok(t, actor, "memory.group.correct", map[string]any{"scopeType": "department", "scopeId": departmentID, "id": id, "version": 1, "title": "Corrected", "summary": ""})
	if _, err := h.call(t, actor, "memory.group.correct", map[string]any{"scopeType": "department", "scopeId": departmentID, "id": id, "version": 1, "title": "Stale", "summary": ""}); err == nil {
		t.Fatal("stale correction succeeded")
	}
	h.ok(t, actor, "memory.group.archive", map[string]any{"scopeType": "department", "scopeId": departmentID, "id": id, "version": 2})
	archived := h.ok(t, actor, "memory.group.list", map[string]any{"scopeType": "department", "scopeId": departmentID, "status": "archived"})
	if len(archived.Data.(map[string]any)["items"].([]map[string]any)) != 1 {
		t.Fatal("group archived memory missing")
	}
	otherMemory := h.ok(t, h.root, "memory.group.create", map[string]any{"scopeType": "department", "scopeId": otherDept, "partition": "business", "memoryType": "note", "title": "Other", "summary": ""})
	h.ok(t, h.root, "memory.group.archive", map[string]any{"scopeType": "department", "scopeId": otherDept, "id": rowID(t, otherMemory), "version": 1})
	outside, err := h.call(t, limited, "memory.group.list", map[string]any{"scopeType": "department", "scopeId": otherDept, "status": "archived"})
	if err == nil && len(outside.Data.(map[string]any)["items"].([]map[string]any)) != 0 {
		t.Fatal("out-of-scope archived group memory exposed")
	}
	h.ok(t, actor, "memory.group.delete", map[string]any{"scopeType": "department", "scopeId": departmentID, "id": id, "version": 3})
	var copies int
	if err := h.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM memory_corrections WHERE tenant_id='tenant-a' AND memory_id=$1)+(SELECT count(*) FROM memory_sources WHERE tenant_id='tenant-a' AND memory_id=$1)`, id).Scan(&copies); err != nil || copies != 0 {
		t.Fatalf("correction copies remain: %d %v", copies, err)
	}
	org := h.ok(t, actor, "memory.group.create", map[string]any{"scopeType": "organization", "scopeId": organizationID, "partition": "knowledge", "memoryType": "policy", "title": "Organization", "summary": ""})
	if _, err := h.call(t, actor, "memory.group.get", map[string]any{"scopeType": "organization", "scopeId": organizationID, "id": rowID(t, org)}); err != nil {
		t.Fatal(err)
	}
	foreignAccount, err := identity.Bootstrap(context.Background(), h.pool, "tenant-b", "group-foreign-admin", "TestOnly!2026Secure")
	if err != nil {
		t.Fatal(err)
	}
	foreignPrincipal, err := h.iam.PrincipalForTask(context.Background(), "tenant-b", foreignAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := projectActor{name: "foreign", id: foreignAccount.ID, ctx: identity.WithPrincipal(context.Background(), foreignPrincipal)}
	if _, err := h.call(t, foreign, "memory.group.get", map[string]any{"scopeType": "organization", "scopeId": organizationID, "id": rowID(t, org)}); err == nil {
		t.Fatal("cross-tenant group read succeeded")
	}
}

// The browser can use a temporary departmental grant for directory queries.
// Memory must independently require a permanent grant for the same resource.
func TestGroupMemoryExcludesTemporaryResourceGrant(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	created := decodeData[genidentity.AccountRecord](t, admin.invoke(t, "identity.account.create", map[string]any{
		"username": "temporary-memory", "fullName": "Temporary memory", "password": "TestOnly!2026Secure", "initialStatus": "active",
	}, true))
	department := assignNotificationDepartment(t, pool, created.ID)
	row := checkIAMInvocation(t, admin.invoke(t, "memory.group.create", map[string]any{"scopeType": "department", "scopeId": department, "partition": "business", "memoryType": "note", "title": "Private note", "summary": "Private group text"}, true))
	seedTenantRole(t, pool, "tenant-a", "memory-reader", root.ID, created.ID, []*genidentity.PermissionGrant{
		{Permission: "memory.group.get", Effect: "allow", Scope: "ALL"},
	})
	reader := loginTenantIAM(t, handler, created.Username, "tenant-a")
	grants := []*genidentity.PermissionGrant{{Permission: "identity.departments.read", Effect: "allow", Scope: "ALL"}}
	request := reader.request(t, "POST", "/api/admin/temporary-access", &genidentity.RequestTemporaryAccessPayload{Grants: grants, Minutes: 60, Reason: "Temporary department access"}, true)
	checkStatus(t, request, http.StatusOK)
	id := decodeBody[genidentity.TemporaryAccessRecord](t, request).ID
	review := admin.request(t, "POST", fmt.Sprintf("/api/admin/temporary-access/%d/review", id), &genidentity.ReviewTemporaryAccessPayload{Decision: "approve", Minutes: 30, Grants: grants, Note: "Department access only"}, true)
	checkStatus(t, review, http.StatusOK)
	checkSucceeded(t, reader.invoke(t, "identity.departments.read", map[string]any{}, true))
	input := map[string]any{"scopeType": "department", "scopeId": department, "id": row["id"]}
	denied := reader.invoke(t, "memory.group.get", input, true)
	if denied.Code != http.StatusForbidden && (denied.Code != http.StatusOK || decodeBody[contracts.Result](t, denied).ErrorCode != "forbidden") {
		t.Fatalf("temporary department access used to read group memory (status %d)", denied.Code)
	}
	seedTenantRole(t, pool, "tenant-a", "memory-department", root.ID, created.ID, grants)
	checkSucceeded(t, reader.invoke(t, "memory.group.get", input, true))
}
