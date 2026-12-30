package attendance

import c "horizon/foundation/kernel/capability/contracts"

const batchEntity = "attendance_batch"
const punchEntity = "attendance_punch"

func intakeEntities() []c.Entity {
	sys := func(name string, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeSystem, Type: t, Required: true}
	}
	biz := func(name string, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeBusiness, Type: t, Required: true}
	}
	ref := func(name string) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeReference, Type: c.TypeReference, Required: true}
	}
	rel := func(name, target, via string) c.Relation {
		return c.Relation{Name: name, Kind: "one", Target: target, Via: via, Required: true}
	}
	shared := []c.Attribute{sys("id", c.TypeInteger), sys("tenantId", c.TypeString), ref("organizationId"),
		{Name: "source", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"device", "wecom"}}}
	batch := c.Entity{Name: batchEntity, Domain: "attendance", Table: "attendance_batches", Key: "id", Description: "Source interval and immutable row-level decisions for an attendance import.",
		Attributes: append(shared, c.Attribute{Name: "status", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"preview", "committed"}},
			biz("fromDate", c.TypeDate), biz("untilDate", c.TypeDate), sys("timezone", c.TypeString), biz("devices", c.TypeString), sys("connectionKey", c.TypeString),
			c.Attribute{Name: "lines", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "array", Required: true, Sensitive: true},
			sys("matched", c.TypeInteger), sys("duplicates", c.TypeInteger), sys("errors", c.TypeInteger), sys("conflicts", c.TypeInteger),
			ref("createdBy"), sys("createdAt", c.TypeTimestamp),
			c.Attribute{Name: "committedBy", Kind: c.AttributeReference, Type: c.TypeReference, Nullable: true},
			c.Attribute{Name: "committedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true}),
		Relations:   []c.Relation{rel("organization", "organization", "organization_id"), rel("author", "account", "created_by"), {Name: "operator", Target: "account", Via: "committed_by", Kind: "one"}},
		States:      []c.State{{Name: "preview"}, {Name: "committed", Terminal: true}},
		Transitions: []c.Transition{{To: "preview", Capability: devicePreviewName}, {From: []string{"preview"}, To: "committed", Capability: deviceCommitName}, {To: "committed", Capability: wecomRecordName}, {To: "committed", Capability: hrmRecordName}}}
	punch := c.Entity{Name: punchEntity, Domain: "attendance", Table: "attendance_punches", Key: "id", Description: "A source observation without an attendance or payroll decision.",
		Attributes: append(shared, ref("employeeId"), biz("punchedAt", c.TypeTimestamp), c.Attribute{Name: "direction", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"in", "out", "unknown"}},
			sys("sourceKey", c.TypeString), ref("batchId"), sys("lineNo", c.TypeInteger), biz("deviceId", c.TypeString),
			c.Attribute{Name: "personNo", Kind: c.AttributeBusiness, Type: c.TypeString, Sensitive: true, Required: true}, biz("sourceNo", c.TypeString), biz("sourceType", c.TypeString),
			c.Attribute{Name: "sourceDetail", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true}, sys("receivedAt", c.TypeTimestamp)),
		Relations: []c.Relation{rel("employee", "hr_employee", "employee_id"), rel("batch", batchEntity, "batch_id")}}
	return []c.Entity{batch, punch}
}
