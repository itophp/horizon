package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	staffGetName     = "hr.employee.get"
	planName         = "hr.probation.plan"
	reviewsName      = "hr.probation.list"
	evaluateName     = "hr.probation.evaluate"
	requestName      = "hr.lifecycle.request"
	cancelChangeName = "hr.lifecycle.cancel"
	taskName         = "hr.lifecycle.task"
	applyName        = "hr.lifecycle.apply"
	applyRecordName  = "hr.lifecycle.record"
	changeEntity     = "hr_change"
)

func (p Plugin) staffEntries() []registry.Entry {
	detail := fields{"id": caseKey(), "focusedChangeId": caseKey(), "revision": number(), "name": c.Text(), "employeeNo": c.Text(), "department": c.Text(), "supervisor": c.Text(),
		"mobile": c.ConfidentialField(c.Text()), "email": c.ConfidentialField(c.Text()), "address": c.ConfidentialField(c.Text()), "contacts": c.ConfidentialField(many(c.FreeObject())),
		"assignment": c.ConfidentialField(c.FreeObject()), "actualDate": actualDateOutput(), "probationDue": c.Text(), "probation": c.ConfidentialField(c.FreeObject()),
		"provision": c.Text(), "onboardingId": c.Text(), "status": c.Enum("active", "probation", "regular", "departed"), "today": dateSchema(),
		"history": c.ConfidentialField(many(c.FreeObject())), "changes": c.ConfidentialField(many(c.FreeObject()))}
	for _, key := range []string{"job", "workplace", "grade", "employment", "category", "employer"} {
		detail[key] = c.Text()
	}
	review := c.Object(fields{"id": caseKey(), "revision": number(), "name": c.Text(), "department": c.Text(), "job": c.Text(), "probationDue": dateSchema(),
		"goals": c.Text(), "selfReview": c.Text(), "managerReview": c.Text(), "canSelfReview": c.Bool(), "canManagerReview": c.Bool()},
		"id", "revision", "name", "department", "job", "probationDue", "canSelfReview", "canManagerReview")
	probation := changeInput(fields{"status": c.Enum("regular", "probation"), "probationDue": dateSchema(), "goals": c.ConfidentialField(c.Str(0, 3000))}, "status")
	evaluation := changeInput(fields{"role": c.Enum("self", "manager"), "review": c.ConfidentialField(c.Str(1, 3000))}, "role", "review")
	entries := append(p.rosterEntries(),
		p.completeEmployeeEntry(),
		entry(staffGetName, "Read current assignment and personnel history", "dossier", c.Object(fields{"id": caseKey(), "changeId": caseKey()}, "id"), c.Object(detail, "id", "revision", "status", "history", "changes"), c.Handler{Execute: p.getStaff}),
		entry(planName, "Record a probation plan or confirm no probation", "write", probation, ack(), c.Handler{ExecuteTx: p.planProbation}, "hr.probation.planned"),
		entry(reviewsName, "List my probation reviews and direct reports", "", c.Object(fields{}), c.Object(fields{"items": c.ConfidentialField(many(review))}, "items"), c.Handler{Execute: p.listReviews}),
		entry(evaluateName, "Record my assessment or review a direct report", "", evaluation, ack(), c.Handler{ExecuteTx: p.evaluate}, "hr.probation.evaluated"),
	)
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = employee
		d.Entities = []string{employee}
		if d.Name == staffGetName || d.Name == rosterName {
			d.Entities = append(d.Entities, changeEntity)
		}
		if d.Name == reviewsName || d.Name == evaluateName {
			d.Permission = ""
			d.Authorization = c.AuthorizationAuthenticated
		}
	}
	assignment := fields{"jobId": number(), "gradeId": number(), "departmentId": number(), "supervisorId": number()}
	for _, key := range []string{"job", "workplace", "grade", "employment", "category", "employer"} {
		assignment[key] = c.Str(0, 255)
	}
	reason := c.ConfidentialField(c.Str(0, 1000))
	request := changeInput(fields{"kind": c.Enum("regularization", "transfer", "departure"), "effectiveDate": dateSchema(),
		"assignment": c.ConfidentialField(c.Object(assignment)), "reason": reason, "type": c.Str(0, 100), "lastWorkingDay": dateSchema()}, "kind", "effectiveDate")
	task := changeInput(fields{"key": c.Enum("organization", "account", "wecom", "handover", "duties", "assets", "certificate"),
		"ownerId": number(), "successorId": number(), "dueDate": dateSchema(),
		"result": c.ConfidentialField(c.Str(1, 1000))}, "key")
	confirm := changeInput(fields{"wecomTarget": c.ConfidentialField(c.Str(1, 64)), "mailboxChecked": c.Bool()})
	decision := humanDecision(composite(entry(applyName, "Confirm an approved personnel change on or after its effective date", "confirm", confirm, ack(), c.Handler{Execute: p.applyChange}, "hr.lifecycle.confirmed")))
	changes := append(p.lifecycleApprovalEntries(),
		entry(requestName, "Prepare a regularization, transfer or departure", "write", request, ack(), c.Handler{ExecuteTx: p.requestChange}, "hr.lifecycle.requested"),
		entry(cancelChangeName, "Close a personnel request without applying it", "write", changeInput(fields{"reason": reason}), ack(), c.Handler{ExecuteTx: p.cancelChange}, "hr.lifecycle.cancelled"),
		entry(taskName, "Record the result of an assigned handover task", "write", task, ack(), c.Handler{ExecuteTx: p.taskReceipt}, "hr.lifecycle.taskRecorded"),
		decision,
		private(entry(applyRecordName, "Apply the verified decision and update personnel history", "confirm",
			changeInput(fields{"instance": caseKey(), "sequence": number()}, "instance", "sequence"), ack(), c.Handler{ExecuteTx: p.recordChange}, "hr.lifecycle.applied"), applyName),
	)
	for i := range changes {
		d := &changes[i].Definition
		d.Entity = changeEntity
		d.Entities = []string{changeEntity, employee}
	}
	return append(entries, changes...)
}
