package routing

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
)

var Decimal = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// DateTimeLayout is the wall clock entered in the workspace, before channel conversion.
const DateTimeLayout = "2006-01-02T15:04"

type Rule struct {
	Match  string  `json:"match"`
	Groups []Group `json:"groups"`
}
type Group struct {
	Match      string      `json:"match"`
	Conditions []Predicate `json:"conditions"`
}
type Predicate struct {
	Source string   `json:"source"`
	Field  string   `json:"field,omitempty"`
	Op     string   `json:"op"`
	Values []string `json:"values,omitempty"`
	IDs    []int64  `json:"ids,omitempty"`
}

type Facts struct {
	Applicant, Department, Organization int64
	Values                              map[string]any
	Fields                              map[string]Field
	ApproverChoices                     []ApproverChoice
	AdditionalCcAccountIDs              []int64
}
type Field struct {
	Kind    string
	Options []string
}

func (r *Rule) Validate(path, target string, fields map[string]Field, refs map[string][]int64) error {
	if r == nil {
		return nil
	}
	valid := func(m string) bool { return m == "any" || m == "all" }
	if !valid(r.Match) || len(r.Groups) == 0 {
		return c.Invalid("approvalRule", path, "")
	}
	for i, g := range r.Groups {
		gp := fmt.Sprintf("%s.groups[%d]", path, i)
		if !valid(g.Match) || len(g.Conditions) == 0 {
			return c.Invalid("approvalRule", gp, "")
		}
		for j, p := range g.Conditions {
			if !p.valid(target, fields) {
				return c.Invalid("approvalRule", fmt.Sprintf("%s.conditions[%d]", gp, j), "")
			}
			if len(p.IDs) > 0 {
				refs[p.Source] = append(refs[p.Source], p.IDs...)
			}
		}
	}
	return nil
}

func (p Predicate) valid(target string, fields map[string]Field) bool {
	v := p.Values
	if p.Source != "field" {
		if p.Field != "" || len(v) > 0 || len(p.IDs) == 0 || (p.Op != "in" && p.Op != "notIn") {
			return false
		}
		for _, id := range p.IDs {
			if id <= 0 {
				return false
			}
		}
		return p.Source == "applicant" || p.Source == "department" || p.Source == "organization"
	}
	f, ok := fields[p.Field]
	if !ok || p.Field == target || len(p.IDs) > 0 {
		return false
	}
	if p.Op == "empty" || p.Op == "filled" {
		return len(v) == 0
	}
	if len(v) == 0 {
		return false
	}
	switch f.Kind {
	case "text", "textarea":
		return len(v) == 1 && strings.TrimSpace(v[0]) != "" && slices.Contains([]string{"eq", "ne", "contains", "excludes"}, p.Op)
	case "number", "money", "date", "datetime":
		if p.Op == "between" {
			if len(v) != 2 {
				return false
			}
		} else if len(v) != 1 || !slices.Contains([]string{"eq", "ne", "lt", "lte", "gt", "gte"}, p.Op) {
			return false
		}
		for _, s := range v {
			if f.Kind == "date" || f.Kind == "datetime" {
				layout := time.DateOnly
				if f.Kind == "datetime" {
					layout = DateTimeLayout
				}
				if _, err := time.Parse(layout, s); err != nil {
					return false
				}
			} else if !Decimal.MatchString(s) {
				return false
			}
		}
		return len(v) == 1 || compare(f.Kind, v[0], v[1]) <= 0
	case "single", "multi":
		for _, s := range v {
			if !slices.Contains(f.Options, s) {
				return false
			}
		}
		if f.Kind == "single" {
			return p.Op == "in" || p.Op == "notIn" || len(v) == 1 && (p.Op == "eq" || p.Op == "ne")
		}
		return slices.Contains([]string{"some", "every", "none", "exact"}, p.Op)
	}
	return false
}

// Both operands have passed the field grammar. Compare local minutes without a zone shift.
func compare(kind, a, b string) int {
	switch kind {
	case "date":
		return strings.Compare(a, b)
	case "datetime":
		left, _ := time.Parse(DateTimeLayout, a)
		right, _ := time.Parse(DateTimeLayout, b)
		return left.Compare(right)
	}
	left, _ := new(big.Rat).SetString(a)
	right, _ := new(big.Rat).SetString(b)
	return left.Cmp(right)
}

func Empty(raw any) bool {
	switch v := raw.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	}
	return false
}

func (p Predicate) matches(f Facts) bool {
	if p.Source != "field" {
		id := f.Applicant
		switch p.Source {
		case "department":
			id = f.Department
		case "organization":
			id = f.Organization
		}
		return id > 0 && slices.Contains(p.IDs, id) == (p.Op == "in")
	}
	raw := f.Values[p.Field]
	if Empty(raw) {
		return p.Op == "empty"
	}
	if p.Op == "filled" {
		return true
	}
	if p.Op == "empty" {
		return false
	}
	kind := f.Fields[p.Field].Kind
	v := p.Values
	if kind == "multi" {
		selected := raw.([]any)
		every, some, subset := true, false, true
		for _, s := range v {
			hit := slices.Contains(selected, any(s))
			every = every && hit
			some = some || hit
		}
		for _, s := range selected {
			subset = subset && slices.Contains(v, s.(string))
		}
		switch p.Op {
		case "every":
			return every
		case "some":
			return some
		case "none":
			return !some
		case "exact":
			return every && subset
		}
	}
	s := fmt.Sprint(raw)
	if n, ok := raw.(float64); ok {
		s = strconv.FormatFloat(n, 'f', -1, 64)
	}
	if kind == "text" || kind == "textarea" || kind == "single" {
		switch p.Op {
		case "eq", "in":
			return slices.Contains(v, s)
		case "ne", "notIn":
			return !slices.Contains(v, s)
		case "contains":
			return strings.Contains(s, v[0])
		case "excludes":
			return !strings.Contains(s, v[0])
		}
	}
	n := compare(kind, s, v[0])
	switch p.Op {
	case "eq":
		return n == 0
	case "ne":
		return n != 0
	case "gt":
		return n > 0
	case "gte":
		return n >= 0
	case "lt":
		return n < 0
	case "lte":
		return n <= 0
	case "between":
		return n >= 0 && compare(kind, s, v[1]) <= 0
	}
	return false
}

func (r *Rule) Matches(f Facts) bool {
	if r == nil {
		return true
	}
	for _, g := range r.Groups {
		hit := g.Match == "all"
		for _, p := range g.Conditions {
			if p.matches(f) != hit {
				hit = !hit
				break
			}
		}
		if hit == (r.Match == "any") {
			return hit
		}
	}
	return r.Match == "all"
}

// Select evaluates only the authorized assignment. Participant lookup runs after filtering.
func Select(branches []Branch, f Facts) (Branch, []int, error) {
	var selected *Branch
	for i := range branches {
		b := &branches[i]
		if b.When.OrganizationID != f.Organization || (b.When.DepartmentID != 0 && b.When.DepartmentID != f.Department) || !b.Condition.Matches(f) {
			continue
		}
		if selected != nil {
			return Branch{}, nil, c.Invalid("ambiguousBranch", "departmentId", "")
		}
		selected = b
	}
	if selected == nil {
		return Branch{}, nil, c.Invalid("noMatchingBranch", "departmentId", "")
	}
	result := *selected
	result.Nodes = nil
	indices := []int{}
	for i, node := range selected.Nodes {
		if node.Condition.Matches(f) {
			result.Nodes = append(result.Nodes, node)
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 {
		return Branch{}, nil, c.Invalid("emptyApprovalPath", "nodes", "")
	}
	return result, indices, nil
}
