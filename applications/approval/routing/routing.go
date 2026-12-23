// Package routing computes the people for one authorized template revision.
// A route is a preview of the external process, not an approval decision.
package routing

import (
	"context"
	"fmt"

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
		case b.When.DepartmentID <= 0 || b.When.OrganizationID <= 0:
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

// ResolveApplication accepts validated form values. Only the authenticated
// principal and current assignment may establish identity and organization.
func ResolveApplication(ctx context.Context, directory Directory, f Facts, branches []Branch) (Path, error) {
	actor, err := iam.Current(ctx)
	if err != nil {
		return Path{}, err
	}
	if actor.Account.ID <= 0 {
		return Path{}, contracts.Problem("forbidden")
	}
	org, parent, err := directory.Assignment(ctx, f.Department)
	if err != nil {
		return Path{}, err
	}
	if acting := actor.ActingOrganization.OrganizationID; acting != 0 && acting != org {
		return Path{}, contracts.Problem("forbidden")
	}
	if err := Validate(branches); err != nil {
		return Path{}, err
	}
	if f.Organization != 0 && f.Organization != org {
		return Path{}, contracts.Problem("forbidden")
	}
	f.Organization, f.Applicant = org, actor.Account.ID
	selected, _, err := Select(branches, f)
	if err != nil {
		return Path{}, err
	}
	return resolveBranch(ctx, directory, selected, parent, actor.Account.ID)
}

func resolveBranch(ctx context.Context, d Directory, b Branch, parent, applicant int64) (Path, error) {
	result := Path{BranchID: b.ID, BranchName: b.Name, Nodes: make([]ResolvedNode, len(b.Nodes)), CCAccountIDs: make([]int64, len(b.CC))}
	var accounts, roles []int64
	for i, n := range b.Nodes {
		result.Nodes[i] = ResolvedNode{Mode: n.Mode, NodeID: n.NodeID, Name: n.Name, Conditional: n.Condition != nil}
		if n.Selector == "iam_role" {
			roles = append(roles, n.RoleID)
			continue
		}
		ids := []int64{n.AccountID}
		if n.Selector == "supervisor_chain" {
			var err error
			ids, err = d.SupervisorChain(ctx, b.When.OrganizationID, b.When.DepartmentID, n.Levels)
			if err != nil {
				return Path{}, err
			}
			if int64(len(ids)) != n.Levels {
				return Path{}, contracts.Invalid("supervisorMissing", fmt.Sprintf("nodes[%d]", i), fmt.Sprint(len(ids)+1))
			}
		} else if n.Selector == "multi_account" {
			ids = make([]int64, len(n.Members))
			for j, m := range n.Members {
				ids[j] = m.AccountID
			}
		} else if n.Selector != "account" {
			departmentID := b.When.DepartmentID
			if n.Selector == "parent_department_manager" {
				if parent == 0 || parent == departmentID {
					return Path{}, contracts.Invalid("parentDepartment", fmt.Sprintf("nodes[%d]", i), "")
				}
				departmentID = parent
			}
			var err error
			ids, err = d.Responsible(ctx, b.When.OrganizationID, departmentID, n.Selector)
			if err != nil {
				return Path{}, err
			}
			if len(ids) == 0 {
				return Path{}, contracts.Invalid("responsibleUnavailable", fmt.Sprintf("nodes[%d]", i), "")
			}
		}
		accounts = append(accounts, ids...)
		result.Nodes[i].AccountIDs = ids
	}
	for i, cc := range b.CC {
		accounts = append(accounts, cc.AccountID)
		result.CCAccountIDs[i] = cc.AccountID
	}
	active, members, err := d.Participants(ctx, b.When.DepartmentID, b.When.OrganizationID, accounts, roles)
	if err != nil {
		return Path{}, err
	}
	// D06 has no approved replacement or automatic-decision policy. Expose
	// unresolved participants without silently dropping or replacing people.
	seen := make(map[int64]bool)
	for i, n := range b.Nodes {
		if n.Selector == "iam_role" {
			result.Nodes[i].AccountIDs = members[n.RoleID]
		}
		ids := result.Nodes[i].AccountIDs
		field := fmt.Sprintf("nodes[%d]", i)
		if len(ids) == 0 || n.Mode == "single" && len(ids) != 1 {
			return Path{}, contracts.Invalid("participantCount", field, n.Mode)
		}
		for _, id := range ids {
			if !active[id] {
				return Path{}, contracts.Invalid("inactiveParticipant", field, "")
			}
			if applicant == id {
				return Path{}, contracts.Invalid("selfApproval", field, "")
			}
			if seen[id] {
				return Path{}, contracts.Invalid("duplicateApprover", field, "")
			}
			seen[id] = true
		}
	}
	for i, id := range result.CCAccountIDs {
		if !active[id] {
			return Path{}, contracts.Invalid("inactiveParticipant", fmt.Sprintf("cc[%d]", i), "")
		}
		if seen[id] {
			return Path{}, contracts.Invalid("duplicateParticipant", fmt.Sprintf("cc[%d]", i), "")
		}
		seen[id] = true
	}
	// Both named members and reporting lines must retain their approval order.
	steps := make([]ResolvedNode, 0, len(result.Nodes))
	for index, node := range result.Nodes {
		if node.Mode != "sequential" {
			steps = append(steps, node)
			continue
		}
		for i, id := range node.AccountIDs {
			step := node
			step.Mode = "single"
			step.AccountIDs = []int64{id}
			if node.NodeID != "" || b.Nodes[index].Selector == "supervisor_chain" {
				step.Part = i + 1
				step.Parts = len(node.AccountIDs)
			}
			steps = append(steps, step)
		}
	}
	result.Nodes = steps
	return result, nil
}
