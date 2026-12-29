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
const agentToolLimit = 256

var (
	agentIDPattern   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	agentSlotPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:/-]{1,160}$`)
	toolRefPattern   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]+@[0-9]+\.[0-9]+\.[0-9]+$`)
)

type Agent struct {
	Selection      string     `json:"-"`
	ID             string     `json:"id"`
	Name           string     `json:"name,omitempty"`
	Version        int        `json:"version"`
	Instruction    string     `json:"instruction"`
	ModelProfile   string     `json:"modelProfile"`
	Tools          []string   `json:"tools"`
	SceneOnly      bool       `json:"sceneOnly,omitempty"`
	AllTools       bool       `json:"allTools,omitempty"`
	ContextSources []string   `json:"contextSources,omitempty"`
	MaxIterations  int        `json:"maxIterations"`
	Collaboration  string     `json:"collaboration,omitempty"`
	SubAgents      []SubAgent `json:"subAgents,omitempty"`
	TokenBudget    int        `json:"tokenBudget,omitempty"`
}

func (a Agent) Ref() string {
	return a.ID + "@" + strconv.Itoa(a.Version)
}

func (a Agent) displayName() string {
	if a.Name != "" {
		return a.Name
	}
	return a.ID
}

type AgentCatalog struct {
	Agents   []Agent           `json:"agents"`
	Bindings map[string]string `json:"bindings"`
}

type PublishedAgentOption struct {
	IsDefault     bool
	SceneOnly     bool
	Ref           string
	Name          string
	Version       int
	Collaboration string
}

// WorkbenchAgents includes the pinned default even if a newer version exists.
func WorkbenchAgents(ctx context.Context, core *governance.Core, tenant string) ([]PublishedAgentOption, string, error) {
	catalog, err := loadAgents(ctx, core.Q, tenant)
	if err != nil {
		return nil, "", err
	}
	ref := catalog.Bindings[WorkbenchSlot]
	if ref == "" {
		return catalog.options(""), "", nil
	}
	for _, agent := range catalog.Agents {
		if agent.Ref() == ref && !agent.SceneOnly {
			return catalog.options(ref), agent.ModelProfile, nil
		}
	}
	return nil, "", contracts.Problem("ai_agent_unbound")
}

func PublishedAgents(ctx context.Context, q *dbgen.Queries, tenant string) ([]PublishedAgentOption, error) {
	catalog, err := loadAgents(ctx, q, tenant)
	if err != nil {
		return nil, err
	}
	return catalog.options(""), nil
}

func loadAgents(ctx context.Context, q *dbgen.Queries, tenant string) (AgentCatalog, error) {
	snapshot, err := governance.LoadAIConfiguration(ctx, q, tenant)
	if err != nil {
		return AgentCatalog{}, err
	}
	return readAgents(snapshot)
}

func (c AgentCatalog) options(defaultRef string) []PublishedAgentOption {
	latest := map[string]Agent{}
	for _, agent := range c.Agents {
		if agent.Version > latest[agent.ID].Version {
			latest[agent.ID] = agent
		}
	}
	options := make([]PublishedAgentOption, 0, len(latest))
	for _, agent := range c.Agents {
		if agent.SceneOnly || (agent.Version != latest[agent.ID].Version && agent.Ref() != defaultRef) {
			continue
		}
		options = append(options, PublishedAgentOption{Ref: agent.Ref(), Name: agent.displayName(), Collaboration: agent.Collaboration, Version: agent.Version, IsDefault: agent.Ref() == defaultRef})
	}
	slices.SortFunc(options, func(a, b PublishedAgentOption) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Ref, b.Ref))
	})
	return options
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
// server-owned slot or a pinned reference scoped by the caller's tenant.
func ResolveAgent(ctx context.Context, core *governance.Core, tenant, slot, ref string) (Agent, bool, error) {
	if slot == "" && ref == "" {
		return Agent{}, false, nil
	}
	return ResolveAgentTx(ctx, core.Q, tenant, slot, ref)
}

// ResolveAgentTx resolves the same catalog through the caller's transaction.
func ResolveAgentTx(ctx context.Context, q *dbgen.Queries, tenant, slot, ref string) (Agent, bool, error) {
	catalog, err := loadAgents(ctx, q, tenant)
	if err != nil {
		return Agent{}, false, err
	}
	if ref == "" {
		var migrated bool
		ref, migrated = catalog.Bindings[slot]
		if migrated && ref == "" {
			return Agent{}, false, contracts.Problem("ai_agent_unbound")
		}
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
	return validateAgentReferences(ctx, q, tenant, refs, false)
}

// ValidatePersonalAgentReferences checks user-selected versions on personal columns.
func ValidatePersonalAgentReferences(ctx context.Context, q *dbgen.Queries, tenant string, refs []string) error {
	return validateAgentReferences(ctx, q, tenant, refs, true)
}

func validateAgentReferences(ctx context.Context, q *dbgen.Queries, tenant string, refs []string, personal bool) error {
	if len(refs) == 0 {
		return nil
	}
	catalog, err := loadAgents(ctx, q, tenant)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		idx := slices.IndexFunc(catalog.Agents, func(agent Agent) bool { return agent.Ref() == ref })
		if idx < 0 {
			return contracts.Problem("not_found")
		}
		if personal && catalog.Agents[idx].SceneOnly {
			return contracts.Problem("forbidden")
		}
	}
	return nil
}

func agentSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"id": contracts.Str(1, 64), "name": contracts.Str(1, 100), "version": contracts.Int(1, 256),
		"instruction":    {Type: "string", MinLength: new(1)},
		"modelProfile":   contracts.Str(0, 80),
		"tools":          contracts.Array(contracts.Str(1, 120), 0, agentToolLimit),
		"allTools":       {Type: "boolean"},
		"sceneOnly":      contracts.Bool(),
		"maxIterations":  contracts.Int(1, 12),
		"contextSources": contracts.Array(contracts.Enum("workspace", "entities", "memory"), 0, 3),
		"collaboration":  contracts.Enum("dynamic", "workflow"),
		"subAgents":      contracts.Array(subAgentSchema(), 1, 256),
		"tokenBudget":    contracts.Int(1, 1<<53-1),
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
		"refs":    contracts.Array(contracts.Str(1, 120), 1, agentToolLimit),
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
	slices.SortFunc(c.Agents, func(a, b Agent) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.displayName()), strings.ToLower(b.displayName())), strings.Compare(a.ID, b.ID), cmp.Compare(b.Version, a.Version))
	})
	options := make([]map[string]any, 0, 31)
	for _, agent := range c.Agents {
		selected := agent.Ref() == input.Search.Selected
		option := map[string]any{"ref": agent.Ref(), "name": agent.displayName(), "version": agent.Version}
		if selected {
			options = append([]map[string]any{option}, options...)
		} else if len(options) < 30 && strings.Contains(strings.ToLower(agent.displayName()+" "+agent.Ref()), keyword) {
			options = append(options, option)
		}
	}
	return contracts.Output{Data: map[string]any{"revision": 0, "entries": []any{}, "agentOptions": options}}, nil
}

func agentToolOptionSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"name": {Type: "string"}, "version": {Type: "string"}, "title": {Type: "string"},
		"application": {Type: "string"}, "applicationLabelKey": {Type: "string"}, "module": {Type: "string"},
		"write": contracts.Bool(),
	}, "name", "version", "title", "application", "applicationLabelKey", "module", "write")
}

func searchAgentTools(ctx context.Context, in contracts.Input, lookup func(string, string) (registry.Entry, bool), discover func(context.Context, []string) ([]contracts.Definition, error), identities *identity.Service) (contracts.Output, error) {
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
	options := make([]map[string]any, 0, 30)
	for _, definition := range definitions {
		registered, ok := lookup(definition.Name, definition.Version)
		if !ok || !WorkbenchToolAllowed(registered.Definition) ||
			!strings.Contains(strings.ToLower(definition.Title+" "+definition.Key()), keyword) {
			continue
		}
		application, labelKey, module := identities.CapabilityPermissionGroup(registered.Definition)
		options = append(options, map[string]any{
			"name": definition.Name, "version": definition.Version, "title": definition.Title,
			"application": application, "applicationLabelKey": labelKey, "module": module,
			"write": !registered.Definition.ReadOnly,
		})
		if keyword != "" && len(input.Search.Refs) == 0 && len(options) == 30 {
			break
		}
	}
	return contracts.Output{Data: map[string]any{
		"revision": 0, "entries": []any{}, "agentToolOptions": options, "agentToolLimit": agentToolLimit,
	}}, nil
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
				Executor: "go:" + name, SuccessEvents: []string{"ai.config.changed"},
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
			return contracts.Invalid("required", "name", "")
		}
		agent.ID = "agent-" + uuid.NewString()
	} else if agent.Name != "" && !slices.ContainsFunc(c.Agents, func(prior Agent) bool { return prior.ID == agent.ID }) {
		// Older clients can seed their unnamed, pinned Agent references.
		return contracts.Problem("not_found")
	}
	if !agentIDPattern.MatchString(agent.ID) {
		return contracts.Invalid("invalid_pattern", "id", "")
	}
	if agent.ID == "workspace_agent" {
		return contracts.Invalid("reserved_agent_id", "id", "")
	}
	if agent.Instruction == "" {
		return contracts.Invalid("required", "instruction", "")
	}
	if len(c.Agents) >= 256 {
		return contracts.Invalid("agent_catalog_full", "agents", "256")
	}
	if agent.MaxIterations < 1 {
		return contracts.Invalid("minimum", "maxIterations", "1")
	}
	if agent.MaxIterations > 12 {
		return contracts.Invalid("maximum", "maxIterations", "12")
	}
	if !governance.AgentModelProfileExists(snapshot, agent.ModelProfile) {
		return contracts.Invalid("model_profile_invalid", "modelProfile", "")
	}
	if len(agent.Tools) > agentToolLimit {
		return contracts.Invalid("maxItems", "tools", strconv.Itoa(agentToolLimit))
	}
	if agent.AllTools && len(agent.Tools) != 0 {
		return contracts.Invalid("agent_tool_mode", "tools", "")
	}
	for i, source := range agent.ContextSources {
		if slices.Contains(agent.ContextSources[:i], source) {
			return contracts.Invalid("setting_duplicate_item", "contextSources", "")
		}
	}
	seen := map[string]bool{}
	for _, ref := range agent.Tools {
		if !toolRefPattern.MatchString(ref) {
			return contracts.Invalid("format", "tools", "name@major.minor.patch")
		}
		if lookup == nil {
			return contracts.Invalid("agent_tool_unavailable", "tools", "")
		}
		name, version, _ := strings.Cut(ref, "@")
		entry, ok := lookup(name, version)
		if !ok || !WorkbenchToolAllowed(entry.Definition) {
			return contracts.Invalid("agent_tool_unavailable", "tools", "")
		}
		if seen[entry.Definition.ToolName()] {
			return contracts.Invalid("setting_duplicate_item", "tools", "")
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
	if err := c.prepareTeam(&agent, lookup); err != nil {
		return err
	}
	c.Agents = append(c.Agents, agent)
	return nil
}

func ManagedToolAllowed(definition contracts.Definition) bool {
	return managedToolCandidate(definition) && definition.ReadOnly && definition.Risk == contracts.RiskLow &&
		definition.Approval == contracts.ApprovalAuto && len(definition.SecureInputFields) == 0 && !definition.Input.HasConfidentialFields()
}

// WorkbenchToolAllowed defines the eligible tools for published Agents in human workbench runs.
func WorkbenchToolAllowed(definition contracts.Definition) bool {
	return ManagedToolAllowed(definition) || (managedToolCandidate(definition) && !definition.ReadOnly &&
		slices.Contains(definition.Tags, contracts.TagWorkbenchWrite) && definition.Risk == contracts.RiskHigh &&
		definition.Approval == contracts.ApprovalConfirm && definition.Idempotency.Required &&
		(len(definition.SecureInputFields) > 0 || !definition.Input.HasConfidentialFields()))
}

func managedToolCandidate(definition contracts.Definition) bool {
	kind := definition.Normalized().Kind
	return definition.Layer == contracts.LayerAtomic && (kind == contracts.KindService || kind == contracts.KindSQL) &&
		registry.Discoverable(definition, contracts.OriginAgent) && !slices.Contains(definition.Tags, contracts.TagRemoteMCPRequired) &&
		!definition.Output.HasConfidentialFields()
}

func (c *AgentCatalog) bind(slot, ref string) error {
	if !validScene(slot) {
		return contracts.Invalid("agent_binding_slot", "slot", "")
	}
	if ref == "" {
		// An explicit removal must not silently re-enable an unbound execution path.
		if _, ok := c.Bindings[slot]; ok {
			c.Bindings[slot] = ""
		}
		return nil
	}
	if _, exists := c.Bindings[slot]; !exists && len(c.Bindings) >= 256 {
		return contracts.Invalid("agent_bindings_full", "bindings", "256")
	}
	idx := slices.IndexFunc(c.Agents, func(agent Agent) bool { return agent.Ref() == ref })
	if idx < 0 {
		return contracts.Problem("not_found")
	}
	if slot == WorkbenchSlot && c.Agents[idx].SceneOnly {
		return contracts.Problem("forbidden")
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
		return contracts.Output{}, governance.PublicError(err)
	}
	data := map[string]any{"revision": revision}
	return contracts.Output{Data: data, Events: []contracts.Event{{
		Type: "ai.config.changed", AggregateType: "ai_configuration", AggregateID: tenant, Payload: data,
	}}}, nil
}
