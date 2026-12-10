//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/executionplan"
	"horizon/foundation/kernel/plugin"
	workflow "horizon/foundation/kernel/workflow"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	ownedWorkflowTenant       = "tenant-a"
	ownedWorkflowVersion      = "1.0.0"
	ownedWorkflowCapability   = "test.workflow.publish"
	ownedWorkflowReviewed     = "test.workflow.reviewAndPublish"
	ownedWorkflowPrivateStep  = "test.workflow.writeRecord"
	ownedWorkflowPublicStep   = "test.workflow.approveRecord"
	ownedWorkflowSuccessEvent = "test.workflow.published"
	ownedWorkflowStepEvent    = "test.workflow.recordWritten"
	ownedWorkflowEntity       = "workflow_test_record"
	ownedWorkflowPolicy       = "workflowtest:execute"
)

// ownedWorkflowRegistration is a minimal framework-only contribution. The
// outer capabilities have contracts and a fixed Workflow executor. The leaves
// are ordinary transactional capabilities invoked by the Workflow.
func ownedWorkflowRegistration() app.Registration {
	input := contracts.Object(map[string]*contracts.Schema{
		"id": {Type: "integer"}, "label": {Type: "string"},
	}, "id", "label")
	output := contracts.Object(map[string]*contracts.Schema{
		"id": {Type: "integer"}, "state": {Type: "string"},
	}, "id", "state")
	write := func(name, ref string) contracts.Definition {
		return contracts.Definition{
			Name: name, Version: ownedWorkflowVersion, Title: name, Domain: "workflowtest", Entity: ownedWorkflowEntity,
			Layer: contracts.LayerAtomic, Permission: ownedWorkflowPolicy, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
			Executor: ref, Input: input, Output: output,
			Idempotency: contracts.Idempotency{Required: true, Scope: "tenant+operation+key"},
		}
	}
	stepExecutor := func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
		var args struct {
			ID    int64
			Label string
		}
		if err := contracts.Bind(in, &args); err != nil {
			return contracts.Output{}, err
		}
		if args.Label == "reject" {
			return contracts.Output{}, contracts.Invalid("recordRejected", "input.label", "")
		}
		p, err := identity.Current(ctx)
		if err != nil {
			return contracts.Output{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE workflow_test_records SET writes=writes+1 WHERE tenant_id=$1 AND id=$2`, p.TenantID, args.ID)
		if err != nil {
			return contracts.Output{}, err
		}
		if tag.RowsAffected() != 1 {
			return contracts.Output{}, contracts.Problem("not_found")
		}
		return contracts.Output{
			Data: map[string]any{"id": args.ID, "state": "published"},
			Events: []contracts.Event{{Type: ownedWorkflowStepEvent, AggregateType: ownedWorkflowEntity,
				AggregateID: strconv.FormatInt(args.ID, 10), Payload: map[string]any{"state": "published"}}},
		}, nil
	}
	owner := func(name, ref string) contracts.Definition {
		d := write(name, "workflow:"+ref+"@"+ownedWorkflowVersion)
		d.Layer = contracts.LayerOrchestration
		d.ResourceAttributeID = "id"
		d.SuccessEvents = []string{ownedWorkflowSuccessEvent}
		return d
	}
	flow := func(name, step string) workflow.Definition {
		return workflow.Definition{
			Name: name, Version: ownedWorkflowVersion, Input: input,
			Steps: []workflow.Step{{ID: "write", Capability: step, Version: ownedWorkflowVersion,
				Input: map[string]workflow.Mapping{"id": {From: "input", Field: "id"}, "label": {From: "input", Field: "label"}}}},
			Result: map[string]workflow.Mapping{"id": {From: "write", Field: "id"}, "state": {From: "write", Field: "state"}},
			SuccessEvents: []workflow.SuccessEvent{{Type: ownedWorkflowSuccessEvent, AggregateType: ownedWorkflowEntity,
				AggregateID: workflow.Mapping{From: "write", Field: "id"},
				Payload:     map[string]workflow.Mapping{"state": {From: "write", Field: "state"}}}},
		}
	}
	primary := owner(ownedWorkflowCapability, "workflow-test-publish")
	reviewed := owner(ownedWorkflowReviewed, "workflow-test-reviewed")
	private := write(ownedWorkflowPrivateStep, "go:workflowTest.write")
	private.Permission = ""
	private.ResourceAttributeID = "id"
	private.Tags = []string{"internal-only", "parent:" + primary.Key()}
	private.AllowedOrigins = []contracts.Origin{contracts.OriginCapability}
	private.SuccessEvents = []string{ownedWorkflowStepEvent}
	public := write(ownedWorkflowPublicStep, "go:workflowTest.approve")
	public.Risk, public.Approval = contracts.RiskHigh, contracts.ApprovalConfirm
	public.SuccessEvents = []string{ownedWorkflowStepEvent}
	return app.Registration{
		Entries: []registry.Entry{
			{Definition: primary}, {Definition: reviewed},
			{Definition: private, Handler: contracts.Handler{ExecuteTx: stepExecutor}},
			{Definition: public, Handler: contracts.Handler{ExecuteTx: stepExecutor}},
		},
		Workflows: []workflow.Definition{
			flow("workflow-test-publish", private.Name), flow("workflow-test-reviewed", public.Name),
		},
	}
}

type ownedWorkflowFixture struct {
	pool      *pgxpool.Pool
	queries   *dbgen.Queries
	iam       *identity.Service
	gateway   *gateway.Gateway
	registry  *registry.Registry
	core      *governance.Core
	flows     []workflow.Definition
	engine    *workflow.Engine
	admin     context.Context
	grantor   int64
	publisher int64
}

func setupOwnedWorkflow(t *testing.T) *ownedWorkflowFixture {
	t.Helper()
	ctx := t.Context()
	_, pool, root := iamFixture(t)
	if _, err := pool.Exec(ctx, `CREATE TABLE workflow_test_records (
		tenant_id text NOT NULL, id bigint NOT NULL, state text NOT NULL, writes integer NOT NULL DEFAULT 0,
		owner_account_id bigint NOT NULL DEFAULT 0,
		PRIMARY KEY (tenant_id,id));
		INSERT INTO workflow_test_records(tenant_id,id,state) VALUES
		('tenant-a',1,'open'),('tenant-a',2,'open'),('tenant-a',3,'open'),('tenant-a',4,'open'),('tenant-a',5,'open'),('tenant-a',6,'open')`); err != nil {
		t.Fatal(err)
	}
	iam := pluginIAM(t, pool, plugin.Permission{
		Code: ownedWorkflowPolicy, Module: "workflowtest", Function: "workflowtest", Action: "execute", ScopeConfigurable: true,
	})
	if err := iam.RegisterResourceAttributeProvider(ownedWorkflowEntity,
		func(ctx context.Context, _ *dbgen.Queries, tenant string, id int64) (identity.ResourceAttributes, error) {
			var state string
			var owner int64
			err := pool.QueryRow(ctx, `SELECT state, owner_account_id FROM workflow_test_records WHERE tenant_id=$1 AND id=$2`,
				tenant, id).Scan(&state, &owner)
			return identity.ResourceAttributes{
				Values:     map[string]string{"state": state},
				Access:     &identity.ResourceAccess{OwnerAccountID: owner},
				ObservedAt: time.Now(),
			}, err
		}); err != nil {
		t.Fatal(err)
	}
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	registration := ownedWorkflowRegistration()
	flows := registration.WorkflowDefinitions()
	engine := workflow.New(core, flows)
	modules := app.CapabilityModules{Core: core, Orchestration: engine, Registration: registration}
	catalog := registry.New(modules.Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(catalog)
	dispatch := gateway.New(gateway.Options{Registry: catalog, Identity: iam, Pool: pool,
		Approvals: approval.NewStore(pool), Audit: audit.NewStore(pool)})
	if err := engine.Attach(dispatch, catalog); err != nil {
		t.Fatal(err)
	}
	f := &ownedWorkflowFixture{
		pool: pool, queries: dbgen.New(pool), iam: iam, gateway: dispatch, registry: catalog,
		core: core, flows: flows, engine: engine, grantor: root.ID,
	}
	f.admin = f.actor(t, root.ID)
	f.publisher = f.account(t, "workflow-publisher")
	f.grant(t, f.publisher, "OWN", ownedWorkflowCapability)
	if _, err := pool.Exec(ctx, `UPDATE workflow_test_records SET owner_account_id=$1 WHERE tenant_id=$2 AND id IN (1,3,6)`,
		f.publisher, ownedWorkflowTenant); err != nil {
		t.Fatal(err)
	}
	version, err := f.queries.IAMPolicyDraft(ctx, dbgen.IAMPolicyDraftParams{
		TenantID: ownedWorkflowTenant, AuthorID: root.ID, Reason: "Workflow test resource boundary",
		Rules: []byte(`[{"action":"test.workflow.publish","resource":"workflow_test_record","effect":"require_attribute","attribute":"resource.state","equals":"open"}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.queries.IAMPolicyAdvance(ctx, dbgen.IAMPolicyAdvanceParams{TenantID: ownedWorkflowTenant, VersionID: version}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *ownedWorkflowFixture) account(t *testing.T, username string) int64 {
	t.Helper()
	id, err := f.queries.IAMCreateAccount(t.Context(), dbgen.IAMCreateAccountParams{
		TenantID: ownedWorkflowTenant, Username: username, Status: "active", PasswordHash: "unusable",
	})
	if err != nil {
		t.Fatal(err)
	}
	seedTenantRole(t, f.pool, ownedWorkflowTenant, ownedWorkflowRoleCode(id), f.grantor, id, []*genidentity.PermissionGrant{})
	return id
}

func ownedWorkflowRoleCode(account int64) string {
	return "workflow-test-" + strconv.FormatInt(account, 10)
}

func (f *ownedWorkflowFixture) grant(t *testing.T, id int64, scope string, names ...string) {
	t.Helper()
	grants := make([]genidentity.PermissionGrant, 0, len(names))
	for _, name := range names {
		grants = append(grants, genidentity.PermissionGrant{Permission: name, Effect: "allow", Scope: scope})
	}
	raw, err := json.Marshal(grants)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := f.pool.Exec(t.Context(), `UPDATE iam_roles SET grants=$1::jsonb WHERE tenant_id=$2 AND code=$3`,
		raw, ownedWorkflowTenant, ownedWorkflowRoleCode(id))
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("update workflow test grants: %s %v", tag, err)
	}
}

func (f *ownedWorkflowFixture) actor(t *testing.T, id int64) context.Context {
	t.Helper()
	p, err := f.iam.PrincipalForTask(t.Context(), ownedWorkflowTenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return identity.WithPrincipal(t.Context(), p)
}

func (f *ownedWorkflowFixture) start(t *testing.T, ctx context.Context, call gateway.Request) *contracts.Result {
	t.Helper()
	result, err := f.gateway.Invoke(ctx, call)
	if err != nil || result.Status != contracts.StatusExecuting || result.InvocationID == "" || result.Data != nil {
		t.Fatalf("expected durable workflow receipt: %+v %v", result, err)
	}
	return result
}

func (f *ownedWorkflowFixture) runID(t *testing.T, account int64, invocation string) int64 {
	t.Helper()
	id, err := f.queries.ExecutionRunForInvocation(t.Context(), dbgen.ExecutionRunForInvocationParams{
		TenantID: ownedWorkflowTenant, AccountID: account, InvocationID: invocation,
	})
	if err != nil || !id.Valid {
		t.Fatalf("pinned run missing for %s: %+v %v", invocation, id, err)
	}
	return id.Int64
}

func (f *ownedWorkflowFixture) tick(t *testing.T) {
	t.Helper()
	if err := f.engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (f *ownedWorkflowFixture) writes(t *testing.T, id, expected int) {
	t.Helper()
	var writes int
	err := f.pool.QueryRow(t.Context(), `SELECT writes FROM workflow_test_records WHERE tenant_id=$1 AND id=$2`, ownedWorkflowTenant, id).Scan(&writes)
	if err != nil || writes != expected {
		t.Fatalf("record %d applied %d effects, want %d: %v", id, writes, expected, err)
	}
}

func ownedWorkflowRequest(name, key string, id int, label string) gateway.Request {
	return gateway.Request{Name: name, Version: ownedWorkflowVersion, Origin: contracts.OriginHumanUI,
		IdempotencyKey: key, Input: contracts.Input{"id": id, "label": label}}
}

func TestCapabilityOwnedWorkflowDirectExecution(t *testing.T) {
	f := setupOwnedWorkflow(t)
	ctx := f.actor(t, f.publisher)
	p, err := identity.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := f.registry.Resolve(ownedWorkflowCapability, ownedWorkflowVersion)
	if !ok || entry.Definition.Executor != "workflow:workflow-test-publish@1.0.0" ||
		entry.Handler.Execute != nil || entry.Handler.ExecuteTx != nil || p.Can("orchestration.workflow.run") {
		t.Fatalf("invalid owned execution fixture: %+v", entry.Definition)
	}
	call := ownedWorkflowRequest(ownedWorkflowCapability, "publish", 1, "valid")
	type outcome struct {
		result *contracts.Result
		err    error
	}
	accepted := make(chan outcome, 2)
	for range 2 {
		go func() {
			result, err := f.gateway.Invoke(ctx, call)
			accepted <- outcome{result, err}
		}()
	}
	a, b := <-accepted, <-accepted
	for _, receipt := range []outcome{a, b} {
		if receipt.err != nil || receipt.result.Status != contracts.StatusExecuting ||
			receipt.result.InvocationID == "" || receipt.result.Data != nil {
			t.Fatalf("expected durable workflow receipt: %+v %v", receipt.result, receipt.err)
		}
	}
	first := a.result
	if first.InvocationID != b.result.InvocationID || first.Replayed == b.result.Replayed {
		t.Fatalf("concurrent calls did not share a durable run: %+v %+v", first, b.result)
	}
	run := f.runID(t, f.publisher, first.InvocationID)
	raw, err := f.queries.ExecutionGetRecord(ctx, dbgen.ExecutionGetRecordParams{
		TenantID: ownedWorkflowTenant, AccountID: f.publisher, InvocationID: first.InvocationID,
	})
	var binding contracts.ExecutionBinding
	if err != nil || json.Unmarshal(raw, &binding) != nil || binding != contracts.DefaultExecutionBinding(entry.Definition) ||
		!binding.Plan.OwnedWorkflow || binding.Plan.WorkflowHash != f.flows[0].Hash() {
		t.Fatalf("run did not pin the fixed platform workflow: %+v %v", binding, err)
	}
	plan, err := f.queries.ExecutionGetPlan(ctx, dbgen.ExecutionGetPlanParams{PlanID: binding.Plan.PlanID, Version: int64(binding.Plan.Version)})
	if err != nil || plan.Mode != "workflow" || plan.WorkflowHash != binding.Plan.WorkflowHash {
		t.Fatalf("platform plan was not persisted as a workflow: %+v %v", plan, err)
	}
	drift := entry.Definition
	drift.WorkflowHash = strings.Repeat("0", 64)
	if err := executionplan.Seed(ctx, f.queries, drift); err == nil {
		t.Fatal("same published capability version accepted a different workflow hash")
	}
	foreignTask := gateway.WithTaskReference(f.admin, gateway.TaskReference{
		RunID: run, TenantID: ownedWorkflowTenant, AccountID: f.publisher, IdentityBindingID: p.IdentityBindingID,
	})
	leaf := ownedWorkflowRequest(ownedWorkflowPrivateStep, "orch:"+strconv.FormatInt(run, 10)+":foreign", 1, "valid")
	if _, err := f.gateway.InvokeOwnedWorkflowStep(foreignTask, first.InvocationID, call.Input, leaf); contracts.Code(err) != "forbidden" {
		t.Fatalf("another principal took over the parent workflow: %v", err)
	}
	f.tick(t)
	f.tick(t)
	replay, err := f.gateway.Invoke(ctx, call)
	if err != nil || replay.Status != contracts.StatusSucceeded || replay.InvocationID != first.InvocationID || !replay.Replayed ||
		len(replay.EventIDs) != 1 {
		t.Fatalf("parent result was not replayed: %+v %v", replay, err)
	}
	data, ok := replay.Data.(map[string]any)
	if !ok || data["state"] != "published" || data["id"] != float64(1) {
		t.Fatalf("parent output contract was lost: %+v", replay.Data)
	}
	f.writes(t, 1, 1)
	var parentEvents, leafEvents, acceptedRuns, runnerCalls int
	if err := f.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM cap_outbox WHERE invocation_id=$1 AND event_type=$2 AND aggregate_id='1'),
		(SELECT count(*) FROM cap_outbox WHERE causation_id=$1 AND event_type=$3),
		(SELECT count(*) FROM cap_execution_records WHERE tenant_id=$4 AND account_id=$5 AND run_id IS NOT NULL),
		(SELECT count(*) FROM cap_invocations WHERE tenant_id=$4 AND account_id=$5 AND capability='orchestration.workflow.run')`,
		first.InvocationID, ownedWorkflowSuccessEvent, ownedWorkflowStepEvent, ownedWorkflowTenant, f.publisher,
	).Scan(&parentEvents, &leafEvents, &acceptedRuns, &runnerCalls); err != nil ||
		parentEvents != 1 || leafEvents != 1 || acceptedRuns != 1 || runnerCalls != 0 {
		t.Fatalf("incorrect durable lineage: parent events %d, leaf events %d, accepted runs %d, runner calls %d: %v",
			parentEvents, leafEvents, acceptedRuns, runnerCalls, err)
	}
	audit, err := f.gateway.Invocation(ctx, first.InvocationID)
	if err != nil || audit.Status != string(contracts.StatusSucceeded) || audit.Capability != ownedWorkflowCapability {
		t.Fatalf("completed invocation was not visible by capability: %+v %v", audit, err)
	}
	outsider := f.actor(t, f.account(t, "workflow-outsider"))
	if _, err := f.gateway.Invocation(outsider, first.InvocationID); contracts.Code(err) != "not_found" {
		t.Fatalf("another account read the workflow invocation: %v", err)
	}
	if _, err := f.gateway.Invoke(outsider, call); contracts.Code(err) != "forbidden" {
		t.Fatalf("caller without business authority invoked workflow: %v", err)
	}
	if _, err := f.gateway.Invoke(ctx, ownedWorkflowRequest(ownedWorkflowCapability, "out-of-range", 2, "valid")); contracts.Code(err) != "forbidden" {
		t.Fatalf("resource policy did not stop the workflow: %v", err)
	}
	if _, err := f.gateway.Invoke(f.admin, ownedWorkflowRequest(ownedWorkflowPrivateStep, "direct-private", 2, "valid")); contracts.Code(err) != "forbidden" {
		t.Fatalf("private step accepted a direct call: %v", err)
	}
	runner, err := f.gateway.Invoke(f.admin, gateway.Request{
		Name: "orchestration.workflow.run", Origin: contracts.OriginHumanUI, IdempotencyKey: "direct-owned-flow",
		Input: contracts.Input{"flow": "workflow-test-publish", "version": ownedWorkflowVersion, "input": map[string]any{"id": 2, "label": "valid"}},
	})
	if contracts.Code(err) != "not_found" {
		t.Fatalf("generic runner did not reject the owned workflow reference: %+v %v", runner, err)
	}
	f.writes(t, 2, 0)

	failedCall := ownedWorkflowRequest(ownedWorkflowCapability, "fail", 3, "reject")
	failed := f.start(t, ctx, failedCall)
	f.tick(t)
	replay, err = f.gateway.Invoke(ctx, failedCall)
	if err != nil || replay.InvocationID != failed.InvocationID || replay.Status != contracts.StatusFailed ||
		replay.Issue == nil || replay.Issue.Reason != "recordRejected" || replay.Issue.Field != "input.label" {
		t.Fatalf("parent did not retain the public step failure: %+v %v", replay, err)
	}
	f.writes(t, 3, 0)

	narrowed := f.start(t, ctx, ownedWorkflowRequest(ownedWorkflowCapability, "scope-narrowed", 6, "valid"))
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_test_records SET owner_account_id=0 WHERE tenant_id=$1 AND id=6`, ownedWorkflowTenant); err != nil {
		t.Fatal(err)
	}
	f.tick(t)
	row, err := f.gateway.Invocation(ctx, narrowed.InvocationID)
	if err != nil || row.Status != "failed" || row.ErrorCode != "forbidden" {
		t.Fatalf("worker reused an out-of-date resource scope: %+v %v", row, err)
	}
	f.writes(t, 6, 0)
}

func TestCapabilityOwnedWorkflowApprovalRecoveryAndCancellation(t *testing.T) {
	f := setupOwnedWorkflow(t)
	reviewer := f.account(t, "workflow-reviewer")
	f.grant(t, reviewer, "ALL", ownedWorkflowReviewed)
	ctx := f.actor(t, reviewer)
	denied := ownedWorkflowRequest(ownedWorkflowReviewed, "missing-step-grant", 1, "valid")
	rejected, err := f.gateway.Invoke(ctx, denied)
	if err == nil {
		f.tick(t)
		rejected, err = f.gateway.Invoke(ctx, denied)
	}
	if contracts.Code(err) != "forbidden" && (err != nil || rejected.Status != contracts.StatusFailed || rejected.ErrorCode != "forbidden") {
		t.Fatalf("independent step bypassed its authority: %+v %v", rejected, err)
	}
	f.writes(t, 1, 0)

	f.grant(t, reviewer, "ALL", ownedWorkflowReviewed, ownedWorkflowPublicStep, "orchestration.workflow.cancel")
	ctx = f.actor(t, reviewer)
	awaitReview := func(call gateway.Request) (*contracts.Result, int64) {
		t.Helper()
		started := f.start(t, ctx, call)
		f.tick(t)
		cards, err := f.gateway.Approvals(ctx)
		if err != nil || len(cards) != 1 {
			t.Fatalf("independent step did not require confirmation: %+v %v", cards, err)
		}
		return started, cards[0].ID
	}
	restarted, card := awaitReview(ownedWorkflowRequest(ownedWorkflowReviewed, "restart", 1, "valid"))
	if result, err := f.gateway.Decide(ctx, card, true, ""); err != nil || result.Status != contracts.StatusSucceeded {
		t.Fatalf("confirmation failed: %+v %v", result, err)
	}
	f.engine = workflow.New(f.core, f.flows)
	if err := f.engine.Attach(f.gateway, f.registry); err != nil {
		t.Fatal(err)
	}
	run := f.runID(t, reviewer, restarted.InvocationID)
	if _, err := f.pool.Exec(t.Context(), `UPDATE orch_checkpoints SET lease_until='-infinity' WHERE tenant_id=$1 AND run_id=$2`, ownedWorkflowTenant, run); err != nil {
		t.Fatal(err)
	}
	f.tick(t)
	row, err := f.gateway.Invocation(ctx, restarted.InvocationID)
	if err != nil || row.Status != "succeeded" || f.runID(t, reviewer, restarted.InvocationID) != run {
		t.Fatalf("worker restart did not finish the original invocation: %+v %v", row, err)
	}
	f.writes(t, 1, 1)

	cancelled, card := awaitReview(ownedWorkflowRequest(ownedWorkflowReviewed, "cancel", 4, "valid"))
	cancel, err := f.gateway.Invoke(ctx, gateway.Request{
		Name: "orchestration.workflow.cancel", Origin: contracts.OriginHumanUI, IdempotencyKey: "cancel-request",
		Input: contracts.Input{"runId": f.runID(t, reviewer, cancelled.InvocationID)},
	})
	if err != nil || cancel.Status != contracts.StatusSucceeded {
		t.Fatalf("cancellation failed: %+v %v", cancel, err)
	}
	if _, err := f.gateway.Decide(ctx, card, true, ""); contracts.Code(err) != "conflict" {
		t.Fatalf("cancelled workflow left an executable confirmation: %v", err)
	}
	row, err = f.gateway.Invocation(ctx, cancelled.InvocationID)
	if err != nil || row.Status != "cancelled" {
		t.Fatalf("cancellation did not close the original invocation: %+v %v", row, err)
	}
	f.writes(t, 4, 0)

	revoked, card := awaitReview(ownedWorkflowRequest(ownedWorkflowReviewed, "revoke", 5, "valid"))
	f.grant(t, reviewer, "ALL", ownedWorkflowPublicStep)
	ctx = f.actor(t, reviewer)
	result, err := f.gateway.Decide(ctx, card, true, "")
	if contracts.Code(err) != "forbidden" && (err != nil || result.Status != contracts.StatusFailed || result.ErrorCode != "forbidden") {
		t.Fatalf("confirmation used revoked parent authority: %+v %v", result, err)
	}
	if _, err := f.pool.Exec(t.Context(), `UPDATE orch_checkpoints SET lease_until='-infinity' WHERE tenant_id=$1 AND run_id=$2`,
		ownedWorkflowTenant, f.runID(t, reviewer, revoked.InvocationID)); err != nil {
		t.Fatal(err)
	}
	f.tick(t)
	row, err = f.gateway.Invocation(ctx, revoked.InvocationID)
	if err != nil || row.Status != "failed" || row.ErrorCode != "forbidden" {
		t.Fatalf("revocation did not fail the original invocation: %+v %v", row, err)
	}
	f.writes(t, 5, 0)
}
