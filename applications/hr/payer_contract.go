package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	payerAssignName       = "hr.payer.assign"
	payerAssignmentEntity = "hr_payer_assignment"
	payerEntity           = "hr_payer"
	payerGrantEntity      = "hr_payer_grant"
	payerOptionsName      = "hr.payer.options"
	payerCreateName       = "hr.payer.create"
	payerGrantName        = "hr.payer.authorize"
	payerListName         = "hr.payer.list"
	payerGetName          = "hr.payer.get"
)

func (p Plugin) payerEntries() []registry.Entry {
	lookup := c.Object(fields{"search": c.Str(0, 255), "ids": c.Array(number(), 0, 100)})
	option := c.Object(fields{"id": number(), "code": c.Text(), "label": c.Text(), "active": c.Bool()}, "id", "code", "label", "active")
	row := c.Object(fields{"id": caseKey(), "name": c.Text(), "code": c.Text(), "operators": c.Int(0, 1<<53-1)}, "id", "name", "code", "operators")
	staff := func(day *c.Schema) *c.Schema {
		return c.ConfidentialField(many(c.Object(fields{"id": caseKey(), "name": c.Text(), "employeeNo": c.Text(), "day": day, "until": c.Text()}, "id", "name", "employeeNo", "day")))
	}
	entries := []registry.Entry{
		entry(payerAssignName, "Record the payroll entity of named employees from an effective date", "write", c.Object(fields{"payerId": number(), "day": dateSchema(), "employeeNos": c.ConfidentialField(c.Array(c.Str(1, 255), 1, 1<<31-1))}, "payerId", "day", "employeeNos"), ack(), c.Handler{ExecuteTx: p.assignPayer}, "hr.payer.assigned"),
		entry(payerOptionsName, "Select an authorized payroll entity", "read", lookup, c.Object(fields{"items": many(option)}, "items"), c.Handler{Execute: p.payerOptions}),
		entry(payerListName, "List payroll entities for administration", "read", c.Object(fields{}), c.Object(fields{"items": many(row), "unassigned": staff(actualDateOutput())}, "items"), c.Handler{Execute: p.listPayers}),
		entry(payerGetName, "Inspect payroll entity assignments and operators", "read", c.Object(fields{"id": caseKey()}, "id"), c.Object(fields{"id": caseKey(), "name": c.Text(), "code": c.Text(), "assignments": staff(dateSchema()), "grants": c.ConfidentialField(many(c.Object(fields{"id": number(), "code": c.Text(), "name": c.Text(), "changedAt": c.Text()}, "id", "code", "name", "changedAt")))}, "id", "name", "code", "grants"), c.Handler{Execute: p.getPayer}),
		entry(payerCreateName, "Register a payroll entity", "write", c.Object(fields{"code": c.Str(1, 255), "name": c.Str(1, 255)}, "code", "name"), ack(), c.Handler{ExecuteTx: p.createPayer}, "hr.payer.created"),
		entry(payerGrantName, "Assign or revoke a payroll operator", "write", c.Object(fields{"payerId": number(), "accountId": number(), "granted": c.Bool()}, "payerId", "accountId", "granted"), ack(), c.Handler{ExecuteTx: p.authorizePayer}, "hr.payer.authorizationChanged"),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = payerEntity
		d.Entities = []string{payerEntity, payerGrantEntity}
		if d.Name == payerAssignName || d.Name == payerListName || d.Name == payerGetName {
			d.Entities = append(d.Entities, employee, payerAssignmentEntity)
		}
		if d.Name == payerAssignName {
			d.Entity = payerAssignmentEntity
		}
		if d.Name == payerGrantName {
			d.Entity = payerGrantEntity
		}
	}
	return entries
}
