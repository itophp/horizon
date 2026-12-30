package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	departureWeComEntityName = "hr_departure_wecom"
	removeMemberName         = "hr.departure.remove"
	reconcileMemberName      = "hr.departure.reconcile"
	removalClaimName         = "hr.departure.claim"
	removalReceiptName       = "hr.departure.receipt"
	confirmClaimName         = "hr.departure.autoClaim"
	confirmReceiptName       = "hr.departure.autoReceipt"
	claimedRemovalEvent      = "hr.departure.claimed"
	receivedRemovalEvent     = "hr.departure.received"
	reconciledRemovalEvent   = "hr.departure.reconciled"
)

// Both entry points require their own exact, versioned parent for each private step.
func (p Plugin) departureWeComEntries() []registry.Entry {
	request := changeInput(fields{"wecomTarget": c.ConfidentialField(c.Str(64, 64)), "mailboxChecked": c.Bool()}, "wecomTarget", "mailboxChecked")
	decision := changeInput(fields{"decision": c.Enum("retry", "verified", "notApplicable"), "note": c.ConfidentialField(c.Str(1, 1000))}, "decision", "note")
	remove := humanDecision(composite(entry(removeMemberName, "Remove a verified departed member from WeCom", "provision", request, ack(), c.Handler{Execute: p.removeMember}, "hr.departure.checked")))
	reconcile := humanDecision(entry(reconcileMemberName, "Record a verified WeCom departure investigation", "provision", decision, ack(), c.Handler{ExecuteTx: p.reconcileMember}, reconciledRemovalEvent))
	entries := []registry.Entry{remove, reconcile}
	for _, pair := range []struct{ owner, claim, receipt string }{
		{applyName, confirmClaimName, confirmReceiptName},
		{removeMemberName, removalClaimName, removalReceiptName},
	} {
		entries = append(entries,
			private(entry(pair.claim, "Claim one verified directory removal", "provision", changeInput(nil), ack(), c.Handler{ExecuteTx: p.claimRemoval}, claimedRemovalEvent), pair.owner),
			private(entry(pair.receipt, "Record one WeCom removal receipt", "provision", changeInput(nil), ack(), c.Handler{ExecuteTx: p.receiveRemoval}, receivedRemovalEvent), pair.owner))
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = departureWeComEntityName
		d.Entities = []string{departureWeComEntityName, changeEntity, employee, "identity_wecom_account"}
	}
	return entries
}

func departureWeComEntity() c.Entity {
	states := []string{"pending", "sending", "failed", "unknown", "removed", "verified", "notApplicable"}
	entity := c.Entity{Name: departureWeComEntityName, Domain: "hr", Table: "hr_departure_wecom", Key: "id", Description: "WeCom removal for one confirmed departure, with an immutable binding digest.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "changeId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "target", Kind: c.AttributeSystem, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "state", Kind: c.AttributeState, Type: c.TypeEnum, Enum: states, Required: true},
			{Name: "issue", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true},
			{Name: "code", Kind: c.AttributeBusiness, Type: c.TypeInteger, Required: true},
			{Name: "updatedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		},
		Relations: []c.Relation{{Name: "change", Target: changeEntity, Kind: "one", Via: "change_id", Required: true}},
		Transitions: []c.Transition{
			{To: "pending", Capability: applyRecordName},
			{From: []string{"unknown", "sending"}, To: "pending", Capability: reconcileMemberName},
			{From: []string{"pending", "failed", "unknown", "sending"}, To: "verified", Capability: reconcileMemberName},
			{From: []string{"pending"}, To: "notApplicable", Capability: reconcileMemberName},
		},
	}
	for _, state := range states {
		entity.States = append(entity.States, c.State{Name: state, Terminal: removalComplete(state)})
	}
	for _, name := range []string{removalClaimName, confirmClaimName} {
		entity.Transitions = append(entity.Transitions, c.Transition{From: []string{"pending", "failed"}, To: "sending", Capability: name})
		entity.Transitions = append(entity.Transitions, c.Transition{From: []string{"pending"}, To: "failed", Capability: name})
	}
	for _, name := range []string{removalReceiptName, confirmReceiptName} {
		for _, state := range []string{"failed", "unknown", "removed"} {
			entity.Transitions = append(entity.Transitions, c.Transition{From: []string{"sending"}, To: state, Capability: name})
		}
	}
	return entity
}
