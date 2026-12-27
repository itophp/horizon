package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	capacityEntity     = "hr_capacity_adjustment"
	capacityListName   = "hr.capacity.list"
	capacityAdjustName = "hr.capacity.adjust"
)

func capacityEntities() []c.Entity {
	ref := func(name string) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeReference, Type: c.TypeReference, Required: true}
	}
	return []c.Entity{{
		Name: capacityEntity, Domain: "hr", Table: "hr_capacity_adjustments", Key: "id",
		Description: "A recorded departmental headcount for a job from its effective month.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			ref("organizationId"), ref("departmentId"), ref("jobId"),
			{Name: "effectiveMonth", Kind: c.AttributeBusiness, Type: c.TypeDate, Required: true},
			{Name: "headcount", Kind: c.AttributeBusiness, Type: c.TypeInteger, Required: true},
			ref("createdBy"), {Name: "createdAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		},
		Relations: []c.Relation{
			{Name: "organization", Target: "organization", Via: "organization_id", Kind: "one", Required: true},
			{Name: "department", Target: "department", Via: "department_id", Kind: "one", Required: true},
			{Name: "job", Target: catalogEntity, Via: "job_id", Kind: "one", Required: true},
			{Name: "author", Target: "account", Via: "created_by", Kind: "one", Required: true},
		},
	}}
}

func (p Plugin) capacityEntries() []registry.Entry {
	month := c.Str(7, 7)
	count := c.Int(0, 1<<53-1)
	row := c.Object(fields{
		"id": number(), "departmentId": number(), "jobId": number(), "department": c.Text(), "job": c.Text(),
		"baseId": number(), "since": month, "headcount": count, "occupied": count, "vacancies": count, "excess": count,
		"arrivals": count, "incoming": count, "outgoing": count, "status": c.Enum("unmatched", "unplanned", "vacant", "over", "full"),
	}, "id", "occupied", "arrivals", "incoming", "outgoing", "status")
	change := c.Object(fields{"id": number(), "department": c.Text(), "job": c.Text(), "headcount": count, "createdAt": c.Text(), "author": c.Text()},
		"id", "department", "job", "headcount", "createdAt", "author")
	list := c.Object(fields{
		"month": month, "cutoff": dateSchema(), "items": c.ConfidentialField(many(row)), "history": c.ConfidentialField(many(change)),
		"headcount": count, "occupied": count, "vacancies": count, "excess": count, "unplanned": count, "unmatched": count,
	}, "month", "cutoff", "items", "history", "headcount", "occupied", "vacancies", "excess", "unplanned", "unmatched")
	adjustment := c.Object(fields{"month": month, "departmentId": number(), "jobId": number(), "headcount": count, "baseId": count}, "month", "departmentId", "jobId", "headcount", "baseId")
	entries := []registry.Entry{
		entry(capacityListName, "Compare departmental headcount plans with effective job assignments", "read", c.Object(fields{"month": month}), list, c.Handler{Execute: p.listCapacity}),
		entry(capacityAdjustName, "Record a monthly departmental headcount adjustment", "write", adjustment, c.Object(fields{"id": number()}, "id"), c.Handler{ExecuteTx: p.adjustCapacity}, "hr.capacity.adjusted"),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = capacityEntity
		d.Entities = []string{capacityEntity, catalogEntity, "department"}
		if d.Name == capacityListName {
			d.Entities = append(d.Entities, employee, onboarding, changeEntity)
		}
	}
	return entries
}
