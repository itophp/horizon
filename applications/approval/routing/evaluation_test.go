package routing

import (
	"context"
	"reflect"
	"slices"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestEvaluatePartialRoute(t *testing.T) {
	ctx, fixture := readPurchase(t)
	b := fixture.PublishInput.Design.Branches[0]
	b.When.DepartmentID = 0
	b.Nodes = []Node{
		{Selector: "supervisor_chain", NodeID: "line", Levels: 2, Mode: "sequential"},
		{Selector: ApplicantChoice, NodeID: "peers", Mode: "all"},
		{Selector: "department_manager", Mode: "single"},
	}
	branches := []Branch{b}
	d := fixture.Directory[0]
	d.Chain = []int64{206}
	f := Facts{Department: 101, AdditionalCcAccountIDs: []int64{209}}
	form, err := EvaluateApplication(ctx, d, f, branches)
	if err != nil || len(form.Nodes) != 4 || !slices.Equal(form.TemplateCC, []int64{208}) || !slices.Equal(form.AdditionalCC, []int64{209}) {
		t.Fatalf("incomplete route: %+v %v", form, err)
	}
	first, missing, choice, fixed := form.Nodes[0], form.Nodes[1], form.Nodes[2], form.Nodes[3]
	if first.Part != 1 || first.Parts != 2 || !slices.Equal(first.AccountIDs, []int64{206}) || first.Issue != nil ||
		first.ChoiceID() != "" || missing.Part != 2 || missing.Parts != 2 || missing.Issue != nil || missing.ChoiceID() == "" || len(missing.AccountIDs) != 0 ||
		choice.Issue != nil || choice.Selector != ApplicantChoice || choice.Step != 2 || len(choice.AccountIDs) != 0 ||
		!slices.Equal(fixed.AccountIDs, []int64{205}) {
		t.Fatalf("lost a level, choice, or later fixed approver: %+v", form.Nodes)
	}
	if err := ValidateDraftChoices(ctx, d, f, branches); err != nil {
		t.Fatalf("incomplete form cannot be saved: %v", err)
	}
	if path, err := ResolveApplication(ctx, d, f, branches); c.IssueOf(err) == nil || c.IssueOf(err).Reason != "approvalChoiceRequired" || path.BranchID != "" {
		t.Fatalf("incomplete route accepted: %+v %v", path, err)
	}
	d.Chain = append(d.Chain, 207)
	f.ApproverChoices = []ApproverChoice{{NodeID: "peers", AccountIDs: []int64{211}}}
	form, err = EvaluateApplication(ctx, d, f, branches)
	if err != nil {
		t.Fatal(err)
	}
	final, err := ResolveApplication(ctx, d, f, branches)
	if err != nil || len(final.Nodes) != len(form.Nodes) || !slices.Equal(final.CCAccountIDs, []int64{208, 209}) {
		t.Fatalf("complete route: %+v %v", final, err)
	}
	for i, n := range form.Nodes {
		if n.Issue != nil || !reflect.DeepEqual(n.ResolvedNode, final.Nodes[i]) {
			t.Fatalf("node %d disagrees with final route: %+v %+v", i, n, final.Nodes[i])
		}
	}
}

func TestMissingResponsibleIsOptionalOnlyWhileMissing(t *testing.T) {
	ctx, fixture := readPurchase(t)
	b := fixture.PublishInput.Design.Branches[0]
	b.When.DepartmentID = 0
	b.Nodes = []Node{
		{Selector: "department_manager", Mode: "single"}, // No node ID in legacy templates.
		{Selector: "direct_supervisor", Mode: "single", NodeID: "lead"},
		{Selector: "parent_department_manager", Mode: "single"},
		{Selector: "account", Mode: "single", AccountID: 206},
	}
	branches := []Branch{b}
	d := restrictedDirectory{fixture.Directory[0]}
	d.Departments[0].ManagerID = 0
	f := Facts{Department: 101}
	form, err := EvaluateApplication(ctx, d, f, branches)
	if err != nil || len(form.Nodes) != 4 {
		t.Fatalf("missing assignments: %+v %v", form, err)
	}
	for _, node := range form.Nodes[:3] {
		if node.Issue != nil || node.ChoiceID() == "" || node.Mode != "single" || len(node.AccountIDs) != 0 {
			t.Fatalf("not an optional selection: %+v", node)
		}
	}
	if path, err := ResolveApplication(ctx, d, f, branches); err != nil || len(path.Nodes) != 1 || !slices.Equal(path.Nodes[0].AccountIDs, []int64{206}) {
		t.Fatalf("unexpected default path: %+v %v", path, err)
	}
	id := form.Nodes[0].ChoiceID()
	for _, tc := range []struct {
		ids    []int64
		reason string
	}{
		{[]int64{207, 209}, "participantCount"},
		{[]int64{9999}, "inactiveParticipant"},
		{[]int64{201}, "selfApproval"},
	} {
		f.ApproverChoices = []ApproverChoice{{NodeID: id, AccountIDs: tc.ids}}
		path, err := ResolveApplication(ctx, d, f, branches)
		if issue := c.IssueOf(err); issue == nil || issue.Reason != tc.reason || len(path.Nodes) != 0 {
			t.Errorf("accepted invalid replacement %v: %+v %v", tc, path, err)
		}
	}
	f.ApproverChoices = []ApproverChoice{{NodeID: id, AccountIDs: []int64{207}}}
	if path, err := ResolveApplication(ctx, d, f, branches); err != nil || len(path.Nodes) != 2 ||
		!slices.Equal(path.Nodes[0].AccountIDs, []int64{207}) || path.Nodes[0].NodeID != "" || !slices.Equal(path.Nodes[1].AccountIDs, []int64{206}) {
		t.Fatalf("manual and fixed order: %+v %v", path, err)
	}
	d.Departments[0].ManagerID = 205
	if err := ValidateDraftChoices(ctx, d, f, branches); c.IssueOf(err) == nil || c.IssueOf(err).Reason != "approvalChoiceMismatch" {
		t.Fatalf("manual selection overrode the assigned manager: %v", err)
	}
	d.Departments[0].ManagerID = 9999
	f.ApproverChoices = nil
	if form, err := EvaluateApplication(ctx, d, f, branches); err != nil || form.Nodes[0].ChoiceID() != "" || form.Nodes[0].Issue == nil || form.Nodes[0].Issue.Reason != "inactiveParticipant" {
		t.Fatalf("a restricted manager was treated as missing: %+v %v", form, err)
	}
}

func TestEvaluateChangedRoute(t *testing.T) {
	ctx, fixture := readPurchase(t)
	d := fixture.Directory[0]
	branches := fixture.PublishInput.Design.Branches
	branches[0].Nodes = []Node{{Selector: ApplicantChoice, NodeID: "legacy", Mode: "any"}}
	f := Facts{Department: 102, Applicant: 9999, ApproverChoices: []ApproverChoice{{NodeID: "legacy", AccountIDs: []int64{9999}}}}
	form, err := EvaluateApplication(ctx, d, f, branches)
	expected := fixture.Scenarios[1].Expected
	if err != nil || form.BranchID != expected.BranchID || !slices.Equal(form.TemplateCC, expected.CCAccountIDs) ||
		len(form.Nodes) != len(expected.Nodes) || !slices.Equal(form.Nodes[0].AccountIDs, expected.Nodes[0].AccountIDs) {
		t.Fatalf("used a stale branch, choice or identity: %+v %v", form, err)
	}
	if err := ValidateDraftChoices(ctx, d, f, branches); c.IssueOf(err) == nil || c.IssueOf(err).Reason != "approvalChoiceMismatch" {
		t.Fatalf("persisted a stale choice: %v", err)
	}
	f.Organization = 12
	if route, err := EvaluateApplication(ctx, d, f, branches); c.Code(err) != "forbidden" || len(route.Nodes)+len(route.TemplateCC) != 0 {
		t.Fatalf("exposed another organization: %+v %v", route, err)
	}
}

func TestRouteWithoutCopies(t *testing.T) {
	ctx, fixture := readPurchase(t)
	b := fixture.PublishInput.Design.Branches[0]
	b.CC = nil
	path, err := Resolve(ctx, fixture.Directory[0], 101, []Branch{b})
	if err != nil || path.CCAccountIDs == nil || len(path.CCAccountIDs) != 0 {
		t.Fatalf("preview requires an empty array for copies: %+v %v", path, err)
	}
}

type cyclicSupervisors struct{ company }

func (d cyclicSupervisors) SupervisorChain(context.Context, int64, int64, int64) ([]int64, error) {
	return []int64{206}, c.Invalid("supervisorCycle", "nodes", "2")
}

func TestCyclePreservesEarlierStepsOnlyInLiveForm(t *testing.T) {
	ctx, fixture := readPurchase(t)
	b := fixture.PublishInput.Design.Branches[0]
	b.Nodes = []Node{{Selector: "supervisor_chain", NodeID: "reporting", Levels: 2, Mode: "sequential"}}
	d := cyclicSupervisors{fixture.Directory[0]}
	f := Facts{Department: 101}
	route, err := EvaluateApplication(ctx, d, f, []Branch{b})
	if err != nil || len(route.Nodes) != 2 || !slices.Equal(route.Nodes[0].AccountIDs, []int64{206}) ||
		route.Nodes[1].Part != 2 || route.Nodes[1].Issue == nil || route.Nodes[1].Issue.Reason != "supervisorCycle" {
		t.Fatalf("cycle was shown at the wrong step: %+v %v", route, err)
	}
	if path, err := ResolveApplication(ctx, d, f, []Branch{b}); c.IssueOf(err) == nil || c.IssueOf(err).Reason != "supervisorCycle" || len(path.Nodes) != 0 {
		t.Fatalf("cyclic approval was accepted: %+v %v", path, err)
	}
}

type restrictedDirectory struct{ company }

func (d restrictedDirectory) Participants(ctx context.Context, dept, org int64, accounts, roles []int64) (map[int64]bool, map[int64][]int64, error) {
	active, members, err := d.company.Participants(ctx, dept, org, accounts, roles)
	delete(active, 9999)
	return active, members, err
}

func TestAppendedCopiesPreserveAuthorizedOccurrences(t *testing.T) {
	ctx, fixture := readPurchase(t)
	d := restrictedDirectory{fixture.Directory[0]}
	b := fixture.PublishInput.Design.Branches[0]
	b.Nodes = append(b.Nodes, Node{Selector: ApplicantChoice, NodeID: "peer", Mode: "all"})
	branches := []Branch{b}
	f := Facts{Department: 101, ApproverChoices: []ApproverChoice{{NodeID: "peer", AccountIDs: []int64{211}}}}
	// Manager, role member, selected approver, preset copy, repeat, and applicant.
	f.AdditionalCcAccountIDs = []int64{205, 206, 211, 208, 209, 209, 201}
	form, err := EvaluateApplication(ctx, d, f, branches)
	if err != nil || form.CCIssue != nil || !slices.Equal(form.AdditionalCC, f.AdditionalCcAccountIDs) {
		t.Fatalf("live copies: %+v %v", form, err)
	}
	if err := ValidateDraftChoices(ctx, d, f, branches); err != nil {
		t.Fatalf("draft copies: %v", err)
	}
	if path, err := ResolveApplication(ctx, d, f, branches); err != nil || !slices.Equal(path.CCAccountIDs, append([]int64{208}, f.AdditionalCcAccountIDs...)) {
		t.Fatalf("final copies: %+v %v", path, err)
	}
	f.AdditionalCcAccountIDs = []int64{9999}
	form, err = EvaluateApplication(ctx, d, f, branches)
	if err != nil || form.CCIssue == nil || form.CCIssue.Reason != "inactiveParticipant" || slices.Contains(form.AdditionalCC, 9999) {
		t.Errorf("invalid live copy: %+v %v", form, err)
	}
	if err := ValidateDraftChoices(ctx, d, f, branches); c.IssueOf(err) == nil || c.IssueOf(err).Reason != "inactiveParticipant" {
		t.Errorf("invalid draft copy: %v", err)
	}
	if path, err := ResolveApplication(ctx, d, f, branches); c.IssueOf(err) == nil || c.IssueOf(err).Reason != "inactiveParticipant" || path.BranchID != "" {
		t.Errorf("invalid final copy: %+v %v", path, err)
	}
}
