package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	selfGetName       = "hr.self.get"
	selfRequestName   = "hr.self.request"
	serviceListName   = "hr.service.list"
	serviceGetName    = "hr.service.get"
	serviceDecideName = "hr.service.decide"
	serviceEntity     = "hr_service_request"
)

func (p Plugin) selfEntries() []registry.Entry {
	contact := profileSchema().Properties
	profile := c.ConfidentialField(c.Object(fields{
		"mobile": contact["mobile"], "email": contact["email"], "address": contact["address"], "contacts": contact["contacts"],
	}, "mobile", "email", "address", "contacts"))
	request := c.Object(fields{"revision": number(), "kind": c.Enum("profile", "certificate", "departure"),
		"profile": profile, "effectiveDate": dateSchema(), "reason": c.ConfidentialField(c.Str(0, 1000))}, "revision", "kind")
	decision := changeInput(fields{"decision": c.Enum("approve", "reject"), "note": c.ConfidentialField(c.Str(0, 1000)), "certificate": c.ConfidentialField(c.Str(0, 4000))}, "decision")
	items := c.ConfidentialField(many(c.FreeObject()))
	self := c.Object(fields{"linked": c.Bool(), "employee": c.ConfidentialField(c.FreeObject()), "profile": profile,
		"history": c.ConfidentialField(many(c.FreeObject())), "items": items}, "linked", "items", "history")
	queue := c.Object(fields{"items": items, "page": number(), "pageSize": number(), "total": c.Int(0, 1<<53-1), "pending": c.Int(0, 1<<53-1)}, "items", "total", "pending")
	records := []registry.Entry{
		entry(selfGetName, "View my employment and service requests", "", c.Object(fields{}), self, c.Handler{Execute: p.getSelf}),
		entry(selfRequestName, "Submit my HR request", "", request, ack(), c.Handler{ExecuteTx: p.requestService}, "hr.service.requested"),
		entry(serviceListName, "List authorized employee service requests", "read", c.Object(fields{"page": c.Int(1, 1000000), "pageSize": c.Int(1, 100)}), queue, c.Handler{Execute: p.serviceList}),
		entry(serviceGetName, "Review one employee service request", "dossier", c.Object(fields{"id": caseKey()}, "id"), c.Object(fields{"items": items}, "items"), c.Handler{Execute: p.serviceDetail}),
		humanDecision(entry(serviceDecideName, "Review employee details, issue a certificate or prepare a departure", "confirm", decision, ack(), c.Handler{ExecuteTx: p.decideService}, "hr.service.decided", "hr.lifecycle.requested")),
	}
	for i := range records {
		d := &records[i].Definition
		d.Entity = serviceEntity
		d.Entities = []string{serviceEntity, employee, changeEntity, onboarding}
		if d.Name == selfGetName || d.Name == selfRequestName {
			d.Permission = ""
			d.Authorization = c.AuthorizationAuthenticated
			if d.ReadOnly {
				d.Tags = append(d.Tags, c.AuthenticatedProviderTag)
			} else {
				d.Tags = append(d.Tags, c.AuthenticatedActionTag)
			}
		}
	}
	return records
}
