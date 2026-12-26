package applicationruntime

import (
	"encoding/json"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"slices"
	"sort"
)

// This catalog describes trusted deployed contracts, not an execution grant.
// Installation, channel and current authorization are checked again by Gateway.
func (m *Module) designContracts(p *identity.Principal, in contracts.Input) (contracts.Output, error) {
	if !p.CanPermanent("application.runtime.definition.contracts") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	definitions := map[string]any{}
	entities := map[string]bool{}
	for _, d := range m.Definitions {
		permission := ar.CapabilityPermission(d)
		memberAccess := permission == ar.AuthenticatedPermission && p.IsAuthenticatedMember()
		if (!memberAccess && !p.CanPermanent(d.Authority())) || slices.Contains(d.Tags, "internal-only") || slices.Contains(d.Tags, "system-only") {
			continue
		}
		definitions[d.Key()] = map[string]any{"name": d.Name, "version": d.Version, "entity": d.Entity, "permission": permission, "readOnly": d.ReadOnly, "risk": d.Risk, "input": d.Input, "output": d.Output}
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
			if !p.CanPermanent(app.Permission) && !m.canManageAuthenticatedDefinition(p, app, "application.runtime.definition.contracts") {
				continue
			}
			for _, component := range app.Components {
				allowed := true
				for _, permission := range component.Permissions {
					allowed = allowed && p.CanPermanent(permission)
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
		if len(raw) > 20000 {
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
