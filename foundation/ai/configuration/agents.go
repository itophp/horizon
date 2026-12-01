package configuration

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// The catalog shares the tenant configuration revision. The ordinary setting
// editor preserves this entry and cannot edit it as a setting.
const agentCatalogKey = "agent.catalog"

var (
	agentIDPattern   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	agentSlotPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:/-]{1,160}$`)
	toolRefPattern   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]+@[0-9]+\.[0-9]+\.[0-9]+$`)
)

type Agent struct {
	ID             string   `json:"id"`
	Name           string   `json:"name,omitempty"`
	Version        int      `json:"version"`
	Instruction    string   `json:"instruction"`
	ModelProfile   string   `json:"modelProfile"`
	Tools          []string `json:"tools"`
	AllTools       bool     `json:"allTools,omitempty"`
	ContextSources []string `json:"contextSources,omitempty"`
	MaxIterations  int      `json:"maxIterations"`
}

func (a Agent) Ref() string {
	return a.ID + "@" + strconv.Itoa(a.Version)
}

type AgentCatalog struct {
	Agents   []Agent           `json:"agents"`
	Bindings map[string]string `json:"bindings"`
}

func readAgents(snapshot governance.AIConfiguration) (AgentCatalog, error) {
	catalog := AgentCatalog{Agents: []Agent{}, Bindings: map[string]string{}}
	if raw := snapshot.Overrides[agentCatalogKey]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &catalog); err != nil {
			return AgentCatalog{}, contracts.Problem("internal")
		}
	}
	return catalog, nil
}

// ResolveAgent only reads the current tenant's catalog. The caller provides a
// server-owned slot or a pinned reference from a published definition.
func ResolveAgent(ctx context.Context, core *governance.Core, tenant, slot, ref string) (Agent, bool, error) {
	if slot == "" && ref == "" {
		return Agent{}, false, nil
	}
	snapshot, err := governance.LoadAIConfiguration(ctx, core.Q, tenant)
	if err != nil {
		return Agent{}, false, err
	}
	catalog, err := readAgents(snapshot)
	if err != nil {
		return Agent{}, false, err
	}
	if ref == "" {
		ref = catalog.Bindings[slot]
	}
	if ref == "" {
		return Agent{}, false, nil
	}
	for _, agent := range catalog.Agents {
		if agent.Ref() == ref {
			return agent, true, nil
		}
	}
	return Agent{}, false, contracts.Problem("not_found")
}

// ValidateAgentReferences joins a published Runtime candidate against the
// tenant's Agent versions using the candidate transaction's query handle.
func ValidateAgentReferences(ctx context.Context, q *dbgen.Queries, tenant string, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	snapshot, err := governance.LoadAIConfiguration(ctx, q, tenant)
	if err != nil {
		return err
	}
	catalog, err := readAgents(snapshot)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if !slices.ContainsFunc(catalog.Agents, func(agent Agent) bool { return agent.Ref() == ref }) {
			return contracts.Problem("not_found")
		}
	}
	return nil
}

func agentSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"id": contracts.Str(1, 64), "name": contracts.Str(1, 100), "version": contracts.Int(1, 256),
		"instruction": contracts.Str(1, 4000), "modelProfile": contracts.Str(0, 80),
		"tools":          contracts.Array(contracts.Str(1, 120), 0, 24),
		"allTools":       {Type: "boolean"},
		"maxIterations":  contracts.Int(1, 12),
		"contextSources": contracts.Array(contracts.Enum("workspace", "entities"), 0, 2),
	}, "id", "version", "instruction", "modelProfile", "tools", "maxIterations")
}

func bindingSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"slot": contracts.Str(1, 160), "ref": contracts.Str(1, 75),
	}, "slot", "ref")
}

func agentToolSearchSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"keyword": contracts.Str(0, 120),
		"refs":    contracts.Array(contracts.Str(1, 120), 1, 24),
	})
}

func (c AgentCatalog) searchVersions(in contracts.Input) (contracts.Output, error) {
	var input struct {
		Search struct {
			Keyword  string `json:"keyword"`
			Selected string `json:"selected"`
		} `json:"agentSearch"`
	}
	if err := contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	keyword := strings.ToLower(strings.TrimSpace(input.Search.Keyword))
	display := func(agent Agent) string {
		if agent.Name != "" {
			return agent.Name
		}
		return agent.ID
	}
	slices.SortFunc(c.Agents, func(a, b Agent) int {
		return cmp.Or(strings.Compare(strings.ToLower(display(a)), strings.ToLower(display(b))), strings.Compare(a.ID, b.ID), cmp.Compare(b.Version, a.Version))
	})
	options := make([]map[string]any, 0, 31)
	for _, agent := range c.Agents {
		selected := agent.Ref() == input.Search.Selected
		option := map[string]any{"ref": agent.Ref(), "name": display(agent), "version": agent.Version}
		if selected {
			options = append([]map[string]any{option}, options...)
		} else if len(options) < 30 && strings.Contains(strings.ToLower(display(agent)+" "+agent.Ref()), keyword) {
			options = append(options, option)
		}
	}
	return contracts.Output{Data: map[string]any{"revision": 0, "entries": []any{}, "agentOptions": options}}, nil
}

func agentToolOptionSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"name": {Type: "string"}, "version": {Type: "string"}, "title": {Type: "string"},
	}, "name", "version", "title")
}

func searchAgentTools(ctx context.Context, in contracts.Input, lookup func(string, string) (registry.Entry, bool), discover func(context.Context, []string) ([]contracts.Definition, error)) (contracts.Output, error) {
	var input struct {
		Search struct {
			Keyword string   `json:"keyword"`
			Refs    []string `json:"refs"`
		} `json:"toolSearch"`
	}
	if err := contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	if discover == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	definitions, err := discover(ctx, input.Search.Refs)
	if err != nil {
		return contracts.Output{}, err
	}
	keyword := strings.ToLower(strings.TrimSpace(input.Search.Keyword))
	options := make([]map[string]string, 0, 30)
	for _, definition := range definitions {
		registered, ok := lookup(definition.Name, definition.Version)
		if !ok || !ManagedToolAllowed(registered.Definition) ||
			!strings.Contains(strings.ToLower(definition.Title+" "+definition.Key()), keyword) {
			continue
		}
		options = append(options, map[string]string{"name": definition.Name, "version": definition.Version, "title": definition.Title})
		if len(options) == 30 {
			break
		}
	}
	return contracts.Output{Data: map[string]any{"revision": 0, "entries": []any{}, "agentToolOptions": options}}, nil
}

func agentEntries(core *governance.Core, lookup func(string, string) (registry.Entry, bool)) []registry.Entry {
	publish := agentSchema()
	delete(publish.Properties, "version")
	publish.Required = slices.DeleteFunc(publish.Required, func(name string) bool { return name == "version" || name == "id" })
	publish.Properties["baseRevision"] = contracts.Int(0, 1<<40)
	publish.Required = append(publish.Required, "baseRevision")
	bind := bindingSchema()
	bind.Properties["ref"] = contracts.Str(0, 75)
	bind.Properties["baseRevision"] = contracts.Int(0, 1<<40)
	bind.Required = append(bind.Required, "baseRevision")
	entries := make([]registry.Entry, 0, 2)
	for _, action := range []struct {
		name  string
		input *contracts.Schema
	}{
		{"publish", publish}, {"bind", bind},
	} {
		name := "ai.config.agent." + action.name
		entries = append(entries, registry.Entry{
			Definition: contracts.Definition{
				Name: name, Version: "1.0.0", Title: "Manage published AI agents",
				Description: "Publish an immutable Agent version or update an explicit runtime binding.",
				Domain:      "aiConfig", Entity: "ai_configuration", Permission: UpdatePermission,
				Layer: contracts.LayerAtomic, Risk: contracts.RiskMedium, Approval: contracts.ApprovalAuto,
				AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI},
				Executor:       "go:" + name, SuccessEvents: []string{"ai.config.changed"},
				Idempotency: contracts.Idempotency{Required: true, Scope: "tenant+account+key"},
				Input:       action.input, Output: contracts.Object(map[string]*contracts.Schema{"revision": contracts.Int(1, 1<<40)}, "revision"),
				Loggable: []string{"baseRevision", "id", "slot", "ref"},
			},
			Handler: contracts.Handler{ExecuteTx: func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				return saveAgent(ctx, core, tx, name, action.name, in, lookup)
			}},
		})
	}
	return entries
}

func saveAgent(ctx context.Context, core *governance.Core, tx pgx.Tx, capability, action string, in contracts.Input, lookup func(string, string) (registry.Entry, bool)) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.MachineCredentialID() != "" {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	scope, err := core.Identity.ScopeForInTx(ctx, tx, p, capability, true)
	if err != nil || !scope.All {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var input struct {
		BaseRevision int64 `json:"baseRevision"`
		Agent
		Slot string `json:"slot"`
		Ref  string `json:"ref"`
	}
	if err := contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	snapshot, err := governance.LoadAIConfiguration(ctx, q, p.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	if snapshot.Revision != input.BaseRevision {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	catalog, err := readAgents(snapshot)
	if err != nil {
		return contracts.Output{}, err
	}
	if action == "publish" {
		if err := catalog.publish(input.Agent, snapshot, lookup); err != nil {
			return contracts.Output{}, err
		}
	} else if err := catalog.bind(input.Slot, input.Ref); err != nil {
		return contracts.Output{}, err
	}
	raw, err := json.Marshal(catalog)
	if err != nil {
		return contracts.Output{}, err
	}
	snapshot.Overrides[agentCatalogKey] = raw
	return commitConfiguration(ctx, q, p.TenantID, snapshot)
}

func (c *AgentCatalog) publish(agent Agent, snapshot governance.AIConfiguration, lookup func(string, string) (registry.Entry, bool)) error {
	agent.Instruction = strings.TrimSpace(agent.Instruction)
	agent.Name = strings.TrimSpace(agent.Name)
	if agent.ID == "" {
		if agent.Name == "" {
			return contracts.Problem("invalid")
		}
		agent.ID = "agent-" + uuid.NewString()
	} else if agent.Name != "" && !slices.ContainsFunc(c.Agents, func(prior Agent) bool { return prior.ID == agent.ID }) {
		// Older clients can seed their unnamed, pinned Agent references.
		return contracts.Problem("not_found")
	}
	if !agentIDPattern.MatchString(agent.ID) || agent.ID == "workspace_agent" || agent.Instruction == "" || len(c.Agents) >= 256 || agent.MaxIterations < 1 || agent.MaxIterations > 12 ||
		!governance.AgentModelProfileExists(snapshot, agent.ModelProfile) || (agent.AllTools && len(agent.Tools) != 0) {
		return contracts.Problem("invalid")
	}
	if len(agent.ContextSources) == 2 && agent.ContextSources[0] == agent.ContextSources[1] {
		return contracts.Problem("invalid")
	}
	seen := map[string]bool{}
	for _, ref := range agent.Tools {
		if !toolRefPattern.MatchString(ref) || lookup == nil {
			return contracts.Problem("invalid")
		}
		name, version, _ := strings.Cut(ref, "@")
		entry, ok := lookup(name, version)
		if !ok || !ManagedToolAllowed(entry.Definition) || seen[entry.Definition.ToolName()] {
			return contracts.Problem("invalid")
		}
		seen[entry.Definition.ToolName()] = true
	}
	agent.Version = 1
	keepName := agent.Name == ""
	for _, prior := range c.Agents {
		if prior.ID == agent.ID && prior.Version >= agent.Version {
			agent.Version = prior.Version + 1
			if keepName {
				agent.Name = prior.Name
			}
		}
	}
	if agent.Tools == nil {
		agent.Tools = []string{}
	}
	c.Agents = append(c.Agents, agent)
	return nil
}

func ManagedToolAllowed(definition contracts.Definition) bool {
	kind := definition.Normalized().Kind
	return definition.ReadOnly && definition.Layer == contracts.LayerAtomic &&
		(kind == contracts.KindService || kind == contracts.KindSQL) &&
		definition.Risk == contracts.RiskLow && definition.Approval == contracts.ApprovalAuto && definition.AllowsOrigin(contracts.OriginAgent) &&
		!definition.AllowsAnonymous() && !slices.Contains(definition.Tags, "internal-only") &&
		!slices.Contains(definition.Tags, "system-only") && !slices.Contains(definition.Tags, "durable-system") &&
		len(definition.SecureInputFields) == 0 &&
		!definition.Input.HasConfidentialFields() && !definition.Output.HasConfidentialFields()
}

func (c *AgentCatalog) bind(slot, ref string) error {
	if !agentSlotPattern.MatchString(slot) || (!strings.HasPrefix(slot, "component:") && !strings.HasPrefix(slot, "event:") &&
		!strings.HasPrefix(slot, "automation:")) || strings.HasSuffix(slot, ":") {
		return contracts.Problem("invalid")
	}
	if ref == "" {
		delete(c.Bindings, slot)
		return nil
	}
	if _, exists := c.Bindings[slot]; !exists && len(c.Bindings) >= 256 {
		return contracts.Problem("invalid")
	}
	if !slices.ContainsFunc(c.Agents, func(agent Agent) bool { return agent.Ref() == ref }) {
		return contracts.Problem("not_found")
	}
	c.Bindings[slot] = ref
	return nil
}

func commitConfiguration(ctx context.Context, q *dbgen.Queries, tenant string, snapshot governance.AIConfiguration) (contracts.Output, error) {
	raw, err := json.Marshal(snapshot.Overrides)
	if err != nil {
		return contracts.Output{}, contracts.Problem("internal")
	}
	revision, err := q.AIConfigurationSave(ctx, dbgen.AIConfigurationSaveParams{
		TenantID: tenant, BaseRevision: snapshot.Revision, ValuesJson: raw,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err != nil {
		return contracts.Output{}, contracts.Problem(governance.Code(err))
	}
	data := map[string]any{"revision": revision}
	return contracts.Output{Data: data, Events: []contracts.Event{{
		Type: "ai.config.changed", AggregateType: "ai_configuration", AggregateID: tenant, Payload: data,
	}}}, nil
}
