// Package routing computes the people for one authorized template revision.
// A route is a preview of the external process, not an approval decision.
package routing

import (
	"context"
	"fmt"
	"slices"

	"horizon/foundation/kernel/capability/contracts"
	iam "horizon/foundation/system/identity"
)

type Branch struct {
	Name      string    `json:"name,omitempty"`
	Condition *Rule     `json:"condition,omitempty"`
	ID        string    `json:"id"`
	When      Condition `json:"when"`
	Nodes     []Node    `json:"nodes"`
	CC        []Copy    `json:"cc"`
}

type Condition struct {
	OrganizationID int64 `json:"organizationId"`
	DepartmentID   int64 `json:"departmentId"`
}

type Node struct {
	NodeID    string `json:"nodeId,omitempty"`
	Name      string `json:"name,omitempty"`
	Condition *Rule  `json:"condition,omitempty"`
	Members   []Copy `json:"members,omitempty"`
	Levels    int64  `json:"levels,omitempty"`
	Selector  string `json:"selector"`
	Mode      string `json:"mode"`
	RoleID    int64  `json:"roleId,omitempty"`
	Scope     string `json:"scope,omitempty"`
	AccountID int64  `json:"accountId,omitempty"`
}

type Copy struct {
	Selector  string `json:"selector"`
	AccountID int64  `json:"accountId"`
}

type ResolvedNode struct {
	Names       []string `json:"names,omitempty"`
	NodeID      string   `json:"nodeId,omitempty"`
	Name        string   `json:"name,omitempty"`
	Conditional bool     `json:"conditional,omitempty"`
	Part        int      `json:"part,omitempty"`
	Parts       int      `json:"parts,omitempty"`
	Mode        string   `json:"mode"`
	AccountIDs  []int64  `json:"accountIds"`
}

type Path struct {
	BranchName   string         `json:"branchName,omitempty"`
	BranchID     string         `json:"branchId"`
	Nodes        []ResolvedNode `json:"nodes"`
	CCAccountIDs []int64        `json:"ccAccountIds"`
}

// Directory reads only the trusted actor's assignment and participants for the
// selected rule. Role expansion and identity validity belong to the identity
// application. Implementations must not interpret a department name as an ID.
type Directory interface {
	Assignment(ctx context.Context, departmentID int64) (organizationID, parentID int64, err error)
	Responsible(ctx context.Context, organizationID, departmentID int64, relation string) ([]int64, error)
	SupervisorChain(ctx context.Context, organizationID, departmentID, levels int64) ([]int64, error)
	Participants(ctx context.Context, departmentID int64, organizationID int64, accounts, roles []int64) (map[int64]bool, map[int64][]int64, error)
}

// Validate checks a complete design before it may be used for routing.
// Drafts may still contain empty selectors and unfinished branches.
func Validate(branches []Branch) error {
	if len(branches) == 0 {
		return contracts.Invalid("required", "branches", "")
	}
	ids := make(map[string]bool)
	for i, b := range branches {
		field := fmt.Sprintf("branches[%d]", i)
		switch {
		case b.ID == "" || ids[b.ID]:
			return contracts.Invalid("branchId", field+".id", "")
		case b.When.DepartmentID < 0 || b.When.OrganizationID <= 0:
			return contracts.Invalid("branchCondition", field+".when", "")
		case len(b.Nodes) == 0:
			return contracts.Invalid("required", field+".nodes", "")
		}
		ids[b.ID] = true
		for j, n := range b.Nodes {
			if n.Selector == "supervisor_chain" && n.Levels <= 0 {
				return contracts.Invalid("supervisorLevels", fmt.Sprintf("%s.nodes[%d].levels", field, j), "")
			}
			if !validNode(n) {
				return contracts.Invalid("participantSelector", fmt.Sprintf("%s.nodes[%d]", field, j), "")
			}
		}
		for j, cc := range b.CC {
			if cc.Selector != "account" || cc.AccountID <= 0 {
				return contracts.Invalid("participantSelector", fmt.Sprintf("%s.cc[%d]", field, j), "")
			}
		}
	}
	return nil
}

func validNode(n Node) bool {
	if n.Selector == ApplicantChoice {
		return n.NodeID != "" && (n.Mode == "any" || n.Mode == "all") && len(n.Members) == 0 && n.AccountID == 0 && n.RoleID == 0 && n.Scope == "" && n.Levels == 0
	}
	if n.Selector == "supervisor_chain" {
		return n.Mode == "sequential" && len(n.Members) == 0 && n.AccountID == 0 && n.RoleID == 0 && n.Scope == ""
	}
	if n.Selector == "multi_account" {
		if len(n.Members) == 0 || n.Mode != "any" && n.Mode != "all" && n.Mode != "sequential" {
			return false
		}
		for _, m := range n.Members {
			if m.Selector != "account" || m.AccountID <= 0 {
				return false
			}
		}
		return true
	}
	if n.Mode != "single" && n.Mode != "all" && n.Mode != "any" {
		return false
	}
	switch n.Selector {
	case "iam_role":
		return n.RoleID > 0 && n.Scope == "applicant_organization" && n.AccountID == 0
	case "account":
		return n.Mode == "single" && n.AccountID > 0 && n.RoleID == 0 && n.Scope == ""
	case "department_manager", "parent_department_manager", "direct_supervisor":
		return n.Mode == "single" && n.RoleID == 0 && n.AccountID == 0 && n.Scope == ""
	}
	return false
}

// Resolve uses the authenticated actor and a server-loaded template. Only the
// selected department comes from the applicant. The caller must authorize the
// template and re-run resolution before submitting the previewed revision.
func Resolve(ctx context.Context, directory Directory, departmentID int64, branches []Branch) (Path, error) {
	return ResolveApplication(ctx, directory, Facts{Department: departmentID}, branches)
}

// ResolveApplication returns only a fully validated route. Incomplete work in
// the form can never be used for preview or submission.
func ResolveApplication(ctx context.Context, directory Directory, f Facts, branches []Branch) (Path, error) {
	result, err := evaluate(ctx, directory, f, branches, finalRoute)
	if err != nil {
		return Path{}, err
	}
	path := Path{BranchID: result.BranchID, BranchName: result.BranchName, Nodes: make([]ResolvedNode, len(result.Nodes))}
	for i, step := range result.Nodes {
		path.Nodes[i] = step.ResolvedNode
	}
	path.CCAccountIDs = append(result.TemplateCC, result.AdditionalCC...)
	return path, nil
}

// Evaluation describes one matching branch without disclosing conditions or
// participant identifiers outside the applicant's active organization.
type Evaluation struct {
	BranchID, BranchName     string
	Nodes                    []EvaluatedNode
	TemplateCC, AdditionalCC []int64
	CCIssue                  *contracts.ValidationIssue
}

type EvaluatedNode struct {
	ResolvedNode
	Selector         string
	Step             int // Position in the published template, before condition filtering.
	Issue            *contracts.ValidationIssue
	optionalChoiceID string
	roleID           int64
}

type evaluationMode int

const (
	liveForm evaluationMode = iota
	draftSelection
	finalRoute
)

func EvaluateApplication(ctx context.Context, directory Directory, f Facts, branches []Branch) (Evaluation, error) {
	return evaluate(ctx, directory, f, branches, liveForm)
}

func evaluate(ctx context.Context, directory Directory, f Facts, branches []Branch, mode evaluationMode) (Evaluation, error) {
	actor, err := iam.Current(ctx)
	if err != nil {
		return Evaluation{}, err
	}
	if actor.Account.ID <= 0 {
		return Evaluation{}, contracts.Problem("forbidden")
	}
	org, parent, err := directory.Assignment(ctx, f.Department)
	if err != nil {
		return Evaluation{}, err
	}
	if acting := actor.ActingOrganization.OrganizationID; acting != 0 && acting != org {
		return Evaluation{}, contracts.Problem("forbidden")
	}
	if err := Validate(branches); err != nil {
		return Evaluation{}, err
	}
	if f.Organization != 0 && f.Organization != org {
		return Evaluation{}, contracts.Problem("forbidden")
	}
	f.Organization, f.Applicant = org, actor.Account.ID
	selected, indices, err := Select(branches, f)
	if err != nil {
		return Evaluation{}, err
	}
	return resolveBranch(ctx, directory, f, parent, selected, indices, mode)
}

func resolveBranch(ctx context.Context, directory Directory, f Facts, parent int64, selected Branch, indices []int, mode evaluationMode) (Evaluation, error) {
	// Always use the actual assignment, including for organization-wide branches.
	result := Evaluation{BranchID: selected.ID, BranchName: selected.Name}
	nodes := make([]EvaluatedNode, 0, len(selected.Nodes))
	var accounts, roles []int64
	var firstMissing error
	for i, n := range selected.Nodes {
		ids, err := nodeAccounts(ctx, directory, n, f, parent, i)
		step := EvaluatedNode{
			ResolvedNode: ResolvedNode{Mode: n.Mode, NodeID: n.NodeID, Name: n.Name, Conditional: n.Condition != nil, AccountIDs: ids},
			Selector:     n.Selector, Step: indices[i] + 1, roleID: n.RoleID,
		}
		if n.Selector == "iam_role" {
			roles = append(roles, n.RoleID)
		}
		if err != nil {
			step.Issue = contracts.IssueOf(err)
			if step.Issue == nil {
				return Evaluation{}, err
			}
		}
		for _, part := range step.expand(n.Levels) {
			if part.missingResponsible(parent) {
				// Legacy nodes can lack an ID, and all levels share the same
				// template ID. Identify the actual missing link independently.
				part.optionalChoiceID = "missing-" + contracts.Digest(contracts.Input{
					"branch": selected.ID, "department": f.Department, "step": part.Step, "part": part.Part,
				})
				part.Issue = nil
				if firstMissing == nil {
					firstMissing = err
				}
			} else if part.Issue != nil && mode == finalRoute {
				return Evaluation{}, err
			}
			nodes = append(nodes, part)
		}
	}
	if err := applyChoices(nodes, f.ApproverChoices, mode); err != nil {
		return Evaluation{}, err
	}
	for _, node := range nodes {
		accounts = append(accounts, node.AccountIDs...)
	}
	copyStart := len(accounts)
	for _, cc := range selected.CC {
		accounts = append(accounts, cc.AccountID)
	}
	accounts = append(accounts, f.AdditionalCcAccountIDs...)
	active, members, err := directory.Participants(ctx, f.Department, f.Organization, accounts, roles)
	if err != nil {
		return Evaluation{}, err
	}
	for i, part := range nodes {
		if part.Selector == "iam_role" {
			part.AccountIDs = members[part.roleID]
		}
		if part.optionalChoiceID != "" && len(part.AccountIDs) == 0 {
			if mode == liveForm {
				result.Nodes = append(result.Nodes, part)
			}
			continue
		}
		if part.Issue == nil {
			if err := part.check(active, f.Applicant, i); err != nil {
				if mode == finalRoute || mode == draftSelection && part.ChoiceID() != "" {
					return Evaluation{}, err
				}
				part.Issue = contracts.IssueOf(err)
				// Keep eligible members visible even if another member is invalid.
				part.AccountIDs = slices.DeleteFunc(slices.Clone(part.AccountIDs), func(id int64) bool {
					return !active[id]
				})
			}
		}
		result.Nodes = append(result.Nodes, part)
	}
	if mode == finalRoute && len(result.Nodes) == 0 && firstMissing != nil {
		return Evaluation{}, firstMissing
	}
	result.TemplateCC = make([]int64, 0, len(selected.CC))
	for i, id := range accounts[copyStart:] {
		added := i >= len(selected.CC)
		if !active[id] {
			field := fmt.Sprintf("cc[%d]", i)
			if added {
				field = fmt.Sprintf("additionalCcAccountIds[%d]", i-len(selected.CC))
			}
			err := contracts.Invalid("inactiveParticipant", field, "")
			if mode == finalRoute || mode == draftSelection && added {
				return Evaluation{}, err
			}
			if result.CCIssue == nil {
				result.CCIssue = contracts.IssueOf(err)
			}
			continue
		}
		if added {
			result.AdditionalCC = append(result.AdditionalCC, id)
		} else {
			result.TemplateCC = append(result.TemplateCC, id)
		}
	}
	return result, nil
}

func (step EvaluatedNode) missingResponsible(parent int64) bool {
	if step.Issue == nil {
		return false
	}
	switch step.Selector {
	case "supervisor_chain":
		return step.Issue.Reason == "supervisorMissing"
	case "parent_department_manager":
		return step.Issue.Reason == "responsibleUnavailable" || parent == 0 && step.Issue.Reason == "parentDepartment"
	case "direct_supervisor", "department_manager":
		return step.Issue.Reason == "responsibleUnavailable"
	}
	return false
}

func nodeAccounts(ctx context.Context, d Directory, n Node, f Facts, parent int64, index int) ([]int64, error) {
	field := fmt.Sprintf("nodes[%d]", index)
	switch n.Selector {
	case ApplicantChoice, "iam_role":
		return nil, nil
	case "supervisor_chain":
		ids, err := d.SupervisorChain(ctx, f.Organization, f.Department, n.Levels)
		if err != nil {
			return ids, err
		}
		if int64(len(ids)) != n.Levels {
			return ids, contracts.Invalid("supervisorMissing", field, fmt.Sprint(len(ids)+1))
		}
		return ids, nil
	case "multi_account":
		ids := make([]int64, len(n.Members))
		for j, m := range n.Members {
			ids[j] = m.AccountID
		}
		return ids, nil
	case "account":
		return []int64{n.AccountID}, nil
	default:
		departmentID := f.Department
		if n.Selector == "parent_department_manager" {
			if parent == 0 || parent == departmentID {
				return nil, contracts.Invalid("parentDepartment", field, "")
			}
			departmentID = parent
		}
		ids, err := d.Responsible(ctx, f.Organization, departmentID, n.Selector)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, contracts.Invalid("responsibleUnavailable", field, "")
		}
		return ids, nil
	}
}

// Keep earlier supervisors visible when the next level is missing or cyclic.
func (step EvaluatedNode) expand(levels int64) []EvaluatedNode {
	if step.Mode != "sequential" {
		return []EvaluatedNode{step}
	}
	parts := make([]EvaluatedNode, 0, len(step.AccountIDs)+1)
	step.Mode = "single"
	if step.Selector == "supervisor_chain" {
		step.Parts = int(levels)
	} else if step.NodeID != "" {
		step.Parts = len(step.AccountIDs)
	}
	for i, id := range step.AccountIDs {
		part := step
		part.Issue = nil
		part.AccountIDs = []int64{id}
		if part.Parts > 0 {
			part.Part = i + 1
		}
		parts = append(parts, part)
	}
	if step.Issue != nil {
		if step.Issue.Reason == "supervisorMissing" || step.Issue.Reason == "supervisorCycle" {
			step.Part = len(parts) + 1
		}
		step.AccountIDs = nil
		parts = append(parts, step)
	}
	return parts
}

func (step EvaluatedNode) check(active map[int64]bool, applicant int64, index int) error {
	field := fmt.Sprintf("nodes[%d]", index)
	if step.Selector == ApplicantChoice && len(step.AccountIDs) == 0 {
		// Allowed only for draft evaluation. Final resolution requires every
		// active choice to have been supplied by the applicant.
		return nil
	}
	if len(step.AccountIDs) == 0 || step.Mode == "single" && len(step.AccountIDs) != 1 {
		return contracts.Invalid("participantCount", field, step.Mode)
	}
	return checkApprovers(step.AccountIDs, active, applicant, field)
}
