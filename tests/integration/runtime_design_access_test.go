//go:build integration

package tests

import (
	"net/http"
	"reflect"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
)

// Exercise both directions across the real Gateway and workflow worker. The
// model only supplies a design intent. The worker compiles, saves and validates.
func TestAIAccessDesignReceipts(t *testing.T) {
	r := newDesignRig(t)
	iam, dispatcher := r.restart(t)
	p, err := iam.Authenticate(t.Context(), r.client.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	task := gateway.TaskReference{TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID, RunID: p.Account.ID}
	index := channelAgentTools(t, ctx, dispatcher, task)
	const receipt = designPrefix + "receipt"
	const tool = "application_runtime_definition_receipt"
	if index[tool] == nil || index["application_runtime_definition_compile"] != nil {
		t.Fatal("expected the receipt tool and a workflow-only compiler")
	}
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		result, err := dispatcher.Invoke(ctx, gateway.Request{Name: designPrefix + "compile", Version: "1.0.0", Origin: origin, Input: c.Input{}})
		rejected(t, result, err, "forbidden")
	}
	check := func(id int64, status string) ar.DefinitionReceipt {
		t.Helper()
		in := c.Input{"runId": id}
		web := r.call(t, receipt, in)
		agent := agentCall(t, ctx, index, tool, in)
		if agent.Status != c.StatusSucceeded || !reflect.DeepEqual(web, agent.Data) || web["status"] != status {
			t.Fatalf("different design evidence for run %d: %v %s %s", id, web["status"], agent.Status, agent.ErrorCode)
		}
		return decodePayload[ar.DefinitionReceipt](t, web)
	}
	manual := r.run(t, "create", map[string]any{"slug": "manual-design", "request": "项目一览"}, newDesign)
	r.preview(t, check(manual.RunID, "completed"))
	design := func(operation string, in c.Input, intent string) ar.DefinitionReceipt {
		t.Helper()
		r.model.answer = intent
		run := agentCall(t, ctx, index, "orchestration_workflow_run", designStart(operation, in))
		if run.Status != c.StatusSucceeded || run.ApprovalID != 0 {
			t.Fatalf("same designer could not start %s: %s %s", operation, run.Status, run.ErrorCode)
		}
		id := decodePayload[struct{ RunID int64 }](t, run.Data).RunID
		if current := check(id, "running"); current.Diagnostic != "pending" || current.Version != "" {
			t.Fatal("uncommitted design reported as saved")
		}
		if err := r.engine.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := check(id, "completed")
		r.preview(t, got)
		return got
	}
	got := design("create", c.Input{"slug": "agent-design", "request": "项目一览"}, newDesign)
	if got.ApplicationID == manual.ApplicationID || got.PublishedVersion != "" || got.Enabled {
		t.Fatal("wrong application or an unreviewed publication")
	}
	base := r.call(t, designPrefix+"get", c.Input{"applicationId": "projects"})
	proposal := design("propose", designModifyInput(base), taskDesign)
	if proposal.ApplicationID != "projects" || proposal.ParentVersion != base["version"] || proposal.PublishedVersion == proposal.Version {
		t.Fatal("proposal lost its parent or published without a review")
	}
	// The reviewer can read the version, but has no access to its creator's run.
	reviewer := r.reader(t, "design-agent-review", "project.list", receipt, designPrefix+"get", designPrefix+"list", designPrefix+"preview", designPrefix+"validate", designPrefix+"publish")
	other, err := iam.Authenticate(t.Context(), reviewer.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	checkSucceeded(t, reviewer.invoke(t, designPrefix+"get", c.Input{"applicationId": got.ApplicationID, "version": got.Version}, true))
	input := c.Input{"runId": got.RunID}
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		result, err := dispatcher.Invoke(identity.WithPrincipal(t.Context(), other), gateway.Request{Name: receipt, Version: "1.0.0", Origin: origin, Input: input})
		rejected(t, result, err, "not_found")
		if result != nil && result.Data != nil {
			t.Fatal("design evidence escaped its original designer")
		}
	}
	tag, err := r.pool.Exec(ctx, `UPDATE iam_context_role_grants SET revoked_at=now()
		WHERE tenant_id='tenant-a' AND principal_id::text=$1 AND role_id IN
		(SELECT id FROM iam_roles WHERE tenant_id='tenant-a' AND code='controlled-designer')`, p.SubjectID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("revoke design role: %v", err)
	}
	checkStatus(t, r.client.invoke(t, receipt, input, true), http.StatusForbidden)
	if revoked := agentCall(t, ctx, index, tool, input); revoked.ErrorCode != "forbidden" || revoked.Data != nil {
		t.Fatalf("old receipt handle bypassed revocation: %s", revoked.ErrorCode)
	}
	assertRevokedFromDirectories(t, ctx, dispatcher, receipt, "1.0.0")
}
