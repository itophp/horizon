package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	payPlanEntity      = "hr_pay_plan"
	payPlanListName    = "hr.payPlan.list"
	payPlanGetName     = "hr.payPlan.get"
	payPlanOptionsName = "hr.payPlan.options"
	payPlanPreviewName = "hr.payPlan.preview"
	payPlanRequestName = "hr.payPlan.request"
	payPlanReviewName  = "hr.payPlan.review"
	payPlanApplyName   = "hr.payPlan.apply"
)

func payPlanEntities() []c.Entity {
	field := func(name string, kind c.AttributeKind, typ c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: kind, Type: typ, Required: true}
	}
	ref := func(name string, required bool) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeReference, Type: c.TypeReference, Required: required, Nullable: !required}
	}
	enum := func(name string, values ...string) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: values}
	}
	rel := func(name, target, via string, required bool) c.Relation {
		return c.Relation{Name: name, Target: target, Kind: "one", Via: via, Required: required}
	}
	return []c.Entity{{
		Name: payPlanEntity, Domain: "hr", Table: "hr_pay_plans", Key: "id",
		Description: "One version of payer-specific compensation rules with a sample calculation and a separate reviewer.",
		Attributes: []c.Attribute{
			field("id", c.AttributeSystem, c.TypeInteger), field("tenantId", c.AttributeSystem, c.TypeString), ref("organizationId", true), ref("payerId", true),
			field("code", c.AttributeBusiness, c.TypeString), field("name", c.AttributeBusiness, c.TypeString),
			field("version", c.AttributeBusiness, c.TypeInteger), field("revision", c.AttributeSystem, c.TypeInteger),
			{Name: "stage", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"pending", "approved", "rejected", "effective"}},
			field("effectiveDate", c.AttributeBusiness, c.TypeDate), ref("departmentId", false), ref("jobId", false),
			enum("payType", "monthly", "hourly"), enum("basis", "monthly", "daily", "hourly"), enum("incentive", "none", "included", "extra"),
			enum("rounding", "halfUp", "truncate"), field("cost", c.AttributeBusiness, c.TypeString),
			{Name: "items", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "array", Required: true, Sensitive: true},
			{Name: "trial", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			ref("createdBy", true), field("createdAt", c.AttributeSystem, c.TypeTimestamp), ref("reviewedBy", false),
			{Name: "reviewedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true},
			{Name: "reviewNote", Kind: c.AttributeBusiness, Type: c.TypeString, Nullable: true, Sensitive: true},
			ref("appliedBy", false), {Name: "appliedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true},
		},
		Relations: []c.Relation{rel("organization", "organization", "organization_id", true), rel("payer", payerEntity, "payer_id", true),
			rel("department", "department", "department_id", false), rel("job", catalogEntity, "job_id", false),
			rel("author", "account", "created_by", true), rel("reviewer", "account", "reviewed_by", false), rel("operator", "account", "applied_by", false)},
		States: []c.State{{Name: "pending"}, {Name: "approved"}, {Name: "rejected", Terminal: true}, {Name: "effective", Terminal: true}},
		Transitions: []c.Transition{{To: "pending", Capability: payPlanRequestName}, {From: []string{"pending"}, To: "approved", Capability: payPlanReviewName},
			{From: []string{"pending"}, To: "rejected", Capability: payPlanReviewName}, {From: []string{"approved"}, To: "effective", Capability: payPlanApplyName}},
	}}
}

func (p Plugin) payPlanEntries() []registry.Entry {
	name := c.Str(1, 255)
	count := c.Int(0, 1<<53-1)
	stage := c.Enum("pending", "approved", "rejected", "effective")
	basis, incentive, rounding := c.Enum("monthly", "daily", "hourly"), c.Enum("none", "included", "extra"), c.Enum("halfUp", "truncate")
	items := many(c.Object(fields{"code": name, "name": name, "kind": c.Enum("allowance", "bonus", "deduction", "employer"),
		"source": c.Enum("profile", "attendance", "approved", "tax"), "unit": c.Enum("amount", "day", "hour", "count"), "visible": c.Bool()},
		"code", "name", "kind", "source", "unit", "visible"))
	amount := c.Str(1, 16)
	sample := c.Object(fields{"rate": amount, "quantity": amount, "fullDays": amount,
		"lines": many(c.Object(fields{"rate": amount, "quantity": amount}, "rate"))}, "rate", "quantity", "lines")
	trial := c.BusinessField(c.Object(fields{"token": c.BusinessField(caseKey()), "sample": sample, "base": c.Text(), "amounts": many(c.Text()),
		"gross": c.Text(), "deduction": c.Text(), "net": c.Text(), "employer": c.Text()}, "token", "sample", "base", "amounts", "gross", "deduction", "net", "employer"))
	definition := c.BusinessField(c.Object(fields{"baseVersion": count, "payerId": number(), "departmentId": number(), "jobId": number(), "code": name, "name": name,
		"effectiveDate": dateSchema(), "basis": basis, "incentive": incentive, "rounding": rounding, "cost": name, "items": items, "sample": sample},
		"baseVersion", "payerId", "code", "name", "effectiveDate", "basis", "incentive", "rounding", "cost", "items", "sample"))
	lookup := c.Object(fields{"search": c.Str(0, 255), "ids": c.Array(number(), 0, 100), "payerId": number(), "departmentId": number(), "jobId": number(),
		"day": dateSchema(), "payType": c.Enum("monthly", "hourly")}, "payerId", "departmentId", "day", "payType")
	option := c.Object(fields{"id": number(), "label": name, "code": name, "active": c.Bool(), "basis": basis, "incentive": incentive, "version": number(),
		"items": items}, "id", "label", "code", "active", "basis", "incentive", "version", "items")
	summary := fields{"id": caseKey(), "name": name, "code": name, "version": number(), "stage": stage, "effectiveDate": dateSchema(), "basis": basis, "incentive": incentive,
		"payer": c.Text(), "department": c.Text(), "job": c.Text()}
	row := c.Object(summary, "id", "name", "code", "version", "stage", "effectiveDate", "basis", "incentive", "payer", "department", "job")
	detail := fields{"revision": number(), "payerId": number(), "departmentId": number(), "jobId": number(), "rounding": rounding, "cost": name,
		"items": items, "trial": trial, "author": c.Text(), "reviewer": c.Text(), "operator": c.Text(), "reviewNote": c.Text(), "createdAt": c.Text(),
		"reviewedAt": c.Text(), "appliedAt": c.Text(), "own": c.Bool(), "due": c.Bool(), "latest": c.Bool()}
	for k, v := range summary {
		detail[k] = v
	}
	filters, _ := payPlanFilters()
	list := c.Object(fields{"page": c.Int(1, 1000000), "pageSize": c.Int(1, 100), "filters": filters})
	result := c.Object(fields{"page": number(), "pageSize": number(), "total": count, "pending": count, "approved": count, "effective": count, "items": many(row)},
		"page", "pageSize", "total", "pending", "approved", "effective", "items")
	records := []registry.Entry{
		entry(payPlanListName, "List compensation plan versions", "read", list, result, c.Handler{Execute: p.payPlanList}),
		entry(payPlanGetName, "Inspect compensation rules and sample amounts", "read", c.Object(fields{"id": caseKey()}, "id"),
			c.BusinessField(c.Object(detail, "id", "name", "stage", "trial", "revision", "items", "version", "own", "due", "latest")), c.Handler{Execute: p.payPlanGet}),
		entry(payPlanOptionsName, "Select effective compensation rules for an assignment", "read", lookup, c.BusinessField(c.Object(fields{"items": many(option)}, "items")), c.Handler{Execute: p.payPlanOptions}),
		entry(payPlanPreviewName, "Calculate a compensation plan sample", "read", c.Object(fields{"definition": definition}, "definition"), trial, c.Handler{Execute: p.payPlanPreview}),
		entry(payPlanRequestName, "Submit a tested compensation plan version", "write", c.Object(fields{"definition": definition, "token": c.BusinessField(caseKey())}, "definition", "token"), ack(), c.Handler{ExecuteTx: p.payPlanRequest}, "hr.payPlan.requested"),
		entry(payPlanReviewName, "Independently review a compensation plan version", "confirm", changeInput(fields{"approve": c.Bool(), "note": c.BusinessField(c.Text())}, "approve", "note"), ack(), c.Handler{ExecuteTx: p.payPlanReview}, "hr.payPlan.reviewed"),
		entry(payPlanApplyName, "Confirm an approved compensation plan on or after its effective date", "confirm", changeInput(nil), ack(), c.Handler{ExecuteTx: p.payPlanApply}, "hr.payPlan.applied"),
	}
	for i := range records {
		d := &records[i].Definition
		d.Entity = payPlanEntity
		d.Entities = []string{payPlanEntity, payerEntity, payerGrantEntity, catalogEntity, "department"}
	}
	return records
}
