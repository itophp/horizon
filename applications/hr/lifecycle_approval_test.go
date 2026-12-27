package hr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChangeApprovalUsesOriginalSupervisorAndPublicAssignment(t *testing.T) {
	r := staffChange{
		record: record{id: "case", stage: "draft"},
		kind:   "transfer", effectiveDate: "2026-12-15",
		before:  object{"name": "Employee", "job": "A", "department": "Production", "supervisor": "Old manager", "supervisorId": 12, "employeeNo": "PRIVATE"},
		after:   object{"name": "Employee", "job": "B", "department": "Sales", "supervisor": "New manager", "supervisorId": 21, "mobile": "PRIVATE"},
		details: object{"type": "调岗", "reason": "PRIVATE"},
		tasks:   object{"account": object{"result": "PRIVATE"}},
	}
	v := r.approvalValues()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 7 || strings.Contains(string(data), "PRIVATE") || v["supervisor"] != "Old manager" ||
		!strings.Contains(str(v, "changeSummary"), "A → B") || !strings.Contains(str(v, "changeSummary"), "Old manager → New manager") {
		t.Fatalf("unexpected outgoing fields %s", data)
	}
	binding := object{
		"templateCode": "HR_TRANSFER", "values": v,
		"nodes": []any{
			object{"nodeId": "supervisor", "accountIds": []any{12}},
			object{"nodeId": "hrManager", "accountIds": []any{13}},
		},
	}
	r.approval = binding
	route := r.approvalRoute()
	if err = route.verify(binding, 12); err != nil || !r.matchesApproval(v) {
		t.Fatalf("valid route rejected: %v", err)
	}
	if err = route.verify(binding, 21); err == nil {
		t.Fatal("proposed supervisor replaced current supervisor")
	}
	r.after["job"] = "C"
	if r.matchesApproval(r.approvalValues()) {
		t.Fatal("the approval no longer describes the proposed assignment")
	}
	r.after["supervisor"] = r.before["supervisor"]
	if !strings.Contains(str(r.approvalValues(), "changeSummary"), "直属主管变更（同名）") {
		t.Fatal("transfer to a namesake was omitted from the approval")
	}
	if err = hiringRoute.verify(binding, 12); err == nil {
		t.Fatal("transfer approval used for hiring")
	}
	binding["ccAccountIds"] = []any{100}
	if err = route.verify(binding, 12); err == nil {
		t.Fatal("unexpected CC allowed")
	}
}

func TestChangePreviewRejectsStaleAndUncertainDecisions(t *testing.T) {
	r := staffChange{record: record{stage: "submitted", submission: "accepted", syncStatus: "synced", business: "rejected"}, before: object{"supervisorId": 1, "supervisor": "Supervisor"}, employeeRevision: 2, currentRevision: 2}
	if err := r.canPreview(); err != nil {
		t.Fatalf("failed to restart a rejected application: %v", err)
	}
	r.currentRevision++
	if r.canPreview() == nil {
		t.Fatal("stale employee revision accepted")
	}
	r.currentRevision--
	for _, result := range []string{"approved", "pending", "unknown"} {
		r.business = result
		if r.canPreview() == nil {
			t.Fatalf("approval in %s can be overwritten", result)
		}
	}
}
