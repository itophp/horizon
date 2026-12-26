package approval

import (
	"encoding/json"
	"strings"
	"testing"

	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestPrivateApprovalRules(t *testing.T) {
	var original map[string]any
	if err := json.Unmarshal([]byte(`{"templateCode":"leave","title":"Leave","organizationIds":[1],"fields":[{"key":"proof","label":"Proof","type":"file","required":false,"requiredWhen":{"match":"any","groups":[{"match":"all","conditions":[{"source":"applicant","op":"in","ids":[47325]}]}]}}],"branches":[{"id":"b","when":{"organizationId":1,"departmentId":2},"nodes":[{"nodeId":"n","selector":"direct_supervisor","mode":"single","condition":{"match":"any","groups":[]}}],"cc":[]}]}`), &original); err != nil {
		t.Fatal(err)
	}
	input, refs, err := suggestionInput(original, "")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"design": input["design"]})
	if strings.Contains(string(body), "47325") || strings.Contains(string(body), "condition") {
		t.Fatal("private predicates in model input")
	}
	restored, err := decodeSuggestion(string(body), original, "", refs)
	if err != nil {
		t.Fatal(err)
	}
	reply, _ := json.Marshal(restored.Data)
	if !strings.Contains(string(reply), "47325") || !strings.Contains(string(reply), `"condition":`) {
		t.Fatal("lost predicates")
	}
}

func TestLiveRouteProjection(t *testing.T) {
	def := (Plugin{}).evaluateEntry().Definition
	for _, key := range []string{"applicantName", "routeNodes", "templateCc", "additionalCc", "candidates"} {
		if !def.Output.Properties[key].Confidential {
			t.Fatalf("participant data not marked confidential: %s", key)
		}
	}
	for _, route := range []routing.Evaluation{
		{},
		{
			BranchID: "internal", BranchName: "Review",
			TemplateCC: []int64{13}, AdditionalCC: []int64{14},
			Nodes: []routing.EvaluatedNode{
				{Selector: "supervisor_chain", Step: 1, ResolvedNode: routing.ResolvedNode{Mode: "single", Part: 1, Parts: 2, AccountIDs: []int64{9876}}},
				{Selector: "supervisor_chain", Step: 1, ResolvedNode: routing.ResolvedNode{Mode: "single", Part: 2, Parts: 2}, Issue: &c.ValidationIssue{Reason: "supervisorMissing", Constraint: "2"}},
				{Selector: routing.ApplicantChoice, Step: 3, ResolvedNode: routing.ResolvedNode{NodeID: "peer", Mode: "any", Conditional: true}},
			},
		},
	} {
		var issue *c.ValidationIssue
		if route.BranchID == "" {
			issue = &c.ValidationIssue{Reason: "noMatchingBranch"}
		}
		data := displayRoute(route, map[int64]string{9876: "Manager", 13: "Preset", 14: "Added"}, issue)
		data["applicantName"], data["requiredKeys"] = "Me", []string{}
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if err := def.Output.ValidateValue(result); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if strings.Contains(string(raw), "9876") || strings.Contains(string(raw), "internal") {
			t.Fatalf("exposed internal branch or approver identifiers: %s", raw)
		}
		steps := result["routeNodes"].([]any)
		if route.BranchID == "" {
			if len(steps) != 0 || result["routeIssue"] != "noMatchingBranch" {
				t.Fatalf("empty route: %s", raw)
			}
			continue
		}
		if len(steps) != 3 || steps[0].(map[string]any)["names"].([]any)[0] != "Manager" ||
			steps[1].(map[string]any)["issueDetail"] != "2" ||
			result["approverNodes"].([]any)[0].(map[string]any)["step"] != float64(3) ||
			result["templateCc"].([]any)[0].(map[string]any)["label"] != "Preset" ||
			result["additionalCc"].([]any)[0].(map[string]any)["label"] != "Added" {
			t.Fatalf("incomplete live route: %s", raw)
		}
	}
}
