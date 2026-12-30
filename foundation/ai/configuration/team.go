package configuration

import (
	"context"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

// SubAgent is a pinned assignment in the same tenant catalog. Dependencies
// reference other assignments by version, never by editable display name.
type SubAgent struct {
	Ref         string   `json:"ref"`
	Description string   `json:"description"`
	DependsOn   []string `json:"dependsOn,omitempty"`
	AllowWrites bool     `json:"allowWrites,omitempty"`
}

// ResolveTeam loads all pinned local versions from one tenant snapshot.
func ResolveTeam(ctx context.Context, q *dbgen.Queries, tenant string, parent Agent) (map[string]Agent, error) {
	members := make(map[string]Agent, len(parent.SubAgents))
	if len(parent.SubAgents) == 0 {
		return members, nil
	}
	snapshot, err := governance.LoadAIConfiguration(ctx, q, tenant)
	if err != nil {
		return nil, err
	}
	catalog, err := readAgents(snapshot)
	if err != nil {
		return nil, err
	}
	versions := catalog.byRef()
	for _, member := range parent.SubAgents {
		agent, found := versions[member.Ref]
		if !found {
			return nil, contracts.Problem("not_found")
		}
		members[member.Ref] = agent
	}
	return members, nil
}

func (c AgentCatalog) byRef() map[string]Agent {
	versions := make(map[string]Agent, len(c.Agents))
	for _, published := range c.Agents {
		versions[published.Ref()] = published
	}
	return versions
}

func subAgentSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"ref":         contracts.Str(1, 75),
		"description": contracts.Str(1, 4000),
		"dependsOn":   contracts.Array(contracts.Str(1, 75), 0, 256),
		"allowWrites": contracts.Bool(),
	}, "ref", "description")
}

func (c AgentCatalog) prepareTeam(parent *Agent, lookup func(string, string) (registry.Entry, bool)) error {
	if len(parent.SubAgents) == 0 {
		if parent.Collaboration != "" || parent.TokenBudget != 0 {
			return contracts.Invalid("agent_team_required", "subAgents", "")
		}
		return nil
	}
	if parent.Collaboration != "dynamic" && parent.Collaboration != "workflow" {
		return contracts.Invalid("required", "collaboration", "")
	}
	versions := c.byRef()
	ids := map[string]bool{}
	names := map[string]bool{strings.ToLower(parent.displayName()): true}
	deps := make(map[string][]string, len(parent.SubAgents))
	// Draft edits must not mutate a previously published assignment.
	parent.SubAgents = slices.Clone(parent.SubAgents)
	for i, member := range parent.SubAgents {
		child, found := versions[member.Ref]
		if !found {
			return contracts.Invalid("agent_member_missing", "subAgents", "")
		}
		if child.ID == parent.ID || len(child.SubAgents) != 0 {
			return contracts.Invalid("agent_member_nested", "subAgents", "")
		}
		name := strings.ToLower(child.displayName())
		if ids[child.ID] || names[name] {
			return contracts.Invalid("agent_member_duplicate", "subAgents", "")
		}
		ids[child.ID], names[name] = true, true
		parent.SubAgents[i].Description = strings.TrimSpace(member.Description)
		if parent.SubAgents[i].Description == "" {
			return contracts.Invalid("agent_member_description", "subAgents", "")
		}
		if member.AllowWrites && !sharedWrite(*parent, child, lookup) {
			return contracts.Invalid("agent_member_write", "subAgents", "")
		}
		if len(member.DependsOn) != 0 && parent.Collaboration != "workflow" {
			return contracts.Invalid("agent_member_dependency", "subAgents", "")
		}
		parent.SubAgents[i].DependsOn = slices.Clone(member.DependsOn)
		deps[member.Ref] = member.DependsOn
	}
	return validateDependencies(deps)
}

// The published setting is only an upper bound. At execution time Gateway
// still authorizes the original principal and enforces the action's approval policy.
func sharedWrite(parent, child Agent, lookup func(string, string) (registry.Entry, bool)) bool {
	if parent.AllTools || child.AllTools || lookup == nil {
		return false
	}
	for _, ref := range child.Tools {
		if !slices.Contains(parent.Tools, ref) {
			continue
		}
		name, version, _ := strings.Cut(ref, "@")
		entry, ok := lookup(name, version)
		if ok && !entry.Definition.ReadOnly && registry.Publishable(entry.Definition) {
			return true
		}
	}
	return false
}

func validateDependencies(deps map[string][]string) error {
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(ref string) error {
		if visiting[ref] {
			return contracts.Invalid("agent_member_cycle", "subAgents", "")
		}
		if done[ref] {
			return nil
		}
		visiting[ref] = true
		seen := map[string]bool{}
		for _, dep := range deps[ref] {
			if _, ok := deps[dep]; !ok || seen[dep] {
				return contracts.Invalid("agent_member_dependency", "subAgents", "")
			}
			seen[dep] = true
			if err := visit(dep); err != nil {
				return err
			}
		}
		delete(visiting, ref)
		done[ref] = true
		return nil
	}
	for ref := range deps {
		if err := visit(ref); err != nil {
			return err
		}
	}
	return nil
}
