//go:build integration && hrintegration

package tests

import (
	"horizon/foundation/kernel/capability/gateway"
	"reflect"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

// Exercise an actual application, its approval workflow and its SQL filters.
// Compare the complete projections and search by a real, newly approved employee number.
func TestAIAccessHRScopeAndApproval(t *testing.T) {
	f := newHire(t)
	ready := f.approve(t)
	f.remote.detail.Status = 6
	blocked := f.confirm(t, ready, "access-revoked")
	if blocked.Status != c.StatusFailed || blocked.Issue == nil || blocked.Issue.Reason != "hrApprovalRequired" {
		t.Fatal("business approval was not revalidated")
	}
	f.remote.detail.Status = 2
	confirmed := f.confirm(t, ready, "access-confirmed")
	if confirmed.Status != c.StatusSucceeded || f.writer.creates != 0 {
		t.Fatal("invalid arrival or external effect")
	}

	list := func(actor projectActor, origin c.Origin, input hrObj) hrObj {
		t.Helper()
		result, err := f.callWith(t, actor, "hr.onboarding.list", input, "", origin)
		if err != nil {
			t.Fatal(err)
		}
		return decodePayload[hrObj](t, result.Data)
	}
	query := hrObj{"id": ready["id"]}
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		if got := list(f.root, origin, query); got["total"] != float64(1) {
			t.Fatalf("missing permitted case via %s", origin)
		}
	}
	foreign := f.foreignHR(t)
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		if got := list(foreign, origin, query); got["total"] != float64(0) || len(got["items"].([]any)) != 0 {
			t.Fatalf("cross-tenant case visible via %s", origin)
		}
	}
	ui := list(f.root, c.OriginHumanUI, query)
	agent := list(f.root, c.OriginAgent, query)
	row := ui["items"].([]any)[0].(hrObj)
	if row["caseNo"] != ready["id"] || row["employeeNo"] == "" || row["supplement"] == nil || ui["registration"] == nil {
		t.Fatal("incomplete human control")
	}
	search := hrObj{"search": row["employeeNo"]}
	humanSearch := list(f.root, c.OriginHumanUI, search)
	if humanSearch["total"] != float64(1) || !reflect.DeepEqual(humanSearch, list(f.root, c.OriginAgent, search)) || !reflect.DeepEqual(ui, agent) {
		t.Fatal("different employee number search, records or fields")
	}
	// Exercise the same seven real queries through the tool adapter, including
	// employee data produced by this approval. No prebuilt result rows.
	index := channelAgentTools(t, f.root.ctx, f.gw, gateway.TaskReference{TenantID: "tenant-a", AccountID: f.root.id, RunID: f.root.id})
	for name, input := range map[string]c.Input{
		"hr.onboarding.list": {"id": ready["id"]}, "hr.employee.list": {"view": "staff"},
		"hr.probation.list": {}, "hr.agreement.list": {}, "hr.reminder.list": {}, "hr.report.monthly": {}, "hr.service.list": {},
	} {
		manual := f.ok(t, f.root, name, input)
		model := agentCall(t, f.root.ctx, index, strings.ReplaceAll(name, ".", "_"), input)
		if model.Status != c.StatusSucceeded || !reflect.DeepEqual(decodePayload[any](t, manual.Data), model.Data) {
			t.Errorf("%s human and Agent results differ, status %s %s", name, model.Status, model.ErrorCode)
		}
	}
}
