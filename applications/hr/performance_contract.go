package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	performanceEntity = "hr_performance_version"
	indicatorKind     = "indicator"
	templateKind      = "performanceTemplate"
)

func performanceEntities() []c.Entity {
	return []c.Entity{{
		Name: performanceEntity, Domain: "hr", Table: "hr_performance_versions", Key: "id",
		Description: "Immutable organization-specific indicator or performance template version. Templates pin their indicators by version.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "organizationId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "kind", Kind: c.AttributeBusiness, Type: c.TypeEnum, Enum: []string{indicatorKind, templateKind}, Required: true},
			{Name: "recordId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "revision", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "released", Kind: c.AttributeBusiness, Type: c.TypeBoolean, Required: true},
			{Name: "definition", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			{Name: "createdBy", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "createdAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		},
		Relations: []c.Relation{
			{Name: "organization", Target: "organization", Kind: "one", Via: "organization_id", Required: true},
			{Name: "author", Target: "account", Kind: "one", Via: "created_by", Required: true},
		},
	}}
}

type performanceService struct {
	Plugin
	kind string
}

func (p Plugin) performanceEntries() []registry.Entry {
	return append(performanceService{p, indicatorKind}.entries(), performanceService{p, templateKind}.entries()...)
}

func performanceFilters() *c.Schema {
	return c.ListFilters(map[string]c.ListFilterRule{"keyword": {Value: c.Str(1, 255), Conditions: []string{"contains"}}})
}

var indicatorText = []string{"source", "window", "unit", "target", "scoring", "evidence"}

func (p performanceService) entries() []registry.Entry {
	prefix := "hr." + p.kind + "."
	kind, name, weight := c.Enum(p.kind), c.Str(1, 255), c.Int(0, 10000)
	cycle, direction := c.Enum("monthly", "quarterly", "annual"), c.Enum("higher", "lower", "milestone")
	status := c.Enum("draft", "active", "historical", "superseded")
	summary := fields{"id": caseKey(), "kind": kind, "name": name, "scope": c.Text(), "revision": number(), "activeRevision": c.Int(0, 1<<53-1), "status": status, "updatedAt": c.Text()}
	content := fields{"name": name, "scope": c.Text()}
	required := []string{"name", "scope"}
	if p.kind == indicatorKind {
		summary["direction"] = direction
		content["direction"], content["ownerId"], content["weightBps"] = direction, number(), weight
		content["lowerLimit"], content["upperLimit"] = c.Text(), c.Text()
		required = append(required, "direction", "ownerId", "weightBps", "lowerLimit", "upperLimit")
		for _, key := range indicatorText {
			content[key] = c.Text()
			required = append(required, key)
		}
	} else {
		summary["cycle"] = cycle
		content["cycle"] = cycle
		content["indicators"] = many(c.Object(fields{"versionId": number(), "weightBps": weight}, "versionId", "weightBps"))
		required = append(required, "cycle", "indicators")
	}
	row := c.Object(summary, "id", "kind", "name", "scope", "revision", "activeRevision", "status", "updatedAt")
	list := c.Object(fields{"filters": performanceFilters(), "page": c.Int(1, 1000000), "pageSize": c.Int(1, 100)})
	result := c.Object(fields{"kind": kind, "page": number(), "pageSize": number(), "total": c.Int(0, 1<<53-1), "items": many(row)}, "kind", "page", "pageSize", "total", "items")
	detail := fields{"versionId": number(), "latestRevision": number(), "author": c.Text(), "versions": many(c.Object(fields{"revision": number(), "status": status}, "revision", "status"))}
	for key, schema := range summary {
		detail[key] = schema
	}
	for key, schema := range content {
		detail[key] = schema
	}
	if p.kind == indicatorKind {
		detail["owner"] = c.Text()
		detail["weight"] = c.Text()
	} else {
		detail["totalWeight"] = c.Text()
		detail["indicators"] = many(c.Object(fields{"versionId": number(), "name": name, "revision": number(), "weightBps": weight, "weight": c.Text()}, "versionId", "name", "revision", "weightBps", "weight"))
	}
	payload := fields{"definition": c.BusinessField(c.Object(content, required...))}
	records := []registry.Entry{
		entry(prefix+"list", "List "+p.kind+" versions in this organization", "read", list, result, c.Handler{Execute: p.list}),
		entry(prefix+"get", "Read a "+p.kind+" version", "read", c.Object(fields{"id": caseKey(), "viewRevision": c.Str(1, 20)}, "id"), c.BusinessField(c.Object(detail, "id", "name", "kind", "status", "revision", "versions", "latestRevision")), c.Handler{Execute: p.get}),
		entry(prefix+"create", "Create a "+p.kind, "write", c.Object(payload, "definition"), ack(), c.Handler{ExecuteTx: p.create}, prefix+"created"),
		entry(prefix+"update", "Save a new "+p.kind+" version", "write", changeInput(fields{"definition": payload["definition"]}, "definition"), ack(), c.Handler{ExecuteTx: p.update}, prefix+"updated"),
	}
	if p.kind == indicatorKind {
		option := c.Object(fields{"id": number(), "label": name, "code": c.Text(), "weightBps": weight}, "id", "label", "code", "weightBps")
		records = append(records, entry(prefix+"options", "Select an indicator version", "read", c.Object(fields{"search": c.Str(0, 255), "ids": c.Array(number(), 0, 100)}), c.Object(fields{"items": many(option)}, "items"), c.Handler{Execute: p.options}))
	} else {
		records = append(records, entry(prefix+"activate", "Activate a weighted performance template", "write", changeInput(nil), ack(), c.Handler{ExecuteTx: p.activate}, prefix+"activated"))
	}
	for i := range records {
		d := &records[i].Definition
		d.Entity = performanceEntity
		switch d.Name {
		case prefix + "get", prefix + "create", prefix + "update", prefix + "activate":
			d.ObjectKey = p.kind
			d.ObjectEvents = d.SuccessEvents
		}
		d.Entities = []string{performanceEntity}
	}
	return records
}
