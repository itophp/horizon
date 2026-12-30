package configuration

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const ReadPermission = "aiConfig:read"
const UpdatePermission = "aiConfig:update"

type change struct {
	Key       string `json:"key"`
	Operation string `json:"operation"`
	Value     string `json:"value"`
}

type saveInput struct {
	BaseRevision int64    `json:"baseRevision"`
	Changes      []change `json:"changes"`
}

func Entries(core *governance.Core, lookup func(string, string) (registry.Entry, bool), discover func(context.Context, []string) ([]contracts.Definition, error), workflowSlots []string) []registry.Entry {
	revision := contracts.Int(0, 1<<40)
	entry := contracts.Object(map[string]*contracts.Schema{
		"key": {Type: "string"}, "value": {Type: "string"}, "configured": {Type: "boolean"}, "overridden": {Type: "boolean"},
	}, "key", "value", "configured", "overridden")
	option := contracts.Object(map[string]*contracts.Schema{
		"id": {Type: "string"}, "label": {Type: "string"},
	}, "id", "label")
	changeSchema := contracts.Object(map[string]*contracts.Schema{
		"key": contracts.Str(1, 100), "operation": contracts.Enum("set", "reset", "clear"),
		"value": contracts.ConfidentialField(contracts.Str(0, 4096)),
	}, "key", "operation")
	toolSearch := agentToolSearchSchema()
	agentSearch := contracts.Object(map[string]*contracts.Schema{
		"keyword": contracts.Str(0, 120), "selected": contracts.Str(1, 75),
	})
	entries := []registry.Entry{
		{
			Definition: contracts.Definition{
				Name: "ai.config.read", Version: "1.0.0", Title: "Read AI configuration",
				Description: "Read AI settings, published Agent versions and bindings with credentials redacted. Use toolSearch to find authorized actions or agentSearch to find a published Agent.",
				Domain:      "aiConfig", Entity: "ai_configuration", Permission: ReadPermission,
				Layer: contracts.LayerAtomic, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true,
				Executor: "go:ai.config.read", TransientResult: true,
				Input: contracts.Object(map[string]*contracts.Schema{
					"toolSearch": toolSearch, "agentSearch": agentSearch,
				}),
				Output: contracts.Object(map[string]*contracts.Schema{
					"revision": revision, "entries": {Type: "array", Items: entry},
					"embeddingModels":  {Type: "array", Items: option},
					"agents":           {Type: "array", Items: agentSchema()},
					"agentBindings":    {Type: "array", Items: bindingSchema()},
					"agentScenes":      {Type: "array", Items: sceneSchema()},
					"agentToolOptions": {Type: "array", Items: agentToolOptionSchema()},
					"agentToolLimit":   contracts.Int(1, agentToolLimit),
					"agentOptions": {Type: "array", Items: contracts.Object(map[string]*contracts.Schema{
						"ref": {Type: "string"}, "name": {Type: "string"}, "version": contracts.Int(1, 256),
					}, "ref", "name", "version")},
				}, "revision", "entries"),
			},
			Handler: contracts.Handler{Execute: func(ctx context.Context, input contracts.Input) (contracts.Output, error) {
				p, scope, err := core.Identity.Authorize(ctx, "ai.config.read", true)
				if err != nil || !scope.All {
					return contracts.Output{}, contracts.Problem("forbidden")
				}
				// Authorize checks the permanent grants. The original principal
				// retains the credential and delegation constraints.
				caller, err := identity.Current(ctx)
				if err != nil {
					return contracts.Output{}, err
				}
				canReadCatalog := caller.MachineCredentialID() == "" && caller.AgentDelegationID() == ""
				if (input["toolSearch"] != nil || input["agentSearch"] != nil) && !canReadCatalog {
					return contracts.Output{}, contracts.Problem("forbidden")
				}
				if input["toolSearch"] != nil {
					return searchAgentTools(ctx, input, lookup, discover, core.Identity)
				}
				snapshot, err := governance.LoadAIConfiguration(ctx, core.Q, p.TenantID)
				if err != nil {
					return contracts.Output{}, governance.PublicError(err)
				}
				if !canReadCatalog {
					return readable(snapshot), nil
				}
				catalog, err := readAgents(snapshot)
				if err != nil {
					return contracts.Output{}, err
				}
				if input["agentSearch"] != nil {
					return catalog.searchVersions(input)
				}
				out := readable(snapshot)
				bindings := make([]map[string]string, 0, len(catalog.Bindings))
				for _, slot := range slices.Sorted(maps.Keys(catalog.Bindings)) {
					if ref := catalog.Bindings[slot]; ref != "" {
						bindings = append(bindings, map[string]string{"slot": slot, "ref": ref})
					}
				}
				scenes, err := catalog.sceneInventory(ctx, core.Q, p, workflowSlots)
				if err != nil {
					return contracts.Output{}, governance.PublicError(err)
				}
				out.Data.(map[string]any)["agentScenes"] = scenes
				out.Data.(map[string]any)["agents"] = catalog.Agents
				out.Data.(map[string]any)["agentBindings"] = bindings
				return out, nil
			}},
		},
		{
			Definition: contracts.Definition{
				Name: "ai.config.save", Version: "1.0.0", Title: "Save AI configuration",
				Description: "Apply validated AI model and service settings immediately at the given revision.",
				Domain:      "aiConfig", Entity: "ai_configuration", Permission: UpdatePermission,
				Layer: contracts.LayerAtomic, Risk: contracts.RiskMedium, Approval: contracts.ApprovalAuto,
				Executor: "go:ai.config.save", Idempotency: contracts.Idempotency{Required: true, Scope: "tenant+account+key"},
				SuccessEvents: []string{"ai.config.changed"}, Loggable: []string{"baseRevision"},
				Input: contracts.Object(map[string]*contracts.Schema{
					"baseRevision": revision, "changes": contracts.Array(changeSchema, 1, 100),
				}, "baseRevision", "changes"),
				Output: contracts.Object(map[string]*contracts.Schema{"revision": revision}, "revision"),
			},
			Handler: contracts.Handler{ExecuteTx: func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				return save(ctx, core, tx, in)
			}},
		},
	}
	return append(entries, agentEntries(core, lookup)...)
}

func readable(snapshot governance.AIConfiguration) contracts.Output {
	values := snapshot.Values()
	entries := make([]any, 0, len(values))
	for _, key := range slices.Sorted(maps.Keys(values)) {
		value := values[key]
		raw := value.Raw
		if governance.FindDefinition(key).Secret {
			raw = ""
		}
		entries = append(entries, map[string]any{
			"key": key, "value": raw, "configured": value.Configured, "overridden": value.Source != "default",
		})
	}
	return contracts.Output{Data: map[string]any{"revision": snapshot.Revision, "entries": entries, "embeddingModels": governance.EmbeddingModelOptions(values)}}
}

func save(ctx context.Context, core *governance.Core, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	scope, err := core.Identity.ScopeForInTx(ctx, tx, p, "ai.config.save", true)
	if err != nil || !scope.All {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var input saveInput
	if err := contracts.Bind(in, &input); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	snapshot, err := governance.LoadAIConfiguration(ctx, q, p.TenantID)
	if err != nil {
		return contracts.Output{}, governance.PublicError(err)
	}
	if snapshot.Revision != input.BaseRevision {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	before := snapshot.Values()
	if err := applyChanges(core, p.TenantID, snapshot.Overrides, input.Changes); err != nil {
		return contracts.Output{}, governance.PublicError(err)
	}
	if err := governance.ValidateAIModelChanges(before, snapshot.Values()); err != nil {
		return contracts.Output{}, governance.PublicError(err)
	}
	return commitConfiguration(ctx, q, p.TenantID, snapshot)
}

func applyChanges(core *governance.Core, tenant string, overrides map[string]json.RawMessage, changes []change) error {
	seen := map[string]bool{}
	for i, change := range changes {
		definition := governance.FindDefinition(change.Key)
		if seen[change.Key] {
			return contracts.Invalid("setting_duplicate_key", "changes["+strconv.Itoa(i)+"].key", "")
		}
		if !governance.IsAISetting(change.Key) || definition == nil {
			return contracts.Invalid("setting_unknown", "changes["+strconv.Itoa(i)+"].key", "")
		}
		seen[change.Key] = true
		if change.Operation == "reset" {
			delete(overrides, change.Key)
			continue
		}
		raw := change.Value
		if change.Operation == "clear" {
			raw = `""`
		}
		if err := definition.Validate(raw); err != nil {
			return err
		}
		if definition.Secret && raw != `""` {
			sealed, err := core.Seal(tenant, "workspace:0", change.Key, raw)
			if err != nil {
				return err
			}
			raw = strconv.Quote(sealed)
		}
		overrides[change.Key] = json.RawMessage(raw)
	}
	return nil
}
