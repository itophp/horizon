package routing

import (
	"reflect"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestApplicantChoice(t *testing.T) {
	ctx, fixture := readPurchase(t)
	b := fixture.PublishInput.Design.Branches[0]
	b.When.DepartmentID = 0
	b.Nodes = []Node{
		{NodeID: "review", Selector: ApplicantChoice, Mode: "all"},
		{NodeID: "release", Selector: ApplicantChoice, Mode: "any"},
	}
	branches := []Branch{b}
	d := fixture.Directory[0]
	first := ApproverChoice{"review", []int64{207, 206}}
	second := ApproverChoice{"release", []int64{203, 205}}
	f := Facts{Department: 101, Organization: b.When.OrganizationID, Applicant: 201, ApproverChoices: []ApproverChoice{second, first}}
	got, err := ResolveApplication(ctx, d, f, branches)
	want := []ResolvedNode{
		{NodeID: first.NodeID, Mode: "all", AccountIDs: first.AccountIDs},
		{NodeID: second.NodeID, Mode: "any", AccountIDs: second.AccountIDs},
	}
	if err != nil || !reflect.DeepEqual(got.Nodes, want) {
		t.Fatalf("template ordering and modes: %+v, %v", got, err)
	}
	repeated := ApproverChoice{"release", []int64{207, 205, 205, 208}}
	f.ApproverChoices = []ApproverChoice{first, repeated}
	if err := ValidateDraftChoices(ctx, d, f, branches); err != nil {
		t.Fatalf("repeated approvers rejected in draft: %v", err)
	}
	got, err = ResolveApplication(ctx, d, f, branches)
	if err != nil || len(got.Nodes) != 2 || !reflect.DeepEqual(got.Nodes[1].AccountIDs, repeated.AccountIDs) ||
		!reflect.DeepEqual(got.CCAccountIDs, []int64{208}) {
		t.Fatalf("lost repeated participants or order: %+v %v", got, err)
	}
	f.ApproverChoices = []ApproverChoice{first}
	if err := ValidateDraftChoices(ctx, d, f, branches); err != nil {
		t.Fatal("incomplete draft rejected", err)
	}
	for _, tc := range []struct {
		want    string
		choices []ApproverChoice
	}{
		{"approvalChoiceRequired", []ApproverChoice{first}},
		{"approvalChoiceRequired", []ApproverChoice{first, {"release", nil}}},
		{"approvalChoiceMismatch", []ApproverChoice{first, first}},
		{"approvalChoiceMismatch", []ApproverChoice{first, {"forged", []int64{205}}}},
		{"selfApproval", []ApproverChoice{first, {"release", []int64{201}}}},
	} {
		f.ApproverChoices = tc.choices
		path, err := ResolveApplication(ctx, d, f, branches)
		if issue := c.IssueOf(err); issue == nil || issue.Reason != tc.want || path.BranchID != "" {
			t.Errorf("%+v: got %+v %v, want %s", tc.choices, path, err, tc.want)
		}
	}
	b.Nodes[1].Condition = &Rule{Match: "any", Groups: []Group{{Match: "all", Conditions: []Predicate{{Source: "applicant", Op: "in", IDs: []int64{999}}}}}}
	f.ApproverChoices = []ApproverChoice{first, second}
	if err := ValidateDraftChoices(ctx, d, f, branches); c.IssueOf(err) == nil || c.IssueOf(err).Reason != "approvalChoiceMismatch" {
		t.Fatalf("skipped choice accepted: %v", err)
	}
	f.ApproverChoices = []ApproverChoice{first}
	if path, err := ResolveApplication(ctx, d, f, branches); err != nil || !reflect.DeepEqual(path.Nodes, want[:1]) {
		t.Fatalf("skipped node required: %+v %v", path, err)
	}
	for _, node := range []Node{
		{Selector: ApplicantChoice, Mode: "any"},
		{Selector: ApplicantChoice, NodeID: "n", Mode: "single"},
		{Selector: ApplicantChoice, NodeID: "n", Mode: "sequential"},
		{Selector: ApplicantChoice, NodeID: "n", Mode: "any", AccountID: 205},
	} {
		if validNode(node) {
			t.Fatalf("invalid choice selector accepted: %+v", node)
		}
	}
}
