package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const catalogEntity = "hr_catalog_entry"

// Bind the type at registration. A caller cannot switch a job action
// to a grade action by supplying a different kind or another row ID.
type catalogService struct {
	Plugin
	kind string
}

func catalogName(kind, action string) string { return "hr." + kind + "." + action }

func catalogDefinition() c.Entity {
	return c.Entity{Name: catalogEntity, Domain: "hr", Table: "hr_catalog_entries", Key: "id", Description: "Organization-specific job or grade with a stable identifier and retained historical references.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "organizationId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "kind", Kind: c.AttributeBusiness, Type: c.TypeEnum, Enum: []string{"job", "grade"}, Required: true},
			{Name: "code", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true},
			{Name: "name", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true},
			{Name: "active", Kind: c.AttributeBusiness, Type: c.TypeBoolean, Required: true},
			{Name: "revision", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "createdAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
			{Name: "updatedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		},
		Relations: []c.Relation{{Name: "organization", Target: "organization", Kind: "one", Via: "organization_id", Required: true}}}
}

func (p Plugin) catalogEntries() []registry.Entry {
	return append(catalogService{p, "job"}.entries(), catalogService{p, "grade"}.entries()...)
}
func (p catalogService) entries() []registry.Entry {
	kind := c.Enum(p.kind)
	name := c.Str(1, 255)
	state := c.Enum("active", "disabled")
	row := c.Object(fields{"id": caseKey(), "kind": kind, "code": name, "name": name, "revision": number(), "active": c.Bool(), "status": state, "updatedAt": c.Text()}, "id", "kind", "code", "name", "revision", "active", "status", "updatedAt")
	filters, _ := catalogFilters()
	list := c.Object(fields{"filters": filters, "page": c.Int(1, 1000000), "pageSize": c.Int(1, 100)})
	count := c.Int(0, 1<<53-1)
	result := c.Object(fields{"kind": kind, "page": number(), "pageSize": number(), "total": count, "active": count, "disabled": count, "items": many(row)}, "kind", "page", "pageSize", "total", "active", "disabled", "items")
	lookup := c.Object(fields{"search": c.Str(0, 255), "ids": c.Array(number(), 0, 100)})
	option := c.Object(fields{"id": number(), "label": name, "code": name, "active": c.Bool()}, "id", "label", "code", "active")
	records := []registry.Entry{
		entry(catalogName(p.kind, "list"), "List "+p.kind+"s in the current organization", "read", list, result, c.Handler{Execute: p.catalogList}),
		entry(catalogName(p.kind, "get"), "Read a "+p.kind, "read", c.Object(fields{"id": caseKey()}, "id"), row, c.Handler{Execute: p.catalogGet}),
		entry(catalogName(p.kind, "options"), "Select a standard "+p.kind, "read", lookup, c.Object(fields{"items": many(option)}, "items"), c.Handler{Execute: p.catalogOptions}),
		entry(catalogName(p.kind, "create"), "Create a "+p.kind, "write", c.Object(fields{"code": name, "name": name}, "code", "name"), ack(), c.Handler{ExecuteTx: p.catalogCreate}, "hr.catalog.created"),
		entry(catalogName(p.kind, "update"), "Edit a "+p.kind, "write", changeInput(fields{"code": name, "name": name}, "code", "name"), ack(), c.Handler{ExecuteTx: p.catalogUpdate}, "hr.catalog.updated"),
		entry(catalogName(p.kind, "setActive"), "Enable or disable a "+p.kind, "write", changeInput(fields{"active": c.Bool()}, "active"), ack(), c.Handler{ExecuteTx: p.catalogSetActive}, "hr.catalog.activationChanged"),
	}
	for i := range records {
		d := &records[i].Definition
		d.Entity = catalogEntity
		switch d.Name {
		case catalogName(p.kind, "get"), catalogName(p.kind, "create"), catalogName(p.kind, "update"), catalogName(p.kind, "setActive"):
			d.ObjectKey = p.kind
			d.ObjectEvents = d.SuccessEvents
		}
		d.Entities = []string{catalogEntity}
	}
	return records
}
