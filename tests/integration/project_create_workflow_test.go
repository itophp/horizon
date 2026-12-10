//go:build integration

package tests

import (
	"encoding/json"
	"slices"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestProjectCreateWorkflowValidatesCodeBeforePersisting(t *testing.T) {
	h := newProjectHarness(t)
	creator := h.account(t, "workflow-creator")
	seedTenantRole(t, h.pool, "tenant-a", "workflow-create-own", h.rootAccount.ID, creator.id, []*genidentity.PermissionGrant{
		{Permission: "project.create", Effect: "allow", Scope: "OWN"},
	})
	principal, err := h.iam.PrincipalForTask(t.Context(), "tenant-a", creator.id)
	if err != nil || !principal.Can("project.create") || principal.Can("orchestration.workflow.run") {
		t.Fatalf("unexpected workflow fixture authority: %v", err)
	}
	creator.ctx = identity.WithPrincipal(t.Context(), principal)
	invoke := func(call gateway.Request) *contracts.Result {
		t.Helper()
		result, err := h.gw.Invoke(creator.ctx, call)
		if err != nil || result == nil {
			t.Fatalf("invoke %s: %+v, %v", call.Name, result, err)
		}
		return result
	}
	start := func(call gateway.Request) *contracts.Result {
		t.Helper()
		result := invoke(call)
		if result.Status != contracts.StatusExecuting || result.InvocationID == "" || result.Data != nil {
			t.Fatalf("expected a persisted Workflow acceptance: %+v", result)
		}
		return result
	}
	tick := func() {
		t.Helper()
		if err := h.engine.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	projectRequest := func(key, code string) gateway.Request {
		return gateway.Request{Name: "project.create", Origin: contracts.OriginHumanUI, IdempotencyKey: key,
			Input: contracts.Input{"code": code, "name": "项目名称"}}
	}
	assertInvalidCode := func(result *contracts.Result) {
		t.Helper()
		if result.Status != contracts.StatusFailed || result.ErrorCode != "invalid" ||
			result.Issue == nil || result.Issue.Field != "code" || result.Issue.Reason != "projectCodeContainsHan" {
			t.Fatalf("expected a field-specific project code error: %+v", result)
		}
	}
	assertSteps := func(invocation string, expected ...string) {
		t.Helper()
		var steps []string
		if err := h.pool.QueryRow(t.Context(), `SELECT COALESCE(array_agg(capability ORDER BY id), ARRAY[]::text[])
			FROM cap_invocations WHERE tenant_id='tenant-a' AND causation_id=$1`, invocation).Scan(&steps); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(steps, expected) {
			t.Fatalf("workflow called %v, want %v", steps, expected)
		}
	}

	bad := projectRequest("project-create-han", "PRJ-中𠀀")
	failed := start(bad)
	tick()
	rejected := invoke(bad)
	assertInvalidCode(rejected)
	if rejected.InvocationID != failed.InvocationID || !rejected.Replayed {
		t.Fatalf("workflow failure was not replayed on the original invocation: %+v", rejected)
	}
	assertSteps(failed.InvocationID, "project.create.validateCode")
	var rows, events int
	if err := h.pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM projects WHERE tenant_id='tenant-a' AND code=$1),
		(SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND (invocation_id=$2 OR causation_id=$2))`,
		bad.Input["code"], failed.InvocationID).Scan(&rows, &events); err != nil || rows != 0 || events != 0 {
		t.Fatalf("rejected project had side effects: projects=%d, events=%d, error=%v", rows, events, err)
	}

	legacy := projectRequest("project-create-han-v1", "PRJ-旧")
	legacy.Version = "1.0.0"
	assertInvalidCode(invoke(legacy))
	private := projectRequest("project-create-private", "PRIVATE")
	private.Name, private.Version = "project.create.persist", "1.0.0"
	if _, err := h.gw.Invoke(creator.ctx, private); contracts.Code(err) != "forbidden" {
		t.Fatalf("project creator invoked the private write step directly: %v", err)
	}

	valid := projectRequest("project-create-valid", "PRJ-É-1")
	accepted := start(valid)
	running := start(valid)
	if running.InvocationID != accepted.InvocationID || !running.Replayed {
		t.Fatalf("pending project create was enqueued again: %+v", running)
	}
	var binding contracts.ExecutionBinding
	raw, err := dbgen.New(h.pool).ExecutionGetRecord(t.Context(), dbgen.ExecutionGetRecordParams{
		TenantID: "tenant-a", AccountID: creator.id, InvocationID: accepted.InvocationID,
	})
	if err != nil || json.Unmarshal(raw, &binding) != nil || !binding.Plan.OwnedWorkflow ||
		binding.Plan.CapabilityVersion != "2.0.0" || binding.Plan.ImplementationRef != "project-create@1.0.0" || binding.Plan.WorkflowHash == "" {
		t.Fatalf("project create did not pin its registered workflow: %+v %v", binding, err)
	}
	tick()
	completed := succeeded(t, invoke(valid), nil)
	if completed.InvocationID != accepted.InvocationID || !completed.Replayed || len(completed.EventIDs) != 1 {
		t.Fatalf("workflow did not return its original project result: %+v", completed)
	}
	assertSteps(completed.InvocationID, "project.create.validateCode", "project.create.persist")
	projectID := rowID(t, completed)
	var name, priority string
	var dueDate pgtype.Date
	var owner int64
	var members, businessEvents, completionEvents, runnerCalls int
	if err := h.pool.QueryRow(t.Context(), `SELECT p.name, p.priority, p.due_date, p.owner_id,
		(SELECT count(*) FROM project_members m WHERE m.tenant_id=p.tenant_id AND m.project_id=p.id AND m.account_id=p.owner_id),
		(SELECT count(*) FROM cap_outbox WHERE tenant_id=p.tenant_id AND event_type='project.created' AND causation_id=$1 AND aggregate_id=p.id::text),
		(SELECT count(*) FROM cap_outbox WHERE tenant_id=p.tenant_id AND event_type='project.creation.completed' AND invocation_id=$1 AND aggregate_id=p.id::text),
		(SELECT count(*) FROM cap_invocations WHERE tenant_id=p.tenant_id AND account_id=p.owner_id AND capability='orchestration.workflow.run')
		FROM projects p WHERE p.tenant_id='tenant-a' AND p.id=$2 AND p.code=$3`, completed.InvocationID, projectID, valid.Input["code"]).
		Scan(&name, &priority, &dueDate, &owner, &members, &businessEvents, &completionEvents, &runnerCalls); err != nil {
		t.Fatal(err)
	}
	if name != "项目名称" || priority != "normal" || dueDate.Valid || owner != creator.id || members != 1 ||
		businessEvents != 1 || completionEvents != 1 || runnerCalls != 0 {
		t.Fatalf("unexpected project or event lineage: name=%q priority=%q due=%v owner=%d members=%d writes=%d completions=%d runner calls=%d",
			name, priority, dueDate, owner, members, businessEvents, completionEvents, runnerCalls)
	}
}
