package routing

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	iam "horizon/foundation/system/identity"
)

type company struct {
	Chain          []int64
	Tenant         string
	OrganizationID int64
	Departments    []struct{ ID, ManagerID, ParentID int64 }
	Memberships    []struct{ AccountID, DepartmentID int64 }
	Reports        []struct{ AccountID, DepartmentID, SupervisorID int64 }
	Grants         []struct {
		RoleID, AccountID int64
		Status            string
	}
}

func (c company) SupervisorChain(ctx context.Context, org, dept, levels int64) ([]int64, error) {
	if assigned, _, err := c.Assignment(ctx, dept); err != nil || org != assigned {
		return nil, contracts.Problem("forbidden")
	}
	return c.Chain[:min(int64(len(c.Chain)), levels)], nil
}

func (c company) Assignment(ctx context.Context, departmentID int64) (int64, int64, error) {
	p, _ := iam.Current(ctx)
	for _, m := range c.Memberships {
		if p.TenantID != c.Tenant || m.AccountID != p.Account.ID || m.DepartmentID != departmentID {
			continue
		}
		for _, dept := range c.Departments {
			if dept.ID == departmentID {
				return c.OrganizationID, dept.ParentID, nil
			}
		}
	}
	return 0, 0, contracts.Problem("forbidden")
}

func (c company) Responsible(ctx context.Context, org, dept int64, relation string) ([]int64, error) {
	p, _ := iam.Current(ctx)
	if org != c.OrganizationID || p.TenantID != c.Tenant {
		return nil, contracts.Problem("forbidden")
	}
	switch relation {
	case "department_manager", "parent_department_manager":
		for _, d := range c.Departments {
			if dept == d.ID && d.ManagerID != 0 {
				return []int64{d.ManagerID}, nil
			}
		}
	case "direct_supervisor":
		var ids []int64
		for _, r := range c.Reports {
			if r.AccountID == p.Account.ID && r.DepartmentID == dept {
				ids = append(ids, r.SupervisorID)
			}
		}
		return ids, nil
	}
	return nil, nil
}

func (c company) Participants(_ context.Context, _, _ int64, accounts, roles []int64) (map[int64]bool, map[int64][]int64, error) {
	active := map[int64]bool{}
	for _, id := range accounts {
		active[id] = true
	}
	members := map[int64][]int64{}
	for _, role := range roles {
		for _, g := range c.Grants {
			if g.RoleID == role && g.Status == "active" {
				members[role] = append(members[role], g.AccountID)
				active[g.AccountID] = true
			}
		}
	}
	return active, members, nil
}

type purchase struct {
	TrustedContext struct {
		Tenant    string
		AccountID int64
	}
	Directory    []company
	PublishInput struct{ Design struct{ Branches []Branch } }
	Scenarios    []struct {
		Input    struct{ DepartmentID int64 }
		Expected Path
	}
}

func readPurchase(t *testing.T) (context.Context, purchase) {
	t.Helper()
	source, err := os.ReadFile("../../../docs/approval-center-a01/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture purchase
	if err := json.Unmarshal(source, &fixture); err != nil {
		t.Fatal(err)
	}
	p := &iam.Principal{TenantID: fixture.TrustedContext.Tenant, Account: &genidentity.AccountRecord{ID: fixture.TrustedContext.AccountID}}
	return iam.WithPrincipal(t.Context(), p), fixture
}

func TestOrganizationWideBranch(t *testing.T) {
	ctx, f := readPurchase(t)
	for i, scenario := range f.Scenarios {
		b := f.PublishInput.Design.Branches[i]
		b.When.DepartmentID = 0
		got, err := Resolve(ctx, f.Directory[0], scenario.Input.DepartmentID, []Branch{b})
		if err != nil || !reflect.DeepEqual(got, scenario.Expected) {
			t.Fatalf("assignment %d: got %+v %v, want %+v", scenario.Input.DepartmentID, got, err, scenario.Expected)
		}
		if _, _, err := Select([]Branch{b}, Facts{Department: scenario.Input.DepartmentID, Organization: b.When.OrganizationID + 1}); err == nil {
			t.Fatal("matched another organization")
		}
		if _, _, err := Select([]Branch{b, f.PublishInput.Design.Branches[i]}, Facts{Department: scenario.Input.DepartmentID, Organization: b.When.OrganizationID}); err == nil {
			t.Fatal("accepted overlapping branches")
		}
	}
}

func TestPurchaseRouting(t *testing.T) {
	ctx, f := readPurchase(t)
	branches := f.PublishInput.Design.Branches
	if err := Validate(branches); err != nil {
		t.Fatal(err)
	}
	if len(f.Scenarios) != 2 {
		t.Fatalf("want two assignment paths, got %d", len(f.Scenarios))
	}
	for _, scenario := range f.Scenarios {
		got, err := Resolve(ctx, f.Directory[0], scenario.Input.DepartmentID, branches)
		if err != nil || !reflect.DeepEqual(got, scenario.Expected) {
			t.Fatalf("got %+v %v, want %+v", got, err, scenario.Expected)
		}
	}
	if _, err := Resolve(ctx, f.Directory[1], 401, branches); contracts.Code(err) != "forbidden" {
		t.Fatalf("foreign assignment: %v", err)
	}
	var problem *genidentity.IAMProblem
	if _, err := Resolve(t.Context(), f.Directory[0], 101, branches); !errors.As(err, &problem) || problem.Code != "unauthenticated" {
		t.Fatalf("missing actor: %v", err)
	}
	actor, _ := iam.Current(ctx)
	actor.ActingOrganization.OrganizationID = 12
	if _, err := Resolve(ctx, f.Directory[0], 101, branches); contracts.Code(err) != "forbidden" {
		t.Fatalf("wrong acting organization: %v", err)
	}
}

func TestMultipleSupervisors(t *testing.T) {
	ctx, f := readPurchase(t)
	d := f.Directory[0]
	second := d.Reports[0]
	second.SupervisorID = 214
	d.Reports = append(d.Reports, second)
	branches := f.PublishInput.Design.Branches
	if _, err := Resolve(ctx, d, 102, branches); contracts.IssueOf(err) == nil || contracts.IssueOf(err).Reason != "participantCount" {
		t.Fatalf("single supervisor must be unambiguous: %v", err)
	}
}

func TestNoImplicitResolution(t *testing.T) {
	ctx, f := readPurchase(t)
	d := f.Directory[0]
	b := f.PublishInput.Design.Branches[0]
	role := b.Nodes[1]
	role.Mode = "single"
	for _, tc := range []struct {
		reason string
		nodes  []Node
	}{
		{"participantCount", []Node{role}},
		{"participantCount", []Node{{Selector: "iam_role", RoleID: 99, Scope: role.Scope, Mode: "all"}}},
		{"selfApproval", []Node{{Selector: "account", AccountID: 201, Mode: "single"}}},
		{"parentDepartment", []Node{{Selector: "parent_department_manager", Mode: "single"}}},
		{"responsibleUnavailable", []Node{{Selector: "direct_supervisor", Mode: "single"}}},
	} {
		b.Nodes = tc.nodes
		if err := Validate([]Branch{b}); err != nil {
			t.Fatal(err)
		}
		path, err := Resolve(ctx, d, 101, []Branch{b})
		if issue := contracts.IssueOf(err); issue == nil || issue.Reason != tc.reason || path.BranchID != "" {
			t.Fatalf("want %s, got %+v %v", tc.reason, path, err)
		}
	}
	other := b
	other.ID = "another"
	for reason, branches := range map[string][]Branch{"noMatchingBranch": {f.PublishInput.Design.Branches[1]}, "ambiguousBranch": {b, other}} {
		if _, err := Resolve(ctx, d, 101, branches); contracts.IssueOf(err) == nil || contracts.IssueOf(err).Reason != reason {
			t.Fatalf("want %s, got %v", reason, err)
		}
	}
}

func TestSelectorShape(t *testing.T) {
	ctx, f := readPurchase(t)
	branch := f.PublishInput.Design.Branches[0]
	for _, n := range []Node{
		{Selector: "iam_role", Mode: "any", RoleID: 27},
		{Selector: "iam_role", Mode: "single", RoleID: 27, Scope: "all_organizations"},
		{Selector: "account", Mode: "single"},
		{Selector: "department_manager", Mode: "single", AccountID: 208},
		{Selector: "manager_name", Mode: "single"},
		{Selector: "organization_manager", Mode: "single"},
		{Selector: "direct_supervisor", Mode: "auto"},
		{Selector: "direct_supervisor", Mode: "all"},
		{Selector: "supervisor_chain", Mode: "any", Levels: 2},
		{Selector: "supervisor_chain", Mode: "sequential", Levels: 2, Members: []Copy{{Selector: "account", AccountID: 207}}},
	} {
		branch.Nodes = []Node{n}
		if _, err := Resolve(ctx, f.Directory[0], 101, []Branch{branch}); contracts.IssueOf(err) == nil || contracts.IssueOf(err).Field != "branches[0].nodes[0]" {
			t.Fatalf("selector %+v: %v", n, err)
		}
	}
}

func TestSupervisorChain(t *testing.T) {
	ctx, f := readPurchase(t)
	b := f.PublishInput.Design.Branches[0]
	d := f.Directory[0]
	d.Chain = []int64{207, 206}
	match := &Rule{Match: "any", Groups: []Group{{Match: "all", Conditions: []Predicate{{Source: "applicant", Op: "in", IDs: []int64{201}}}}}}
	b.Nodes = []Node{{Selector: "supervisor_chain", Mode: "sequential", Levels: 2, NodeID: "line", Name: "Review", Condition: match}}
	path, err := Resolve(ctx, d, 101, []Branch{b})
	want := []ResolvedNode{
		{NodeID: "line", Name: "Review", Conditional: true, Part: 1, Parts: 2, Mode: "single", AccountIDs: []int64{207}},
		{NodeID: "line", Name: "Review", Conditional: true, Part: 2, Parts: 2, Mode: "single", AccountIDs: []int64{206}},
	}
	if err != nil || !reflect.DeepEqual(path.Nodes, want) || !reflect.DeepEqual(path.CCAccountIDs, []int64{208}) {
		t.Fatalf("unexpected supervisor chain: %+v, %v", path, err)
	}
	blocked := d
	blocked.Chain = []int64{201, 206}
	if path, err := Resolve(ctx, blocked, 101, []Branch{b}); contracts.IssueOf(err) == nil || contracts.IssueOf(err).Reason != "selfApproval" || path.BranchID != "" {
		t.Fatalf("self-approval: %+v %v", path, err)
	}
	overlap := d
	overlap.Chain = []int64{207, 208}
	if path, err := Resolve(ctx, overlap, 101, []Branch{b}); err != nil || len(path.Nodes) != 2 ||
		!reflect.DeepEqual(path.Nodes[1].AccountIDs, path.CCAccountIDs) {
		t.Fatalf("a supervisor can also receive a copy: %+v %v", path, err)
	}
	b.Nodes[0].Levels = 0
	if issue := contracts.IssueOf(Validate([]Branch{b})); issue == nil || issue.Reason != "supervisorLevels" {
		t.Fatalf("missing levels: %+v", issue)
	}
	b.Nodes[0].Levels = 3
	want[0].Parts, want[1].Parts = 3, 3
	if path, err = Resolve(ctx, d, 101, []Branch{b}); err != nil || !reflect.DeepEqual(path.Nodes, want) {
		t.Fatalf("a missing third level must preserve both verified supervisors: %+v %v", path, err)
	}
	b.Nodes[0].Condition = &Rule{Match: "any", Groups: []Group{{Match: "all", Conditions: []Predicate{{Source: "applicant", Op: "in", IDs: []int64{999}}}}}}
	b.Nodes = append(b.Nodes, Node{Selector: "account", Mode: "single", AccountID: 206})
	if path, err = Resolve(ctx, d, 101, []Branch{b}); err != nil || len(path.Nodes) != 1 || path.Nodes[0].AccountIDs[0] != 206 {
		t.Fatalf("a skipped chain must not require supervisors: %+v %v", path, err)
	}
}

func TestRepeatedParticipantsKeepTheirTemplatePositions(t *testing.T) {
	ctx, f := readPurchase(t)
	branch := f.PublishInput.Design.Branches[0]
	branch.Nodes = []Node{branch.Nodes[0], {Selector: "account", AccountID: 205, Mode: "single"}}
	branch.CC = append(branch.CC, Copy{Selector: "account", AccountID: 205}, branch.CC[0])
	path, err := Resolve(ctx, f.Directory[0], 101, []Branch{branch})
	if err != nil || len(path.Nodes) != 2 || !reflect.DeepEqual(path.Nodes[0].AccountIDs, []int64{205}) ||
		!reflect.DeepEqual(path.Nodes[1].AccountIDs, []int64{205}) ||
		!reflect.DeepEqual(path.CCAccountIDs, []int64{208, 205, 208}) {
		t.Fatalf("lost template approvers or copies: %+v %v", path, err)
	}
}

func TestNamedApproversInOrder(t *testing.T) {
	ctx, f := readPurchase(t)
	b := f.PublishInput.Design.Branches[0]
	b.Nodes = []Node{{Selector: "multi_account", Mode: "sequential", Members: []Copy{{Selector: "account", AccountID: 207}, {Selector: "account", AccountID: 206}}}}
	b.CC = nil
	path, err := Resolve(ctx, f.Directory[0], 101, []Branch{b})
	if err != nil || !reflect.DeepEqual(path.Nodes, []ResolvedNode{{Mode: "single", AccountIDs: []int64{207}}, {Mode: "single", AccountIDs: []int64{206}}}) {
		t.Fatalf("unexpected serial approvals %v %v", path, err)
	}
	b.Nodes[0].Mode = "all"
	path, err = Resolve(ctx, f.Directory[0], 101, []Branch{b})
	if err != nil || len(path.Nodes) != 1 || path.Nodes[0].Mode != "all" || len(path.Nodes[0].AccountIDs) != 2 {
		t.Fatalf("unexpected joint approval %v %v", path, err)
	}
}
