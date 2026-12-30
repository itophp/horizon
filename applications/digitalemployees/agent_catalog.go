package digitalemployees

import (
	"context"
	"slices"

	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// AgentRef is the only part of a published profile shared with a post or run.
type AgentRef struct {
	Ref  string `json:"ref"`
	Name string `json:"name"`
}

func agentRef(a configuration.Agent) AgentRef {
	name := a.Name
	if name == "" {
		name = a.ID
	}
	return AgentRef{Ref: a.Ref(), Name: name}
}

// A post supplies its own execution plan. Runtime agents support workspace
// context. A published all-tools profile is still bound by the post's pins.
func postAgent(a configuration.Agent) bool {
	return !a.SceneOnly && (len(a.ContextSources) == 0 || slices.Equal(a.ContextSources, []string{"workspace"})) &&
		a.Collaboration == "" && len(a.SubAgents) == 0 && a.TokenBudget == 0
}

// Use the platform's batch resolver to read every version from one tenant
// snapshot, without loading the full AI configuration once per option.
func agentProfiles(ctx context.Context, q *dbgen.Queries, tenant string, refs []string) (map[string]configuration.Agent, error) {
	members := make([]configuration.SubAgent, len(refs))
	for i, ref := range refs {
		members[i].Ref = ref
	}
	return configuration.ResolveTeam(ctx, q, tenant, configuration.Agent{SubAgents: members})
}

func agentCatalog(ctx context.Context, q *dbgen.Queries, tenant string) ([]AgentRef, error) {
	options, err := configuration.PublishedAgents(ctx, q, tenant)
	if err != nil {
		return nil, err
	}
	refs := make([]string, len(options))
	for i, option := range options {
		refs[i] = option.Ref
	}
	profiles, err := agentProfiles(ctx, q, tenant, refs)
	if err != nil {
		return nil, err
	}
	items := make([]AgentRef, 0, len(options))
	for _, ref := range refs {
		if a := profiles[ref]; postAgent(a) {
			items = append(items, agentRef(a))
		}
	}
	return items, nil
}

func resolvePostAgents(ctx context.Context, q *dbgen.Queries, tenant string, c PostConfig) ([]AgentRef, error) {
	profiles, err := agentProfiles(ctx, q, tenant, c.Agents)
	if err != nil {
		return nil, err
	}
	agents := make([]AgentRef, 0, len(c.Agents))
	for _, ref := range c.Agents {
		a := profiles[ref]
		if !postAgent(a) {
			return nil, contracts.Problem("forbidden")
		}
		agents = append(agents, agentRef(a))
	}
	return agents, nil
}

// Resolve again under the current principal before each asynchronous step.
// Never inherit a default binding or silently advance a pinned version.
func pinnedAgent(ctx context.Context, s *harness.Service, pin AgentRef) (configuration.Agent, error) {
	if s == nil || s.Core == nil {
		return configuration.Agent{}, contracts.Problem("unavailable")
	}
	a, found, err := s.ResolveConfiguredAgent(ctx, "", pin.Ref)
	if err != nil {
		return configuration.Agent{}, err
	}
	if !found || agentRef(a) != pin {
		return configuration.Agent{}, contracts.Problem("not_found")
	}
	if !postAgent(a) {
		return configuration.Agent{}, contracts.Problem("forbidden")
	}
	return a, nil
}
