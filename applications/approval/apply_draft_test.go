package approval

import (
	"encoding/json"
	"slices"
	"testing"

	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestDraftDepartmentAndAdditionalCopies(t *testing.T) {
	legacy, err := (applyRequest{}).draftSelection(nil)
	if err != nil || legacy != nil {
		t.Fatalf("draft without a department: %+v %v", legacy, err)
	}
	department, err := (applyRequest{DepartmentID: 12}).draftSelection(nil)
	if err != nil || department == nil || department.DepartmentID != 12 {
		t.Fatalf("department-only draft: %+v %v", department, err)
	}
	_, err = (applyRequest{}).draftSelection(department)
	if issue := c.IssueOf(err); issue == nil || issue.Field != "departmentId" || issue.Reason != "required" {
		t.Fatalf("omitted a previously bound department: %v", err)
	}
	for _, req := range []applyRequest{
		{AdditionalCcAccountIDs: []int64{8}},
		{ApproverChoices: []routing.ApproverChoice{{NodeID: "review", AccountIDs: []int64{6}}}},
	} {
		_, err := req.draftSelection(nil)
		if issue := c.IssueOf(err); issue == nil || issue.Field != "departmentId" || issue.Reason != "required" {
			t.Fatalf("selection without department: %v", err)
		}
	}

	var req applyRequest
	if err := c.Bind(c.Input{"departmentId": 12, "additionalCcAccountIds": []any{8, 9}}, &req); err != nil {
		t.Fatal(err)
	}
	selection, err := req.draftSelection(department)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(selection)
	if err != nil {
		t.Fatal(err)
	}
	var saved approverSelection
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.DepartmentID != 12 || !slices.Equal(saved.AdditionalCcAccountIDs, []int64{8, 9}) || len(saved.Choices) != 0 {
		t.Fatalf("wrong saved selection: %s", raw)
	}
	for _, ids := range [][]int64{nil, {}, {8}, {8, 10}, {9, 9}} {
		_, err := (applyRequest{DepartmentID: 14, AdditionalCcAccountIDs: ids}).draftSelection(&saved)
		if issue := c.IssueOf(err); issue == nil || issue.Field != "additionalCcAccountIds" || issue.Reason != "approvalCcRemoval" {
			t.Fatalf("removed a previous recipient with %v: %v", ids, err)
		}
	}
	req.DepartmentID = 14
	req.AdditionalCcAccountIDs = []int64{8, 9, 10}
	next, err := req.draftSelection(&saved)
	if err != nil || next == nil || next.DepartmentID != 14 || !slices.Equal(next.AdditionalCcAccountIDs, req.AdditionalCcAccountIDs) {
		t.Fatalf("adding a recipient after changing departments: %+v %v", next, err)
	}
}

func TestApplicationCopyContracts(t *testing.T) {
	for _, entry := range (Plugin{}).applyEntries() {
		def := entry.Definition
		field := def.Input.Properties["additionalCcAccountIds"]
		if def.Name == draftGet {
			field = def.Output.Properties["additionalCcAccountIds"]
		}
		if def.Name == draftSave || def.Name == draftGet {
			if field == nil || !field.Confidential || field.ValidateValue([]any{1}) != nil || field.ValidateValue([]any{0}) == nil {
				t.Fatalf("invalid additional recipient contract for %s", def.Name)
			}
		} else if field != nil {
			t.Fatalf("%s accepts recipients outside the draft", def.Name)
		}
		if def.Input.Properties["ccAccountIds"] != nil {
			t.Fatalf("%s accepts a template recipient override", def.Name)
		}
	}
}
