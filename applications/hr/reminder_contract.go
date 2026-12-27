package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	reminderListName      = "hr.reminder.list"
	reminderSendName      = "hr.reminder.send"
	reminderClaimName     = "hr.reminder.claim"
	reminderReceiptName   = "hr.reminder.receipt"
	reminderGetExpiryName = "hr.reminder.getExpiry"
	reminderSetExpiryName = "hr.reminder.setExpiry"
	reminderEntity        = "hr_reminder_delivery"
)

func reminderEntities() []c.Entity {
	return []c.Entity{{
		Name: reminderEntity, Domain: "hr", Table: "hr_reminder_deliveries", Key: "id",
		Description: "Daily delivery reservation and channel receipt for a personnel case owner.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "recipientId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "actorId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "serviceDay", Kind: c.AttributeBusiness, Type: c.TypeDate, Required: true},
			{Name: "channel", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"inbox", "wecom"}},
			{Name: "state", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"sending", "awaiting", "submitted", "failed", "unknown"}},
			{Name: "invocationId", Kind: c.AttributeSystem, Type: c.TypeString, Nullable: true},
			{Name: "createdAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
			{Name: "updatedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		},
		Relations: []c.Relation{
			{Name: "recipient", Target: "account", Kind: "one", Via: "recipient_id", Required: true},
			{Name: "actor", Target: "account", Kind: "one", Via: "actor_id", Required: true},
		},
		States: []c.State{{Name: "sending"}, {Name: "awaiting"}, {Name: "submitted"}, {Name: "failed"}, {Name: "unknown"}},
		Transitions: []c.Transition{
			{To: "sending", Capability: reminderClaimName},
			{From: []string{"failed"}, To: "sending", Capability: reminderClaimName},
			{From: []string{"sending"}, To: "awaiting", Capability: reminderReceiptName},
			{From: []string{"sending"}, To: "submitted", Capability: reminderReceiptName},
			{From: []string{"sending"}, To: "failed", Capability: reminderReceiptName},
			{From: []string{"sending"}, To: "unknown", Capability: reminderReceiptName},
		},
	}}
}

var reminderKinds = []string{"arrival", "probation", "agreement", "birthday", "anniversary", "document", "departure", "transfer"}

func (p Plugin) reminderEntries() []registry.Entry {
	item := c.Object(fields{
		"id": caseKey(), "owner": c.Text(), "name": c.Text(), "kind": c.Enum(reminderKinds...),
		"target": caseKey(), "arrival": c.Bool(), "employee": c.Bool(), "due": dateSchema(), "days": c.Int(-3652058, 3652058),
		"document": c.Text(),
	}, "id", "owner", "name", "kind", "target", "arrival", "employee", "due", "days")
	state := c.Enum("available", "sending", "awaiting", "submitted", "failed", "unknown", "closed", "cancelled")
	recipient := c.Object(fields{"recipient": number(), "owner": c.Text(), "count": number(), "inbox": state, "wecom": state, "approvalId": number()}, "recipient", "owner", "count", "inbox", "wecom")
	listing := fields{"today": dateSchema(), "total": c.Int(0, 1<<53-1), "items": c.ConfidentialField(many(item)), "recipients": c.ConfidentialField(many(recipient))}
	for _, kind := range reminderKinds {
		listing[kind] = c.Int(0, 1<<53-1)
	}
	target := c.Object(fields{"recipient": number(), "day": dateSchema(), "channel": c.Enum("inbox", "wecom")}, "recipient", "day", "channel")
	receipt := c.Object(fields{"id": caseKey(), "state": c.Enum("awaiting", "submitted", "failed", "unknown"), "invocationId": caseKey()}, "id", "state")
	expiry := c.Object(fields{"id": caseKey(), "revision": number(), "idExpiry": c.ConfidentialField(c.Text())}, "id", "revision", "idExpiry")
	entries := []registry.Entry{
		entry(reminderListName, "Read daily HR reminders and their delivery status", "read", c.Object(fields{"summaryOnly": c.Bool()}),
			c.Object(listing, "today", "total", "items", "recipients"), c.Handler{Execute: p.reminders}),
		humanDecision(composite(entry(reminderSendName, "Send one daily reminder to an authorized case owner", "confirm", target, receipt, c.Handler{Execute: p.sendReminder}, "hr.reminder.dispatched"))),
		private(entry(reminderClaimName, "Reserve a daily HR reminder delivery", "confirm", target, c.Object(fields{"id": caseKey()}, "id"), c.Handler{ExecuteTx: p.claimReminder}, "hr.reminder.claimed"), reminderSendName),
		private(entry(reminderReceiptName, "Record the outcome of an HR reminder delivery", "confirm", receipt, receipt, c.Handler{ExecuteTx: p.receiveReminder}, "hr.reminder.recorded"), reminderSendName),
		entry(reminderGetExpiryName, "Check the recorded ID expiry date", "dossier", c.Object(fields{"id": caseKey()}, "id"), expiry, c.Handler{Execute: p.getExpiry}),
		entry(reminderSetExpiryName, "Supplement a missing ID expiry date", "write", changeInput(fields{"idExpiry": c.ConfidentialField(dateSchema())}, "idExpiry"), ack(), c.Handler{ExecuteTx: p.setExpiry}, "hr.employee.expiryAdded"),
	}
	for i := range entries {
		d := &entries[i].Definition
		switch d.Name {
		case reminderGetExpiryName, reminderSetExpiryName:
			d.Entity = employee
			d.Entities = []string{employee, onboarding}
		case reminderReceiptName:
			d.Entity = reminderEntity
			d.Entities = []string{reminderEntity}
		default:
			d.Entity = reminderEntity
			d.Entities = []string{reminderEntity, employee, onboarding, changeEntity, agreementEntity}
		}
	}
	return entries
}
