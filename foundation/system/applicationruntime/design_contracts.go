package applicationruntime

import (
	"context"
	"encoding/json"
	"horizon/foundation/ai/discovery"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	orchestration "horizon/foundation/kernel/workflow"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"slices"
	"sort"
)

// This catalog describes trusted deployed contracts, not an execution grant.
// Installation, channel and current authorization are checked again by Gateway.
func (m *Module) designContracts(ctx context.Context, q *dbgen.Queries, p *identity.Principal, in contracts.Input) (contracts.Output, error) {
	if !p.CanPermanent("application.runtime.definition.contracts") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	catalog := m.Definitions
	_, controlled := orchestration.CurrentDesign(ctx)
	query, search := in["query"].(string)
	if search && (in["kind"] != "capability" || in["name"] != nil) || !search && in["pageId"] != nil {
		return contracts.Output{}, contracts.Invalid("runtime_design_query", "query", "")
	}
	if controlled || search {
		var err error
		catalog, err = m.designBindings(ctx, q, p)
		if err != nil {
			return contracts.Output{}, err
		}
	}
	if search {
		return m.searchContracts(ctx, q, p, catalog, query, in)
	}
	can, err := p.PermanentAccess()
	if err != nil {
		return contracts.Output{}, err
	}
	definitions := map[string]any{}
	entities := map[string]bool{}
	for _, d := range catalog {
		permission := d.Permission
		memberAccess := ar.CapabilityPermission(d) == ar.AuthenticatedPermission && p.IsAuthenticatedMember()
		if memberAccess {
			permission = ar.AuthenticatedPermission
		}
		if (!memberAccess && !can(d.Authority())) || slices.Contains(d.Tags, "internal-only") || slices.Contains(d.Tags, "system-only") {
			continue
		}
		definitions[d.Key()] = map[string]any{"name": d.Name, "version": d.Version, "entity": d.Entity, "permission": permission, "authority": d.Authority(), "readOnly": d.ReadOnly, "risk": d.Risk, "input": d.Input, "output": d.Output}
		entities[d.Entity] = true
		for _, entity := range d.Entities {
			entities[entity] = true
		}
	}
	items := map[string]any{}
	switch in["kind"] {
	case "capability":
		items = definitions
	case "entity":
		for _, entity := range m.Entities {
			if !entities[entity.Name] {
				continue
			}
			fields := []map[string]any{}
			for _, field := range entity.Attributes {
				if !field.Sensitive {
					fields = append(fields, map[string]any{"name": field.Name, "type": field.Type, "kind": field.Kind, "required": field.Required, "enum": field.Enum})
				}
			}
			items[entity.Name] = map[string]any{"name": entity.Name, "key": entity.Key, "fields": fields}
		}
	case "layout", "element", "interaction":
		for _, item := range ar.UIContracts() {
			if item.Category == in["kind"] {
				items[item.Name+"@"+item.Version] = item
			}
		}
	case "component":
		for _, name := range ar.CoreFieldComponents() {
			items[name+"@2.0"] = map[string]any{"name": name, "version": "2.0", "source": "core", "configuration": "Runtime FieldV2"}
		}
		for _, app := range m.contributions() {
			if controlled || (!can(app.Permission) && !m.canManageAuthenticatedDefinition(p, app, "application.runtime.definition.contracts")) {
				// Controlled flows emit only the built-in typed renderers.
				continue
			}
			for _, component := range app.Components {
				allowed := true
				for _, permission := range component.Permissions {
					allowed = allowed && can(permission)
				}
				if allowed {
					items[component.Source+":"+component.Name+"@"+component.Version] = component
				}
			}
		}
	}
	if name, ok := in["name"].(string); ok {
		item, exists := items[name]
		if !exists {
			return contracts.Output{}, contracts.Problem("not_found")
		}
		raw, err := json.Marshal(item)
		if err != nil {
			return contracts.Output{}, contracts.Invalid("runtime_encoding", "contract", "")
		}
		if in["fragment"] == nil && len(raw) > 20000 {
			return contracts.Output{}, contracts.Invalid("maxBytes", "contract", "20000")
		}
		return contracts.Output{Data: map[string]any{"contract": item}}, nil
	}
	names := make([]string, 0, len(items))
	for name := range items {
		names = append(names, name)
	}
	sort.Strings(names)
	offset := min(int(inputInt(in["offset"])), len(names))
	end := min(offset+50, len(names))
	return contracts.Output{Data: map[string]any{"names": names[offset:end], "nextOffset": end, "hasMore": end < len(names)}}, nil
}

// inspectableProtocol is exclusively for model reads. Compilation always
// reloads the complete parent and never writes a caller's projection.
func (m *Module) inspectableProtocol(ctx context.Context, q *dbgen.Queries, p *identity.Principal, app ar.ApplicationV2) (*ar.ApplicationV3, error) {
	allowed, err := m.designBindings(ctx, q, p)
	if err != nil {
		return nil, err
	}
	can, err := p.PermanentAccess()
	if err != nil {
		return nil, err
	}
	projected := m.projectProtocol(*app.Protocol, p)
	providers := map[string]bool{}
	projected.Providers = slices.DeleteFunc(projected.Providers, func(item ar.Provider) bool {
		_, ok := allowed[refKey(item.Capability)]
		providers[item.ID] = ok
		return !ok
	})
	projected.Pages = slices.DeleteFunc(projected.Pages, func(page ar.PageV3) bool {
		if !can(page.Permission) || !protocolLayoutAccessible(page.Root, providers) {
			return true
		}
		return false
	})
	return projected, nil
}

// A mixed page can contain built-in AI actions and application reads.
// Expose only layout metadata, typed provider references and safe paths.
// No event payloads, literal defaults, component prompts or hidden actions
// are needed by an intent author.
func designPageMetadata(page ar.PageV3, providers []ar.Provider) map[string]any {
	bindings := []map[string]any{}
	kinds := []string{}
	walkDesignLayout(page.Root.Layout, func(l *ar.LayoutSpec, c *ar.ComponentSpec) {
		if c != nil {
			kinds = append(kinds, c.Kind+"@"+c.Version)
			return
		}
		for _, d := range l.Data {
			for _, provider := range providers {
				if d.Provider == provider.ID {
					bindings = append(bindings, map[string]any{"provider": provider.ID, "capability": provider.Capability, "keyField": provider.KeyField})
				}
			}
		}
	})
	return map[string]any{"id": page.ID, "route": page.Route, "layoutVersion": page.LayoutVersion, "titleKey": page.TitleKey, "bindings": bindings, "components": kinds}
}
func designProviderMetadata(p ar.Provider) map[string]any {
	paths := map[string]string{}
	for _, binding := range p.Input {
		if binding.Value.Kind == "path" {
			paths[binding.Target] = binding.Value.Path
		}
	}
	return map[string]any{"id": p.ID, "capability": p.Capability, "keyField": p.KeyField, "pagination": p.Pagination, "paths": paths}
}

func (m *Module) searchContracts(ctx context.Context, q *dbgen.Queries, p *identity.Principal, catalog map[string]contracts.Definition, text string, in contracts.Input) (contracts.Output, error) {
	query := discovery.Query{Text: text}
	if parent, version, ok := orchestration.DesignParent(ctx); ok {
		query.Semantic = &ar.SemanticContext{ApplicationID: parent}
		if pageID, hasPage := in["pageId"].(string); hasPage {
			row, err := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{TenantID: p.TenantID, ApplicationID: parent, Version: version})
			if err != nil {
				return contracts.Output{}, err
			}
			app, err := decodeDefinition(row.Definition)
			if err != nil {
				return contracts.Output{}, err
			}
			if !p.CanPermanent(app.Permission) || app.Protocol == nil {
				return contracts.Output{}, contracts.Problem("forbidden")
			}
			protocol, err := m.inspectableProtocol(ctx, q, p, app)
			if err != nil {
				return contracts.Output{}, err
			}
			for _, page := range protocol.Pages {
				if page.ID != pageID {
					continue
				}
				query.Semantic.PageID = page.ID
				for _, ref := range ar.ProtocolPageCapabilityRefs(page) {
					if _, ok := catalog[refKey(ref)]; !ok {
						continue
					}
					query.Semantic.AvailableActions = append(query.Semantic.AvailableActions, ar.SemanticAction{Capability: ref})
				}
				walkDesignLayout(page.Root.Layout, func(layout *ar.LayoutSpec, component *ar.ComponentSpec) {
					if component != nil {
						return
					}
					for _, data := range layout.Data {
						for _, provider := range protocol.Providers {
							if provider.ID == data.Provider {
								query.Semantic.AvailableActions = append(query.Semantic.AvailableActions, ar.SemanticAction{Capability: provider.Capability})
							}
						}
					}
				})
			}
			if query.Semantic.PageID == "" {
				return contracts.Output{}, contracts.Problem("not_found")
			}
		}
	} else if in["pageId"] != nil {
		return contracts.Output{}, contracts.Invalid("runtime_design_query", "pageId", "")
	}
	defs := make([]contracts.Definition, 0, len(catalog))
	for _, d := range catalog {
		defs = append(defs, d)
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Key() < defs[j].Key() })
	targets, ranked := discovery.NewIndex(defs).SearchTargets(query, len(defs))
	offset := min(int(inputInt(in["offset"])), len(ranked))
	end := min(offset+50, len(ranked))
	visible := ranked[offset:end]
	for index := range targets {
		targets[index].Refs = slices.DeleteFunc(targets[index].Refs, func(ref string) bool { return !slices.Contains(visible, ref) })
	}
	result := map[string]any{"names": visible, "targets": targets, "nextOffset": end, "hasMore": end < len(ranked)}
	raw, err := json.Marshal(result)
	if err != nil {
		return contracts.Output{}, err
	}
	if in["fragment"] == nil && len(raw) > 20000 {
		return contracts.Output{}, contracts.Invalid("maxBytes", "contract", "20000")
	}
	return contracts.Output{Data: result}, nil
}
