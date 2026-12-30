//go:build integration && hrintegration

package tests

import (
	"reflect"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

// Exercise an actual application, its approval workflow and its SQL filters.
// H2 in the review is pending a decision. Detect any additional differences
// without treating the current field suppression as a permanent requirement.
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
		t.Fatal("incomplete human control for H2")
	}
	search := hrObj{"search": row["employeeNo"]}
	if list(f.root, c.OriginHumanUI, search)["total"] != float64(1) || list(f.root, c.OriginAgent, search)["total"] != float64(0) {
		t.Fatal("H2 employee number search changed, review data scope")
	}
	delete(ui, "registration")
	delete(row, "supplement")
	row["employeeNo"] = ""
	if !reflect.DeepEqual(ui, agent) {
		t.Fatal("onboarding results diverged beyond H2 or H2 changed, review field and record scope")
	}
}
