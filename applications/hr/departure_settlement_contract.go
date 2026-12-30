package hr

import (
	"maps"
	"slices"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	settlementEntity     = "hr_departure_settlement"
	settlementGetName    = "hr.settlement.get"
	settlementSaveName   = "hr.settlement.save"
	settlementReviewName = "hr.settlement.review"
	settlementPayName    = "hr.settlement.pay"
	settlementAdjustName = "hr.settlement.adjust"
)

func settlementDeclaration() c.Entity {
	return c.Entity{Name: settlementEntity, Domain: "hr", Table: "hr_departure_settlements", Key: "changeId",
		Description: "Reviewed final pay and separately attested payment receipts for one approved departure.",
		Attributes: []c.Attribute{
			{Name: "changeId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "stage", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"draft", "pending", "returned", "approved"}},
			{Name: "revision", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "preparedBy", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "basis", Kind: c.AttributeSystem, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "sheet", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			{Name: "history", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "array", Required: true, Sensitive: true},
			{Name: "payments", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "array", Required: true, Sensitive: true},
			{Name: "updatedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		},
		Relations: []c.Relation{
			{Name: "change", Target: changeEntity, Kind: "one", Via: "change_id", Required: true},
			{Name: "preparer", Target: "account", Kind: "one", Via: "prepared_by", Required: true},
		},
		States: []c.State{{Name: "draft"}, {Name: "pending"}, {Name: "returned"}, {Name: "approved"}},
		Transitions: []c.Transition{
			{To: "draft", Capability: settlementSaveName}, {To: "pending", Capability: settlementSaveName},
			{From: []string{"pending", "returned", "approved"}, To: "draft", Capability: settlementSaveName},
			{From: []string{"draft", "returned", "approved"}, To: "pending", Capability: settlementSaveName},
			{From: []string{"pending"}, To: "approved", Capability: settlementReviewName},
			{From: []string{"pending"}, To: "returned", Capability: settlementReviewName},
		},
	}
}

func (p Plugin) settlementEntries() []registry.Entry {
	complete := func(f fields) *c.Schema { return c.Object(f, slices.Sorted(maps.Keys(f))...) }
	line := complete(fields{"kind": c.Enum("earning", "deduction", "expense", "loan"), "name": c.Text(), "period": c.Text(), "quantity": c.Text(), "unitPrice": c.Text(), "amount": c.Text(), "source": c.Text()})
	sheet := fields{"id": caseKey(), "revision": c.Int(0, 1<<53-1), "start": c.Text(), "cutoff": c.Text(),
		"basis": c.Str(64, 64), "differenceReason": c.ConfidentialField(c.Text()), "note": c.ConfidentialField(c.Text()),
		"attendance": c.ConfidentialField(c.Text()), "days": c.ConfidentialField(c.Text()), "minutes": c.ConfidentialField(c.Text()),
		"lines": c.ConfidentialField(many(line))}
	save := maps.Clone(sheet)
	save["submit"] = c.Bool()
	required := slices.Sorted(maps.Keys(save))
	save["fullDays"] = c.ConfidentialField(c.Text())
	for _, key := range []string{"gross", "net", "deduction", "paid", "due", "reviewNote", "trial", "fullDays"} {
		sheet[key] = c.Text()
	}
	sheet["stage"] = c.Enum("draft", "pending", "returned", "approved", "stale")
	sheet["own"] = c.Bool()
	sheet["canEdit"] = c.Bool()
	sheet["canPay"] = c.Bool()
	sheet["payments"] = many(complete(fields{"day": dateSchema(), "amount": c.Text(), "reference": c.Text(), "actor": c.Text(), "at": c.Text()}))
	adjustment := fields{"kind": c.Enum("supplement", "reversal"), "day": dateSchema(), "amount": c.Text(), "reference": c.Text(), "note": c.Text(), "actor": c.Text(), "at": c.Text()}
	sheet["adjustments"] = many(complete(adjustment))
	sheet["history"] = many(complete(fields{"action": c.Text(), "actor": c.Text(), "at": c.Text(), "note": c.Text()}))
	sheet["salaries"] = many(complete(fields{"payer": c.Text(), "day": dateSchema(), "basis": c.Text(), "standard": c.Text(), "plan": c.Text()}))
	review := changeInput(fields{"approve": c.Bool(), "note": c.ConfidentialField(c.Text())}, "approve", "note")
	voucher := fields{"day": dateSchema(), "amount": c.ConfidentialField(c.Str(1, 16)), "reference": c.ConfidentialField(c.Text())}
	pay := changeInput(maps.Clone(voucher), "day", "amount", "reference")
	voucher["kind"], voucher["note"] = adjustment["kind"], c.ConfidentialField(c.Str(1, 1000))
	adjust := changeInput(voucher, "kind", "day", "amount", "reference", "note")
	entries := []registry.Entry{
		entry(settlementGetName, "Read a departure settlement with its salary basis and payment receipts", "read", complete(fields{"id": caseKey()}), c.ConfidentialField(complete(sheet)), c.Handler{Execute: p.getSettlement}),
		entry(settlementSaveName, "Save or submit a departure settlement for review", "write", c.Object(save, required...), ack(), c.Handler{ExecuteTx: p.saveSettlement}, "hr.settlement.saved"),
		humanDecision(entry(settlementReviewName, "Review or return a departure settlement", "confirm", review, ack(), c.Handler{ExecuteTx: p.reviewSettlement}, "hr.settlement.reviewed")),
		humanDecision(entry(settlementPayName, "Record a completed payment against a reviewed departure settlement", "confirm", pay, ack(), c.Handler{ExecuteTx: p.paySettlement}, "hr.settlement.paid")),
		humanDecision(entry(settlementAdjustName, "Record a separate post-departure supplement or reversal voucher", "confirm", adjust, ack(), c.Handler{ExecuteTx: p.adjustSettlement}, "hr.settlement.adjusted")),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = settlementEntity
		d.Entities = []string{settlementEntity, changeEntity, employee, payerAssignmentEntity, payerEntity, payerGrantEntity, salaryEntity, payPlanEntity, payTypeEntity}
	}
	return entries
}
