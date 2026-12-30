//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/example"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	workflow "horizon/foundation/kernel/workflow"
	"horizon/foundation/runtime/app"
	runtimeModule "horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

const designPrefix = "application.runtime.definition."
const taskDesign = `{"intent":{"operation":"add_read_view","pageId":"project.detail","provider":"tasks","capabilityRef":"project.task.list@1.0.0","inputs":[{"target":"projectId","from":"provider","source":"project","field":"id"},{"target":"status","from":"constant","value":"in_progress"}],"fields":["title","assigneeName","dueDate"],"label":{"zhCN":"进行中任务","en":"Tasks in progress"}}}`
const newDesign = `{"intent":{"operation":"add_read_view","pageId":"project.index","provider":"projects","capabilityRef":"project.list@1.0.0","fields":["name","code"],"labels":[{"field":"name","label":{"zhCN":"名称","en":"Name"}},{"field":"code","label":{"zhCN":"编号","en":"Code"}}],"label":{"zhCN":"项目一览","en":"Projects overview"}}}`

type designModel struct {
	answer       string
	tools        []*schema.ToolInfo
	beforeAnswer func()
}

func (m *designModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	copy := *m
	copy.tools = tools
	return &copy, nil
}
func (m *designModel) Generate(_ context.Context, messages []*schema.Message, options ...model.Option) (*schema.Message, error) {
	tools := model.GetCommonOptions(&model.Options{Tools: m.tools}, options...).Tools
	for _, tool := range tools {
		if !slices.Contains([]string{"application_runtime_definition_contracts", "application_runtime_definition_inspect", "application_runtime_definition_list"}, tool.Name) {
			return nil, errors.New("unexpected tool in controlled designer")
		}
	}
	if len(tools) == 0 {
		return nil, errors.New("missing design tools")
	}
	for _, message := range messages {
		if message.Role == schema.Tool {
			if !strings.Contains(message.Content, "project.") {
				return nil, errors.New("contract not returned")
			}
			if m.beforeAnswer != nil {
				m.beforeAnswer()
			}
			return schema.AssistantMessage(m.answer, nil), nil
		}
	}
	return schema.AssistantMessage("", []schema.ToolCall{{ID: "read-contract", Type: "function", Function: schema.FunctionCall{Name: "application_runtime_definition_contracts", Arguments: `{"kind":"capability","name":"project.list@1.0.0"}`}}}), nil
}
func (*designModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("unused")
}

type designRig struct {
	client              iamClient
	pool                *pgxpool.Pool
	engine              *workflow.Engine
	core                *governance.Core
	model               *designModel
	root                int64
	sequence            int
	validationFailure   bool
	interruptValidation context.CancelFunc
}

func newDesignRig(t *testing.T) *designRig {
	t.Helper()
	handler, pool, root := iamFixture(t)
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	test := client.invoke(t, "orchestration.workflow.run", designStart("create", map[string]any{"slug": "before", "request": "授权前"}), true)
	checkStatus(t, test, 403)
	seedTenantRole(t, pool, "tenant-a", "controlled-designer", root.ID, root.ID, []*genidentity.PermissionGrant{
		{Permission: designPrefix + "compile", Effect: "allow", Scope: "ALL"},
		{Permission: designPrefix + "receipt", Effect: "allow", Scope: "ALL"},
	})
	r := &designRig{client: client, pool: pool, root: root.ID, model: &designModel{}}
	r.attach(t)
	return r
}

func (r *designRig) attach(t *testing.T) {
	t.Helper()
	iam := identity.New(r.pool, false)
	core := governance.New(r.pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	manager := deployment.BuiltinPlugins(core)
	if err := iam.ConfigurePluginPermissions(manager.Catalog); err != nil {
		t.Fatal(err)
	}
	engine := workflow.NewWithGraphs(core, deployment.WorkflowDefinitions(), example.Graphs())
	module := &runtimeModule.Module{}
	entries := (app.CapabilityModules{Core: core, Runtime: module, Orchestration: engine, Registration: deployment.WithPlugins(core, manager)}).Entries()
	if r.validationFailure || r.interruptValidation != nil {
		for index, entry := range entries {
			if entry.Definition.Name != designPrefix+"validate" {
				continue
			}
			validate := entry.Handler.Execute
			entries[index].Handler.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
				if r.interruptValidation != nil {
					r.interruptValidation()
					return contracts.Output{}, context.Canceled
				}
				if _, err := validate(ctx, in); err != nil {
					return contracts.Output{}, err
				}
				return contracts.Output{Data: map[string]any{"valid": false, "code": "runtime_assembly"}}, nil
			}
		}
	}
	catalog := registry.New(entries)
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(catalog)
	g := gateway.New(gateway.Options{Registry: catalog, Identity: iam, Pool: r.pool, Approvals: approval.NewStore(r.pool), Audit: audit.NewStore(r.pool), Events: eventhub.NewStore(r.pool), RuntimeCheck: module.ValidateInvocation})
	if err := engine.Attach(g, catalog); err != nil {
		t.Fatal(err)
	}
	engine.AgentModel = func(context.Context) (model.ToolCallingChatModel, error) { return r.model, nil }
	r.engine, r.core = engine, core
}
func designStart(target string, in map[string]any) map[string]any {
	name, version := "application-runtime-designer", "1.2.0"
	if target == "create" {
		name, version = "application-runtime-creator", "1.0.0"
	}
	return map[string]any{"flow": name, "version": version, "input": in}
}

func (r *designRig) call(t *testing.T, name string, in map[string]any) map[string]any {
	t.Helper()
	r.sequence++
	res := invokeCapability(t, r.client, name, map[string]any{"input": in, "idempotencyKey": fmt.Sprintf("controlled-%d", r.sequence)})
	if res.Status != "succeeded" {
		t.Fatalf("%s: %s %s %v", name, res.Status, res.ErrorCode, res.Issue)
	}
	return res.Data.(map[string]any)
}
func (r *designRig) receipt(t *testing.T, id int64) ar.DefinitionReceipt {
	t.Helper()
	raw, err := json.Marshal(r.call(t, designPrefix+"receipt", map[string]any{"runId": id}))
	if err != nil {
		t.Fatal(err)
	}
	var out ar.DefinitionReceipt
	if err = json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func (r *designRig) run(t *testing.T, target string, in map[string]any, answer string) ar.DefinitionReceipt {
	t.Helper()
	r.model.answer = answer
	id := int64(r.call(t, "orchestration.workflow.run", designStart(target, in))["runId"].(float64))
	if err := r.engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	out := r.receipt(t, id)
	if out.Status == "failed" {
		t.Logf("design rejected: %+v", r.call(t, "orchestration.workflow.get", map[string]any{"runId": id}))
	}
	return out
}
func designModifyInput(view map[string]any) map[string]any {
	return map[string]any{"applicationId": "projects", "request": "在项目详情显示进行中任务，保留原列表和指派按钮", "baseVersion": view["version"], "revision": view["revision"]}
}
func TestControlledRuntimeDesign(t *testing.T) {
	r := newDesignRig(t)
	view := r.call(t, designPrefix+"get", map[string]any{"applicationId": "projects"})
	got := r.run(t, "propose", designModifyInput(view), taskDesign)
	if got.Status != "completed" || got.ApplicationID != "projects" || got.Validation != "passed" || !got.IsCurrentProposal || got.ParentVersion != view["version"] || len(got.Bindings) != 1 || got.Bindings[0].Ref != "project.task.list@1.0.0" {
		t.Fatalf("proposal evidence: %+v", got)
	}
	// The first change wraps the entire original detail layout. The second
	// must still bind the same route key and keep both independent filters.
	input := map[string]any{"applicationId": got.ApplicationID, "baseVersion": got.Version, "revision": got.Revision, "request": "再增加已完成任务"}
	done := strings.NewReplacer("in_progress", "done", "进行中任务", "已完成任务", "Tasks in progress", "Completed tasks").Replace(taskDesign)
	second := r.run(t, "propose", input, done)
	if second.ParentVersion != got.Version || second.Version == got.Version {
		t.Fatalf("second proposal did not extend the reviewed parent: %+v", second)
	}
	viewed := r.preview(t, second)
	filters := map[string]int{}
	for _, provider := range viewed.Protocol.Providers {
		if !strings.HasPrefix(provider.ID, "design") || provider.Capability.Name != "project.task.list" {
			continue
		}
		if !slices.ContainsFunc(provider.Input, func(m ar.Mapping) bool { return m.Target == "projectId" && m.Value.Path == "route.id" }) {
			t.Fatal("view lost the detail route")
		}
		for _, m := range provider.Input {
			if m.Target == "status" {
				filters[m.Value.Literal]++
			}
		}
	}
	if len(filters) != 2 || filters[`"in_progress"`] != 1 || filters[`"done"`] != 1 {
		t.Fatalf("filter bindings changed: %v", filters)
	}
}
func TestControlledRuntimeCreate(t *testing.T) {
	r := newDesignRig(t)
	got := r.run(t, "create", map[string]any{"slug": "portfolio", "request": "新建项目一览"}, newDesign)
	if got.Status != "completed" || !strings.HasPrefix(got.ApplicationID, "app_") || got.Validation != "passed" || !got.IsCurrentProposal || got.Version != "0.1.0.1" || got.PublishedVersion != "" || got.Enabled || len(got.Additions) == 0 {
		t.Fatalf("creation evidence: %+v", got)
	}
}

func TestControlledDesignRejectsUnsafeResults(t *testing.T) {
	r := newDesignRig(t)
	view := r.call(t, designPrefix+"get", map[string]any{"applicationId": "projects"})
	input := designModifyInput(view)
	bad := []struct{ name, answer, reason string }{
		{"retired version", strings.Replace(formDesign, "@2.0.0", "@1.0.0", 1), "reference"},
		{"invented version", strings.Replace(taskDesign, "@1.0.0", "@0.0.1", 1), "reference"},
		{"credential", strings.Replace(taskDesign, `"dueDate"]`, `"password"],"labels":[{"field":"password","label":{"zhCN":"口令","en":"Password"}}]`, 1), "field"},
		{"wrong enum", strings.Replace(taskDesign, "in_progress", "bad_status", 1), "constant"},
		{"unrelated ID", strings.Replace(taskDesign, `"field":"id"`, `"field":"ownerId"`, 1), "relation"},
		{"missing mapping", strings.Replace(taskDesign, `{"target":"projectId","from":"provider","source":"project","field":"id"},`, "", 1), "required"},
		{"publish", strings.Replace(taskDesign, "project.task.list", "application.runtime.definition.publish", 1), "reference"},
		{"forged receipt", strings.Replace(taskDesign, `{"intent"`, `{"receipt":{"valid":true},"intent"`, 1), "stopped"},
		{"duplicate", strings.Replace(taskDesign, `"fields"`, `"fields":["id"],"fields"`, 1), "stopped"},
		{"prose", "Published. " + taskDesign, "stopped"},
		{"ambiguous", `{"intent":{"operation":"clarify","reason":"ambiguous_scope"}}`, "ambiguous_scope"},
		{"missing template", `{"intent":{"operation":"needs_capability","reason":"missing_template"}}`, "missing_template"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			got := r.run(t, "propose", input, tc.answer)
			if got.Status != "failed" || got.Diagnostic != tc.reason || got.Version != "" || got.Validation != "unverified" {
				t.Fatalf("unsafe intent result %+v", got)
			}
		})
	}
	var writes int
	if err := r.pool.QueryRow(t.Context(), `SELECT count(*) FROM cap_invocations WHERE tenant_id='tenant-a' AND (capability IN ('application.runtime.definition.create','application.runtime.definition.propose','application.runtime.definition.publish') OR capability LIKE 'project.%')`).Scan(&writes); err != nil || writes != 0 {
		t.Fatal("unexpected invocation", writes, err)
	}
	after := r.call(t, designPrefix+"get", map[string]any{"applicationId": "projects"})
	if after["revision"] != view["revision"] || after["digest"] != view["digest"] {
		t.Fatal("rejected output changed definition")
	}
	checkStatus(t, r.client.invoke(t, designPrefix+"compile", map[string]any{"intent": map[string]any{"operation": "clarify", "reason": "ambiguous_target"}}, true), 403)
}

func TestControlledDesignRecoveryAndNegativeValidation(t *testing.T) {
	r := newDesignRig(t)
	r.validationFailure = true
	r.attach(t)
	input := designStart("create", map[string]any{"slug": "durable-portfolio", "request": "项目一览"})
	start := func() int64 {
		accepted := invokeCapability(t, r.client, "orchestration.workflow.run", map[string]any{"input": input, "idempotencyKey": "disconnected-design"})
		if accepted.Status != "succeeded" {
			t.Fatal(accepted.Status, accepted.ErrorCode)
		}
		return int64(accepted.Data.(map[string]any)["runId"].(float64))
	}
	id := start()
	if pending := r.receipt(t, id); pending.Version != "" || pending.Diagnostic != "pending" {
		t.Fatal(pending)
	}
	r.model.answer = newDesign
	if err := r.engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if start() != id {
		t.Fatal("a lost response started another workflow")
	}
	receipt := r.receipt(t, id)
	if receipt.Validation != "failed" || receipt.Status != "completed" || receipt.Version == "" || !receipt.IsCurrentProposal || receipt.Enabled {
		t.Fatalf("false was treated as success: %+v", receipt)
	}
	// Simulate the write response being lost after commit. Recover the original
	// invocation without issuing any write and without changing the historical verdict.
	for _, step := range []string{"save", "validate"} {
		tag, err := r.pool.Exec(t.Context(), `DELETE FROM orch_checkpoints WHERE tenant_id='tenant-a' AND run_id=$1 AND checkpoint_key=$2`, id, "node:"+step+":0")
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal(step, err)
		}
		got := r.receipt(t, id)
		if got.Version != receipt.Version || got.Digest != receipt.Digest || got.ApplicationID != receipt.ApplicationID ||
			step == "save" && got.Validation != "failed" || step == "validate" && got.Validation != "unverified" {
			t.Fatal(step, got)
		}
	}
	now := r.call(t, designPrefix+"validate", map[string]any{"applicationId": receipt.ApplicationID, "version": receipt.Version})
	if now["valid"] != true || r.receipt(t, id).Validation != "unverified" {
		t.Fatal("historical proof was synthesized from today's validation")
	}
	var candidates int
	if err := r.pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_application_versions WHERE tenant_id='tenant-a' AND agent_run_id=$1`, id).Scan(&candidates); err != nil || candidates != 1 {
		t.Fatal("duplicate after recovery", candidates, err)
	}
}

// Interrupt the actual worker after the write transaction, before it can
// checkpoint validation. Reclaim only the existing run in a fresh engine.
func TestControlledDesignInterruptedAfterSave(t *testing.T) {
	r := newDesignRig(t)
	worker, stop := context.WithCancel(t.Context())
	defer stop()
	r.interruptValidation = stop
	r.model.answer = newDesign
	r.attach(t)
	input := designStart("create", map[string]any{"slug": "interrupted-portfolio", "request": "项目一览"})
	id := int64(r.call(t, "orchestration.workflow.run", input)["runId"].(float64))
	if err := r.engine.Tick(worker); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	pending := r.receipt(t, id)
	if !errors.Is(worker.Err(), context.Canceled) || pending.Status != "running" || pending.Version != "0.1.0.1" ||
		!pending.IsCurrentProposal || pending.Enabled || pending.PublishedVersion != "" || pending.Validation != "unverified" {
		t.Fatalf("unexpected interrupted receipt: %+v", pending)
	}
	tag, err := r.pool.Exec(t.Context(), `UPDATE orch_checkpoints SET lease_until=now()-interval '1 second'
		WHERE tenant_id='tenant-a' AND run_id=$1 AND checkpoint_key='manifest' AND lease_token=''`, id)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("workflow lease was not released", err)
	}
	r.interruptValidation = nil
	r.attach(t)
	if err = r.engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := r.receipt(t, id)
	// The new, disabled installation changes the authorization snapshot.
	// A resumed workflow must not treat the previous snapshot as current.
	if got.Status != "failed" || got.Validation != "unverified" || got.Diagnostic != "context_changed" ||
		got.ApplicationID != pending.ApplicationID ||
		got.Digest != pending.Digest || got.Version != pending.Version || !got.IsCurrentProposal || got.Enabled {
		t.Fatalf("interrupted save lost the original candidate: %+v", got)
	}
	var single bool
	err = r.pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM runtime_application_versions WHERE tenant_id='tenant-a' AND agent_run_id=$1)=1
		AND (SELECT count(*) FROM cap_invocations WHERE tenant_id='tenant-a' AND capability='application.runtime.definition.create')=1
		AND (SELECT error_code='context_changed' FROM ai_runs WHERE tenant_id='tenant-a' AND id=$1)`, id).Scan(&single)
	if err != nil || !single {
		t.Fatal("recovery must stop at the changed catalog without another save", err)
	}
	now := r.call(t, designPrefix+"validate", map[string]any{"applicationId": got.ApplicationID, "version": got.Version})
	if now["valid"] != true || r.receipt(t, id).Validation != "unverified" {
		t.Fatal("explicit revalidation must not replace the missing historical result")
	}
}

func TestControlledDesignRevisionAndRevocation(t *testing.T) {
	r := newDesignRig(t)
	base := r.call(t, designPrefix+"get", map[string]any{"applicationId": "projects"})
	input := designStart("propose", designModifyInput(base))
	r.model.answer = taskDesign
	var ids []int64
	for i := 0; i < 2; i++ {
		ids = append(ids, int64(r.call(t, "orchestration.workflow.run", input)["runId"].(float64)))
	}
	if err := r.engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	var success, conflict int
	for _, id := range ids {
		got := r.receipt(t, id)
		if got.IsCurrentProposal && got.Validation == "passed" {
			success++
		} else if got.Diagnostic == "conflict" && got.Version == "" {
			conflict++
		} else {
			t.Fatal("unexplained proposal result", got)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal(success, conflict)
	}
	if _, err := r.pool.Exec(t.Context(), `UPDATE iam_context_role_grants SET revoked_at=now() WHERE tenant_id='tenant-a' AND role_id IN (SELECT id FROM iam_roles WHERE tenant_id='tenant-a' AND code='controlled-designer')`); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, r.client.invoke(t, designPrefix+"receipt", map[string]any{"runId": ids[0]}, true), 403)
}

func TestControlledDesignContextChangesDuringModel(t *testing.T) {
	r := newDesignRig(t)
	base := r.call(t, designPrefix+"get", map[string]any{"applicationId": "projects"})
	var fault error
	r.model.beforeAnswer = func() {
		_, fault = r.pool.Exec(t.Context(), `UPDATE runtime_installations SET revision=revision+1 WHERE tenant_id='tenant-a' AND plugin_id='com.horizon.projects'`)
	}
	got := r.run(t, "propose", designModifyInput(base), taskDesign)
	if fault != nil || got.Version != "" || got.Diagnostic != "context_changed" || got.Status != "failed" {
		t.Fatal(got, fault)
	}
}
