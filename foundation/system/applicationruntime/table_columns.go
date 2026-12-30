package applicationruntime

import (
	"context"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/usage"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	tableColumnsRead       = "application.runtime.tableColumns.read"
	tableColumnsSave       = "application.runtime.tableColumns.savePersonal"
	tableColumnsSaveGlobal = "application.runtime.tableColumns.saveGlobal"
	tableColumnsGenerate   = "application.runtime.tableColumns.generate"
	tableColumnsSuggest    = "application.runtime.tableColumns.suggest"
	tableColumnsChanged    = "application.runtime.tableColumns.changed"
	tableColumnsEntity     = "runtime_table_column_revision"
)

type dynamicTableColumn struct {
	AgentRef string   `json:"agentRef,omitempty"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Output   string   `json:"output"`
	Formula  string   `json:"formula,omitempty"`
	Prompt   string   `json:"prompt,omitempty"`
	Labels   []string `json:"labels,omitempty"`
}

type tableColumnConfig struct {
	Hidden  []string             `json:"hidden"`
	Columns []dynamicTableColumn `json:"columns"`
}

type projectedTableColumn struct {
	dynamicTableColumn
	Unavailable bool          `json:"unavailable"`
	Program     []formulaStep `json:"program,omitempty"`
}

type tableColumnRevision struct {
	Revision int64
	Config   tableColumnConfig
}

type tableColumnTarget struct {
	app          ar.ApplicationV2
	policy       ar.TableColumnPolicy
	bindings     map[string]ar.DataSpec
	listPath     string
	listInput    []ar.Mapping
	listPageSize int
	key          dbgen.RuntimeTableColumnCurrentParams
}

var tableColumnID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func tableColumnSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"id": contracts.Str(1, 64), "name": contracts.Str(1, 80),
		"kind": contracts.Enum("formula", "ai"), "output": contracts.Enum("number", "boolean", "text", "label"),
		"agentRef": contracts.Str(1, 100),
		"formula":  contracts.Str(1, 500), "prompt": contracts.Str(1, 2000),
		"labels": contracts.Array(contracts.Str(1, 60), 2, 10),
	}, "id", "name", "kind", "output")
}

func (m *Module) tableColumnEntries() []registry.Entry {
	column := tableColumnSchema()
	revision := contracts.Int(0, 1<<53-2)
	revisionResult := contracts.Object(map[string]*contracts.Schema{"revision": revision}, "revision")
	entries := []registry.Entry{}
	for _, name := range []string{tableColumnsRead, tableColumnsSave, tableColumnsSaveGlobal, tableColumnsGenerate, tableColumnsSuggest} {
		props := map[string]*contracts.Schema{
			"applicationId": contracts.Str(1, 80), "pageId": contracts.Str(1, 100),
			"componentId": contracts.Str(1, 100), "metadataVersion": contracts.Str(1, 100),
			"panelId": contracts.Str(1, 100),
		}
		required := []string{"applicationId", "pageId", "componentId", "metadataVersion"}
		d := contracts.Definition{
			Name: name, Version: "1.0.0", Domain: "runtime", Entity: tableColumnsEntity,
			Layer: contracts.LayerAtomic, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
			Executor: "go:" + name, Tags: []string{contracts.OrganizationScopedTag},
			Loggable: []string{"applicationId", "pageId", "componentId", "panelId", "revision"},
		}
		var handler contracts.Handler
		switch name {
		case tableColumnsRead:
			d.Authorization = contracts.AuthorizationAuthenticated
			d.Title, d.Description = "Read table columns", "Read the global and current account column configurations for an accessible Runtime table."
			d.ReadOnly, d.TransientResult = true, true
			d.Reads = []string{tableColumnsEntity}
			projected := maps.Clone(column.Properties)
			projected["id"] = contracts.Str(1, 80)
			projected["unavailable"] = &contracts.Schema{Type: "boolean"}
			projected["program"] = contracts.Array(contracts.Object(map[string]*contracts.Schema{
				"op": contracts.Str(1, 12), "value": contracts.Str(0, 3000), "arity": contracts.Int(1, 12),
			}, "op"), 1, 80)
			config := contracts.Object(map[string]*contracts.Schema{
				"revision": revision, "hidden": contracts.Array(contracts.Str(1, 80), 0, 100),
				"columns": contracts.Array(contracts.Object(projected, "id", "name", "kind", "output", "unavailable"), 0, 20),
			}, "revision", "hidden", "columns")
			d.Output = contracts.Object(map[string]*contracts.Schema{
				"global": config, "personal": config, "canManageGlobal": {Type: "boolean"}, "canGenerate": {Type: "boolean"}, "canSuggest": {Type: "boolean"},
				"policy": {Type: "object", AdditionalProperties: true},
				"agents": contracts.Array(contracts.Object(map[string]*contracts.Schema{"ref": contracts.Str(1, 100), "name": contracts.Str(1, 200)}, "ref", "name"), 0, 1000),
			}, "global", "personal", "canManageGlobal", "canGenerate", "canSuggest")
			handler.Execute = m.readTableColumns
		case tableColumnsSave, tableColumnsSaveGlobal:
			global := name == tableColumnsSaveGlobal
			d.Title, d.Description = "Save personal table columns", "Save a revision of the signed-in account's Runtime table columns."
			if global {
				d.Title, d.Description = "Manage global table columns", "Save a workspace-wide column configuration for a Runtime table."
				d.Permission = "applications:manage"
			} else {
				d.Authorization = contracts.AuthorizationAuthenticated
			}
			props["revision"] = revision
			props["hidden"] = contracts.Array(contracts.Str(1, 80), 0, 100)
			props["columns"] = contracts.Array(column, 0, 20)
			required = append(required, "revision", "hidden", "columns")
			d.Writes = []string{tableColumnsEntity}
			d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+account+operation+key"}
			d.Output = revisionResult
			d.SuccessEvents = []string{tableColumnsChanged}
			handler.ExecuteTx = func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				return m.saveTableColumns(ctx, dbgen.New(tx), in, global)
			}
		case tableColumnsSuggest:
			d.Authorization = contracts.AuthorizationAuthenticated
			d.Title, d.Description = "Draft an AI column", "Suggest column settings from a description and the accessible table's field definitions without reading records or saving changes."
			d.Layer, d.Kind, d.ReadOnly, d.TransientResult = contracts.LayerOrchestration, contracts.KindExternal, true, true
			d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
			props["sourceText"] = contracts.Str(1, 2000)
			props["locale"] = contracts.Enum("en", "zh-CN")
			required = append(required, "sourceText")
			d.Output = contracts.Object(map[string]*contracts.Schema{
				"suggestions": contracts.Array(contracts.Object(map[string]*contracts.Schema{
					"field": contracts.Enum("name", "output", "prompt", "labels"), "value": contracts.Str(1, 2000),
				}, "field", "value"), 0, 4),
			}, "suggestions")
			handler.Execute = m.suggestTableColumn
		case tableColumnsGenerate:
			d.Authorization = contracts.AuthorizationAuthenticated
			d.Title, d.Description = "Generate a table column", "Analyze authorized records together using a published Agent. Supply either recordId or recordIds."
			d.Layer, d.Kind, d.ReadOnly, d.TransientResult = contracts.LayerOrchestration, contracts.KindExternal, true, true
			d.Reads = []string{tableColumnsEntity}
			props["columnId"] = contracts.Str(1, 80)
			props["revision"] = revision
			props["recordId"] = contracts.Int(1, 1<<53-1)
			props["parentId"] = contracts.Int(1, 1<<53-1)
			props["providerInput"] = &contracts.Schema{Type: "object", AdditionalProperties: true}
			props["locale"] = contracts.Enum("en", "zh-CN")
			required = append(required, "columnId", "revision")
			d.Output = columnIO(props, contracts.Object(map[string]*contracts.Schema{"value": contracts.Str(1, 1200), "coverage": contracts.Object(map[string]*contracts.Schema{"analyzed": contracts.Int(0, 20), "total": contracts.Int(0, 1<<53-1)}, "analyzed", "total")}, "value"))
			handler.Execute = m.generateTableColumn
		}
		d.Input = contracts.Object(props, required...)
		entries = append(entries, registry.Entry{Definition: d, Handler: handler})
	}
	return entries
}

func (m *Module) tableColumnTarget(ctx context.Context, q *dbgen.Queries, p *identity.Principal, in contracts.Input) (tableColumnTarget, error) {
	app, page, err := m.activePageWith(ctx, q, p, in)
	if err != nil {
		return tableColumnTarget{}, err
	}
	if app.Protocol != nil {
		protocol := m.projectProtocol(*app.Protocol, p)
		for _, candidate := range protocol.Pages {
			if candidate.ID != page.ID {
				continue
			}
			component, bindings := ar.FindAIComponent(candidate.Root, in["componentId"].(string))
			panelID, _ := in["panelId"].(string)
			table, key := managedTableComponent(component, panelID, p)
			if table == nil {
				break
			}
			var provider *ar.Provider
			binding := bindings[table.Data]
			if id := binding.Provider; id != "" {
				index := slices.IndexFunc(protocol.Providers, func(provider ar.Provider) bool { return provider.ID == id })
				if index < 0 {
					break
				}
				provider = &protocol.Providers[index]
			} else if native := m.NativeTables[app.Source]; table.Data == "" && native != nil {
				input, _ := in["providerInput"].(map[string]any)
				if list, ok := native.NativeTableProvider(app.ID, page.ID, key, input); ok {
					if !m.protocolProviderVisible(list, p) {
						return tableColumnTarget{}, contracts.Problem("forbidden")
					}
					provider = &list
					app.Providers = append(slices.Clip(app.Providers), list)
				}
			}
			policy, err := ar.TableColumnPolicyFor(table)
			if err != nil || (policy != nil && provider == nil) {
				break
			}
			if policy != nil && policy.AI != nil && policy.AI.List {
				sources := make(map[string]*ar.Provider, len(app.Providers))
				for i := range app.Providers {
					source := &app.Providers[i]
					sources[source.ID] = source
				}
				if err := ar.ValidateBoundTableColumnPolicy(table, bindings, sources, m.Definitions); err != nil {
					return tableColumnTarget{}, contracts.Invalid("runtime_column_policy", "table.columns", "")
				}
			}
			var definition contracts.Definition
			if provider != nil && binding.Transform.Kind == "" {
				definition = m.Definitions[provider.Capability.Name+"@"+provider.Capability.Version]
			}
			defaults := ar.DefaultTableColumnPolicy(table, provider, definition)
			if policy == nil {
				policy = &defaults
			}
			var listInput []ar.Mapping
			var listPath string
			var listPageSize int
			if policy.AI == nil {
				policy.AI = ar.DefaultTableColumnAI(table, provider, definition, defaults.Formula)
			}
			if policy.AI != nil && policy.AI.List {
				listInput = binding.Input
				if len(listInput) == 0 {
					listInput = provider.Input
				}
				listPageSize = provider.PageSize
				listPath = ar.TableColumnRowsPath(table, provider, definition.Output)
			}
			return tableColumnTarget{app: app, policy: *policy, bindings: bindings, listPath: listPath,
				listInput: listInput, listPageSize: listPageSize,
				key: dbgen.RuntimeTableColumnCurrentParams{
					TenantID: p.TenantID, ApplicationID: app.ID, PageID: page.ID, ComponentID: key,
				}}, nil
		}
	}
	return tableColumnTarget{}, contracts.Problem("not_found")
}

func managedTableComponent(component *ar.ComponentSpec, panelID string, p *identity.Principal) (*ar.ComponentSpec, string) {
	if component == nil {
		return nil, ""
	}
	if panelID == "" && ar.TableSupportsColumnManagement(component.Kind) {
		return component, component.ID
	}
	var props map[string]any
	key := component.ID
	if component.Kind == "search-picker-panel" && panelID == "" {
		props, _ = component.Props["table"].(map[string]any)
	}
	if component.Kind == "page-tabs" && panelID != "" {
		panels, _ := component.Props["panels"].([]any)
		for _, entry := range panels {
			panel, _ := entry.(map[string]any)
			if panel["id"] != panelID {
				continue
			}
			kind, _ := panel["type"].(string)
			permission, _ := panel["permission"].(string)
			if (kind == "table" || kind == "tree-table" || kind == "cards" || kind == "search-picker") &&
				(permission == "" || canOpenRuntime(p, permission)) {
				props, _ = panel["props"].(map[string]any)
				if props == nil {
					props = panel
				}
				if kind == "search-picker" {
					props, _ = props["table"].(map[string]any)
				}
				// The hash is longer than an addressable top-level component ID.
				// Its storage key cannot overlap a legacy standalone table.
				identity := fmt.Sprintf("%d:%s:%s", len(component.ID), component.ID, panelID)
				key = fmt.Sprintf("panel:%x", sha512.Sum512([]byte(identity)))
			}
			break
		}
	}
	if props == nil {
		return nil, ""
	}
	return ar.TableColumnPanel(component, props), key
}

func (t tableColumnTarget) canGenerate(p *identity.Principal) bool {
	ai := t.policy.AI
	if ai == nil || !p.Can(aiPermission) {
		return false
	}
	ids := []string{ai.RowProvider}
	if !ai.List {
		parentProvider := t.bindings[ai.Parent].Provider
		if parentProvider == "" {
			return false
		}
		ids = append(ids, parentProvider)
	}
	for _, id := range ids {
		if !slices.ContainsFunc(t.app.Providers, func(provider ar.Provider) bool {
			return provider.ID == id && canOpenRuntime(p, provider.Permission)
		}) {
			return false
		}
	}
	return true
}

func (t tableColumnTarget) read(ctx context.Context, q *dbgen.Queries, owner int64) (tableColumnRevision, error) {
	params := t.key
	params.OwnerID = owner
	row, err := q.RuntimeTableColumnCurrent(ctx, params)
	result := tableColumnRevision{Config: tableColumnConfig{Hidden: []string{}, Columns: []dynamicTableColumn{}}}
	if errors.Is(err, pgx.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.Revision = row.Revision
	err = json.Unmarshal(row.Configuration, &result.Config)
	return result, err
}

func (m *Module) readTableColumns(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if m.Pool == nil || p.Account.ID <= 0 {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	q := dbgen.New(m.Pool)
	target, err := m.tableColumnTarget(ctx, q, p, in)
	if err != nil {
		return contracts.Output{}, err
	}
	global, err := target.read(ctx, q, 0)
	if err != nil {
		return contracts.Output{}, err
	}
	personal, err := target.read(ctx, q, p.Account.ID)
	if err != nil {
		return contracts.Output{}, err
	}
	agents := []map[string]string{}
	if ai := target.policy.AI; p.Can(aiPermission) && (ai == nil || (ai.AgentRef == "" && ai.AgentSlot == "")) {
		options, err := configuration.PublishedAgents(ctx, q, p.TenantID)
		if err != nil {
			return contracts.Output{}, err
		}
		for _, o := range options {
			agents = append(agents, map[string]string{"ref": o.Ref, "name": o.Name})
		}
	}
	canGenerate := target.canGenerate(p)
	return projection(map[string]any{
		"agents": agents, "canSuggest": canGenerate || (target.policy.AI == nil && p.Can(aiPermission)),
		"global": target.project(global, "global"), "personal": target.project(personal, "personal"),
		"canManageGlobal": p.HasTenantWideGrant(tableColumnsSaveGlobal), "canGenerate": canGenerate, "policy": target.policy,
	})
}

func (t tableColumnTarget) project(revision tableColumnRevision, scope string) map[string]any {
	columns := make([]projectedTableColumn, 0, len(revision.Config.Columns))
	for _, column := range revision.Config.Columns {
		program, err := checkedTableColumn(column, t.policy)
		column.ID = scope + "/" + column.ID
		columns = append(columns, projectedTableColumn{dynamicTableColumn: column, Unavailable: err != nil, Program: program})
	}
	return map[string]any{"revision": revision.Revision, "hidden": revision.Config.Hidden, "columns": columns}
}

func (m *Module) saveTableColumns(ctx context.Context, q *dbgen.Queries, in contracts.Input, global bool) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if p.Account.ID <= 0 || (global && !p.HasTenantWideGrant(tableColumnsSaveGlobal)) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	target, err := m.tableColumnTarget(ctx, q, p, in)
	if err != nil {
		return contracts.Output{}, err
	}
	var config tableColumnConfig
	raw, err := json.Marshal(in)
	if err != nil || json.Unmarshal(raw, &config) != nil {
		return contracts.Output{}, contracts.Invalid("runtime_column_config", "columns", "")
	}
	var globalColumns []dynamicTableColumn
	owner := p.Account.ID
	scope := "personal"
	if global {
		owner, scope = 0, "global"
	} else {
		current, err := target.read(ctx, q, 0)
		if err != nil {
			return contracts.Output{}, err
		}
		globalColumns = current.Config.Columns
	}
	if err := validateTableColumnConfig(config, target.policy, scope, globalColumns); err != nil {
		return contracts.Output{}, err
	}
	var refs []string
	for _, column := range config.Columns {
		if column.AgentRef != "" {
			refs = append(refs, column.AgentRef)
		}
	}
	if err := configuration.ValidatePersonalAgentReferences(ctx, q, p.TenantID, refs); err != nil {
		return contracts.Output{}, err
	}
	raw, err = json.Marshal(config)
	if err != nil {
		return contracts.Output{}, err
	}
	revision, err := q.RuntimeTableColumnAppend(ctx, dbgen.RuntimeTableColumnAppendParams{
		TenantID: p.TenantID, ApplicationID: target.key.ApplicationID, PageID: target.key.PageID,
		ComponentID: target.key.ComponentID, OwnerID: owner, UpdatedBy: p.Account.ID,
		Configuration: raw, ExpectedRevision: aiInteger(in, "revision"),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: map[string]any{"revision": revision}, Events: []contracts.Event{{
		Type: tableColumnsChanged, AggregateType: tableColumnsEntity,
		AggregateID: target.key.ApplicationID + "/" + target.key.PageID + "/" + target.key.ComponentID,
		Payload:     map[string]any{"scope": scope, "revision": revision},
	}}}, nil
}

func validateTableColumnConfig(config tableColumnConfig, policy ar.TableColumnPolicy, scope string, global []dynamicTableColumn) error {
	hideable := map[string]bool{}
	for _, name := range policy.Hideable {
		hideable[name] = true
	}
	for _, column := range global {
		hideable["global/"+column.ID] = true
	}
	seen := map[string]bool{}
	for _, column := range config.Columns {
		if seen[column.ID] {
			return contracts.Invalid("duplicate", "columns.id", "")
		}
		seen[column.ID] = true
		if _, err := checkedTableColumn(column, policy); err != nil {
			return err
		}
		hideable[scope+"/"+column.ID] = true
	}
	for _, name := range config.Hidden {
		if !hideable[name] {
			return contracts.Invalid("runtime_hidden_column", "hidden", "")
		}
		delete(hideable, name)
	}
	return nil
}

func checkedTableColumn(column dynamicTableColumn, policy ar.TableColumnPolicy) ([]formulaStep, error) {
	if !tableColumnID.MatchString(column.ID) || strings.TrimSpace(column.Name) == "" {
		return nil, contracts.Invalid("runtime_column_identity", "columns", "")
	}
	switch column.Kind {
	case "formula":
		kind := column.Output
		if kind == "text" {
			kind = "string"
		}
		if (kind != "string" && kind != "number" && kind != "boolean") || column.AgentRef != "" || column.Prompt != "" || len(column.Labels) != 0 {
			return nil, contracts.Invalid("runtime_formula_config", "columns", "")
		}
		return compileTableFormula(column.Formula, kind, policy.Formula)
	case "ai":
		return nil, checkAIColumn(column, policy)
	default:
		return nil, contracts.Invalid("enum", "columns.kind", "ai, formula")
	}
}

func checkAIColumn(column dynamicTableColumn, policy ar.TableColumnPolicy) error {
	if column.Formula != "" || strings.TrimSpace(column.Prompt) == "" ||
		(column.Output != "text" && column.Output != "label") {
		return contracts.Invalid("runtime_ai_column", "columns", "")
	}
	if policy.AI != nil && column.AgentRef != "" && (policy.AI.AgentSlot != "" || policy.AI.AgentRef != "") {
		return contracts.Invalid("runtime_ai_column", "columns.agentRef", "")
	}
	if column.Output == "text" && len(column.Labels) != 0 || column.Output == "label" && len(column.Labels) < 2 {
		return contracts.Invalid("runtime_ai_labels", "columns.labels", "")
	}
	labels := map[string]bool{}
	for _, label := range column.Labels {
		if strings.TrimSpace(label) != label || label == "" || labels[label] {
			return contracts.Invalid("runtime_label_values", "columns.labels", "")
		}
		labels[label] = true
	}
	return nil
}

func (m *Module) generateTableColumn(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if m.Pool == nil || p.Account.ID <= 0 {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	q := dbgen.New(m.Pool)
	target, err := m.tableColumnTarget(ctx, q, p, in)
	if err != nil {
		return contracts.Output{}, err
	}
	if !target.canGenerate(p) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	scope, id, ok := strings.Cut(in["columnId"].(string), "/")
	if !ok || (scope != "global" && scope != "personal") {
		return contracts.Output{}, contracts.Invalid("runtime_column_scope", "columnId", "")
	}
	owner := p.Account.ID
	if scope == "global" {
		owner = 0
	}
	revision, err := target.read(ctx, q, owner)
	if err != nil {
		return contracts.Output{}, err
	}
	if revision.Revision != aiInteger(in, "revision") {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	index := slices.IndexFunc(revision.Config.Columns, func(c dynamicTableColumn) bool { return c.ID == id && c.Kind == "ai" })
	if index < 0 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	column := revision.Config.Columns[index]
	if slices.Contains(revision.Config.Hidden, in["columnId"].(string)) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if _, err := checkedTableColumn(column, target.policy); err != nil {
		return contracts.Output{}, err
	}
	ai := target.policy.AI
	run, err := newComponentRun(in)
	if err != nil {
		return contracts.Output{}, err
	}
	readCtx := gateway.WithModelContext(ctx)
	var rows map[int64]map[string]any
	if ai.List {
		input, _ := in["providerInput"].(map[string]any)
		rows, err = m.readTableAIListRows(readCtx, target, run, input)
	} else {
		rows, err = m.readTableAIRelatedRows(readCtx, target, aiInteger(in, "parentId"), run.ids)
	}
	if err != nil {
		return contracts.Output{}, err
	}
	ref := ai.AgentRef
	if column.AgentRef != "" {
		ref = column.AgentRef
	}
	agent, err := m.resolveComponentAgent(ctx, ai.AgentSlot, ref, "table-column")
	if err != nil {
		return contracts.Output{}, err
	}
	if column.AgentRef != "" && agent.SceneOnly {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	run.agent = agent
	ctx = usage.WithAttribution(ctx, usage.Attribution{Origin: "component", Scene: target.app.ID + "/" + target.key.PageID + "/" + target.key.ComponentID + "/" + in["columnId"].(string)})
	gateway.ObserveAIComponent(ctx, gateway.AIComponent{
		ApplicationID: target.app.ID, PageID: target.key.PageID, ComponentID: in["componentId"].(string),
		Kind: "column", SceneID: in["columnId"].(string),
		ConfigurationVersion: agentConfiguration(fmt.Sprintf("%s:%d", target.app.DefinitionDigest, revision.Revision), agent),
		LabelResult:          column.Output == "label",
	})
	data := map[string]any{}
	var records []map[string]any
	for _, id := range run.ids {
		fields := aiFields(rows[id], ai.Fields)
		if len(fields) == 0 {
			return contracts.Output{}, contracts.Invalid("runtime_ai_source", "fields", "")
		}
		if run.batch {
			records = append(records, map[string]any{"recordId": id, "fields": fields})
		} else {
			data = fields
		}
	}
	if run.batch {
		data["records"] = records
	}
	addFieldDefinitions(data, ai.Fields, ai.FieldDefinitions)
	// The scene and the published Agent determine tool availability. The
	// Gateway rechecks the caller's authorization when the tool is invoked.
	var sources []ar.AIDataInput
	for _, source := range ai.Related {
		binding := target.bindings[source.Source]
		for _, provider := range target.app.Providers {
			if provider.ID != binding.Provider || !m.protocolProviderVisible(provider, p) {
				continue
			}
			ref := provider.Capability.Name + "@" + provider.Capability.Version
			if agent.AllTools || slices.Contains(agent.Tools, ref) {
				sources = append(sources, source)
			}
			break
		}
	}
	available, err := m.relatedTools(ctx, target.app, target.bindings, run, sources)
	if err != nil {
		return contracts.Output{}, err
	}
	value := contracts.Str(1, 1200)
	if column.Output == "label" {
		value = contracts.Enum(column.Labels...)
	}
	output := contracts.Object(map[string]*contracts.Schema{"value": value}, "value")
	return m.runAnalysis(ctx, run, column.Prompt, aiLocale(in), data, output, available)
}

// Read the authorized page once. A missing or duplicated selection invalidates the run.
func (m *Module) readTableAIListRows(ctx context.Context, target tableColumnTarget, run *componentRun, supplied map[string]any) (map[int64]map[string]any, error) {
	provider := target.policy.AI.RowProvider
	input, err := tableAIProviderInput(target.listInput, target.listPageSize, supplied)
	if err != nil {
		return nil, err
	}
	if filters, supplied := supplied["filters"]; supplied {
		for _, binding := range target.app.Providers {
			if binding.ID == provider && len(binding.Filters) > 0 {
				input["filters"] = filters
				break
			}
		}
	}
	result, err := m.providerCall(ctx, target.app, provider, input)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(result)
	var value any
	if err != nil || json.Unmarshal(raw, &value) != nil {
		return nil, contracts.Invalid("runtime_encoding", "provider.result", "")
	}
	if target.listPath != "" {
		data, _ := value.(map[string]any)
		value, err = ar.Evaluate(ar.Path(target.listPath), data)
		if err != nil {
			return nil, contracts.Invalid("runtime_result_path", "provider.resultPath", "")
		}
	}
	rows, ok := value.([]any)
	if !ok {
		return nil, contracts.Invalid("type", "provider.result", "array")
	}
	key := target.providerKey(provider)
	matching := map[int64]map[string]any{}
	for _, item := range rows {
		row, _ := item.(map[string]any)
		id := aiInteger(row, key)
		if _, ok := run.records[id]; ok {
			if matching[id] != nil {
				return nil, contracts.Invalid("duplicate", "recordId", "")
			}
			matching[id] = row
		}
	}
	if len(matching) != len(run.ids) {
		return nil, contracts.Problem("not_found")
	}
	return matching, nil
}

func tableAIProviderInput(mappings []ar.Mapping, pageSize int, supplied map[string]any) (contracts.Input, error) {
	input := contracts.Input{}
	if pageSize > 0 {
		input["pageSize"] = pageSize
	}
	for _, mapping := range mappings {
		if mapping.Value.Kind == "literal" {
			value, err := ar.Evaluate(mapping.Value, nil)
			if err != nil {
				return nil, contracts.Invalid("runtime_literal", "provider.input", "")
			}
			input[mapping.Target] = value
		} else if value, ok := supplied[mapping.Target]; ok {
			input[mapping.Target] = value
		}
	}
	for _, key := range []string{"pageSize", "limit"} {
		if inputInt(input[key]) > 100 {
			return nil, contracts.Invalid("maximum", key, "100")
		}
	}
	return input, nil
}

func (m *Module) readTableAIRelatedRows(ctx context.Context, target tableColumnTarget, parent int64, ids []int64) (map[int64]map[string]any, error) {
	ai := target.policy.AI
	if parent <= 0 {
		return nil, contracts.Invalid("minimum", "parentId", "1")
	}
	parentBinding := target.bindings[ai.Parent]
	parentRow, err := m.readAIProviderRoute(ctx, target.app, parentBinding, ai.ParentRoute, parent, false)
	if err != nil {
		return nil, err
	}
	if aiInteger(parentRow, target.providerKey(parentBinding.Provider)) != parent {
		return nil, contracts.Problem("not_found")
	}
	rows := map[int64]map[string]any{}
	for _, recordID := range ids {
		record, err := m.providerCall(ctx, target.app, ai.RowProvider, contracts.Input{ai.RowInput: recordID})
		if err != nil {
			return nil, err
		}
		row, err := normalized(record)
		if err != nil {
			return nil, err
		}
		if aiInteger(row, ai.ParentField) != parent || aiInteger(row, target.providerKey(ai.RowProvider)) != recordID {
			return nil, contracts.Problem("not_found")
		}
		rows[recordID] = row
	}
	return rows, nil
}

func (t tableColumnTarget) providerKey(id string) string {
	for _, provider := range t.app.Providers {
		if provider.ID == id {
			return provider.KeyField
		}
	}
	return ""
}
