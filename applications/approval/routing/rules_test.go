package routing

import (
	"slices"
	"testing"
)

func TestResolveApplicationUsesAuthenticatedApplicant(t *testing.T) {
	ctx, fixture := readPurchase(t)
	b := fixture.PublishInput.Design.Branches[0]
	b.Name = "Standard"
	b.CC = nil
	b.Nodes = []Node{
		{Name: "First", Selector: "account", AccountID: 207, Mode: "single"},
		{Name: "Missing", Selector: "account", AccountID: 999999, Mode: "single", Condition: &Rule{Match: "any", Groups: []Group{{Match: "all", Conditions: []Predicate{{Source: "applicant", Op: "in", IDs: []int64{999999}}}}}}},
	}
	path, err := ResolveApplication(ctx, fixture.Directory[0], Facts{Department: 101, Applicant: 999999}, []Branch{b})
	if err != nil || path.BranchName != b.Name || len(path.Nodes) != 1 || path.Nodes[0].Name != "First" {
		t.Fatalf("unexpected route: %+v %v", path, err)
	}
}

func TestDateTimeConditionsUseWallClockMinutes(t *testing.T) {
	const start, at, end = "2026-12-26T23:59", "2026-12-27T00:00", "2026-12-27T00:05"
	f := Facts{Organization: 1, Fields: map[string]Field{"when": {Kind: "datetime"}}, Values: map[string]any{"when": at}}
	rule := func(op string, values ...string) *Rule {
		p := Predicate{Source: "field", Field: "when", Op: op, Values: values}
		return &Rule{Match: "all", Groups: []Group{{Match: "all", Conditions: []Predicate{p}}}}
	}
	for _, tc := range []struct {
		op     string
		values []string
		want   bool
	}{
		{"eq", []string{at}, true}, {"ne", []string{end}, true},
		{"gt", []string{start}, true}, {"gte", []string{at}, true},
		{"lt", []string{end}, true}, {"lte", []string{start}, false},
		{"between", []string{start, at}, true}, {"between", []string{at, end}, true},
		{"between", []string{"2026-12-27T00:01", end}, false},
		{"empty", nil, false}, {"filled", nil, true},
	} {
		r := rule(tc.op, tc.values...)
		if err := r.Validate("requiredWhen", "reason", f.Fields, nil); err != nil || r.Matches(f) != tc.want {
			t.Errorf("unexpected %s %v: %v", tc.op, tc.values, err)
		}
	}
	for _, r := range []*Rule{
		rule("between", end, start), rule("between", start), rule("contains", at),
		rule("eq", "2026-12-27"), rule("eq", "2026-02-29T12:34"), rule("eq", "2026-12-27T24:00"),
		rule("eq", at+":01"), rule("eq", at+"Z"), rule("eq", at+"+08:00"),
	} {
		if err := r.Validate("condition", "", f.Fields, nil); err == nil {
			t.Errorf("invalid datetime condition accepted: %+v", r)
		}
	}
	branches := []Branch{
		{ID: "before", When: Condition{OrganizationID: 1}, Condition: rule("lt", at), Nodes: []Node{{Name: "first"}}},
		{ID: "after", When: Condition{OrganizationID: 1}, Condition: rule("gte", at), Nodes: []Node{{Name: "first"}, {Name: "second", Condition: rule("gte", end)}}},
	}
	for _, tc := range []struct {
		when, branch string
		indices      []int
	}{{start, "before", []int{0}}, {at, "after", []int{0}}, {end, "after", []int{0, 1}}} {
		f.Values["when"] = tc.when
		b, indices, err := Select(branches, f)
		if err != nil || b.ID != tc.branch || !slices.Equal(indices, tc.indices) {
			t.Errorf("route at %s: %s %v %v", tc.when, b.ID, indices, err)
		}
	}
}

func TestLeaveRoutingExamples(t *testing.T) {
	group := func(p ...Predicate) Group { return Group{Match: "all", Conditions: p} }
	anyGroup := func(g ...Group) *Rule { return &Rule{Match: "any", Groups: g} }
	days := func(op, n string) Predicate {
		return Predicate{Source: "field", Field: "days", Op: op, Values: []string{n}}
	}
	list := Predicate{Source: "applicant", Op: "in", IDs: []int64{7, 8}}
	rest := list
	rest.Op = "notIn"
	sick := Predicate{Source: "field", Field: "kind", Op: "eq", Values: []string{"sick"}}
	ops := Predicate{Source: "field", Field: "handover", Op: "some", Values: []string{"shift", "site"}}
	proof := anyGroup(group(days("gt", "3")))
	nodes := []Node{{Name: "first"}, {Name: "department", Condition: anyGroup(group(days("gte", "3")))}, {Name: "ops", Condition: anyGroup(group(ops))}, {Name: "HR", Condition: anyGroup(group(sick, days("gte", "2")), group(list, days("gte", "5")))}}
	when := Condition{OrganizationID: 1, DepartmentID: 2}
	branches := []Branch{{ID: "project", When: when, Condition: anyGroup(group(list)), Nodes: nodes}, {ID: "regular", When: when, Condition: anyGroup(group(rest)), Nodes: nodes}}
	for _, tc := range []struct {
		applicant  int64
		days, kind string
		handover   []any
		branch     string
		steps      []int
		proof      bool
	}{
		{6, "2.5", "annual", []any{"docs"}, "regular", []int{0}, false},
		{6, "3", "annual", nil, "regular", []int{0, 1}, false},
		{6, "3.5", "annual", nil, "regular", []int{0, 1}, true},
		{7, "2", "sick", nil, "project", []int{0, 3}, false},
		{8, "3", "personal", []any{"shift", "site"}, "project", []int{0, 1, 2}, false},
		{7, "5", "sick", []any{"site"}, "project", []int{0, 1, 2, 3}, true},
	} {
		f := Facts{Applicant: tc.applicant, Department: 2, Organization: 1, Values: map[string]any{"days": tc.days, "kind": tc.kind, "handover": tc.handover}, Fields: map[string]Field{"days": {Kind: "number"}, "kind": {Kind: "single"}, "handover": {Kind: "multi"}}}
		b, steps, err := Select(branches, f)
		if err != nil || b.ID != tc.branch || !slices.Equal(steps, tc.steps) || proof.Matches(f) != tc.proof {
			t.Errorf("%+v got %s %v proof=%v err=%v", tc, b.ID, steps, proof.Matches(f), err)
		}
	}
}

func TestRuleGroupsAndRoutes(t *testing.T) {
	facts := Facts{Organization: 1, Department: 2, Applicant: 3, Fields: map[string]Field{"days": {Kind: "number"}, "kind": {Kind: "single", Options: []string{"sick", "other"}}, "tags": {Kind: "multi", Options: []string{"a", "b", "c"}}}, Values: map[string]any{"days": "3.0", "kind": "sick", "tags": []any{"b", "a", "c"}}}
	rule := func(op string, vals ...string) *Rule {
		return &Rule{Match: "all", Groups: []Group{{Match: "any", Conditions: []Predicate{{Source: "field", Field: "days", Op: op, Values: vals}}}}}
	}
	refs := map[string][]int64{}
	for _, tc := range []struct {
		op   string
		args []string
		hit  bool
	}{
		{"gt", []string{"3"}, false}, {"gte", []string{"3"}, true}, {"between", []string{"0", "3"}, true}, {"lt", []string{"3.00000000000001"}, true}, {"lte", []string{"2.9"}, false}, {"ne", []string{"3.00"}, false},
	} {
		r := rule(tc.op, tc.args...)
		if err := r.Validate("rule", "", facts.Fields, refs); err != nil || r.Matches(facts) != tc.hit {
			t.Errorf("%s: %v", tc.op, err)
		}
	}
	for _, r := range []*Rule{rule("between", "4", "3"), rule("gt", "invalid"), rule("contains", "3"), {Match: "all"}} {
		if r.Validate("rule", "", facts.Fields, refs) == nil {
			t.Fatal("invalid rule accepted")
		}
	}
	for op, want := range map[string]bool{"exact": false, "every": true, "some": true, "none": false} {
		p := Predicate{Source: "field", Field: "tags", Op: op, Values: []string{"a", "b"}}
		if !p.valid("", facts.Fields) || p.matches(facts) != want {
			t.Error(op)
		}
	}
	guard := rule("gte", "3")
	guard.Match = "any"
	guard.Groups[0].Match = "all"
	guard.Groups[0].Conditions = append(guard.Groups[0].Conditions, Predicate{Source: "field", Field: "kind", Op: "eq", Values: []string{"sick"}})
	guard.Groups = append(guard.Groups, Group{Match: "all", Conditions: []Predicate{{Source: "applicant", Op: "in", IDs: []int64{3, 4}}}})
	if err := guard.Validate("node", "", facts.Fields, refs); err != nil {
		t.Fatal(err)
	}
	b := Branch{ID: "x", When: Condition{OrganizationID: 1, DepartmentID: 2}, Nodes: []Node{{Name: "a", Condition: guard}, {Name: "b", Condition: rule("gt", "3")}}}
	selected, indices, err := Select([]Branch{b}, facts)
	if err != nil || !slices.Equal(indices, []int{0}) || len(selected.Nodes) != 1 || len(b.Nodes) != 2 {
		t.Fatalf("wrong steps %v %v", indices, err)
	}
	if _, _, err := Select([]Branch{b, b}, facts); err == nil {
		t.Fatal("overlap")
	}
	delete(facts.Values, "days")
	if rule("ne", "3").Matches(facts) || !guard.Matches(facts) {
		t.Fatal("empty or applicant fallback")
	}
	facts.Applicant = 8
	if _, _, err := Select([]Branch{b}, facts); err == nil {
		t.Fatal("empty path")
	}
	facts.Values["days"] = float64(0)
	if !rule("eq", "0").Matches(facts) {
		t.Fatal("zero treated as empty")
	}
}
