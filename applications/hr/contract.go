package hr

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
)

const (
	version             = "1.0.0"
	listName            = "hr.onboarding.list"
	listRevisionVersion = "1.0.1"
	getName             = "hr.onboarding.get"
	createName          = "hr.onboarding.create"
	saveName            = "hr.onboarding.save"
	cancelName          = "hr.onboarding.cancel"
	rescheduleName      = "hr.onboarding.reschedule"
	templateName        = "hr.template.create"
	referenceName       = "hr.directory.options"
	previewName         = "hr.onboarding.preview"
	storePreviewName    = "hr.onboarding.storePreview"
	submitName          = "hr.onboarding.submit"
	reserveName         = "hr.onboarding.reserve"
	releaseName         = "hr.onboarding.release"
	confirmName         = "hr.onboarding.confirm"
	verifyName          = "hr.onboarding.verify"
	recordName          = "hr.onboarding.record"
	provisionName       = "hr.provisioning.run"
	provisionGetName    = "hr.provisioning.get"
	claimName           = "hr.provisioning.claim"
	receiptName         = "hr.provisioning.receipt"
	bindName            = "hr.provisioning.bind"
	uploadName          = "hr.document.upload"
	downloadName        = "hr.document.download"
	inspectName         = "hr.document.verify"
	prepareName         = "hr.resume.prepare"
	extractName         = "hr.resume.extract"
	reviewName          = "hr.onboarding.review"
)

type object = map[string]any
type fields = map[string]*c.Schema

func number() *c.Schema          { return c.Int(1, 1<<53-1) }
func many(s *c.Schema) *c.Schema { return &c.Schema{Type: "array", Items: s} }
func caseKey() *c.Schema         { return c.Str(1, 64) }
func changeInput(extra fields, required ...string) *c.Schema {
	if extra == nil {
		extra = fields{}
	}
	extra["id"] = caseKey()
	extra["revision"] = number()
	return c.Object(extra, append(required, "id", "revision")...)
}
func ack() *c.Schema {
	return c.Object(fields{"id": caseKey(), "revision": number()}, "id", "revision")
}
func entry(name, title, permission string, input, output *c.Schema, handler c.Handler, events ...string) registry.Entry {
	d := c.Definition{Name: name, Version: version, Domain: "hr", Title: title, Description: title + " within the caller's authorized HR records.", Entity: onboarding, Permission: "hr:" + permission, Layer: c.LayerAtomic, Kind: c.KindSQL, Executor: "go:" + name,
		Input: input, Output: output, Risk: c.RiskLow, Approval: c.ApprovalAuto, ReadOnly: true, TransientResult: true, Tags: []string{"hr", "read"}}
	if len(events) > 0 {
		d.SuccessEvents = events
		d.Tags = []string{"hr", "write"}
		d.ReadOnly = false
		d.TransientResult = false
		d.Idempotency = c.Idempotency{Required: true, Scope: "tenant+operation+key"}
		d.Risk = c.RiskMedium
	}
	return registry.Entry{Definition: d, Handler: handler}
}
func private(e registry.Entry, parent string) registry.Entry {
	d := &e.Definition
	d.Permission = ""
	d.Risk = c.RiskLow
	d.Tags = []string{"internal-only", "parent:" + parent + "@" + version}
	d.AllowedOrigins = []c.Origin{c.OriginCapability}
	return e
}
func composite(e registry.Entry) registry.Entry {
	e.Definition.Layer = c.LayerOrchestration
	e.Definition.Kind = c.KindExternal
	return e
}
func humanDecision(e registry.Entry) registry.Entry {
	e.Definition.Risk = c.RiskHigh
	e.Definition.Approval = c.ApprovalConfirm
	return e
}
func (p Plugin) Entries() []registry.Entry {
	profile := c.BusinessField(profileSchema())
	resume := c.BusinessField(c.Object(fields{"name": c.Str(1, 255), "content": c.Text()}, "name", "content"))
	createInput := c.Object(fields{"profile": profile, "resume": resume, "supplementToken": c.ConfidentialField(c.Str(64, 64))}, "profile")
	created := ack()
	created.Properties["supplementExpiresAt"] = c.Text()
	filters, _ := listFilters()
	detail := c.Object(fields{"id": caseKey(), "revision": number(), "stage": c.Text(), "status": c.Text(), "profile": profile, "department": c.Text(), "supervisor": c.Text(), "approval": c.BusinessField(c.FreeObject()), "history": many(c.FreeObject()), "appointments": many(c.FreeObject()), "documents": many(c.FreeObject()), "employee": c.BusinessField(c.FreeObject()), "issues": many(c.FreeObject()), "assignments": many(c.FreeObject()), "registration": c.FreeObject(), "duplicate": c.Bool()}, "id", "revision", "status", "profile", "stage")
	list := entry(listName, "List onboarding progress and confirmed employees", "read", c.Object(fields{
		"view":         c.Enum("all", "draft", "approval", "ready", "employees", "exceptions", "cancelled", "today", "overdue", "returned"),
		"departmentId": number(), "ownerId": number(), "from": dateSchema(), "until": dateSchema(), "search": c.Str(0, 160), "id": caseKey(), "filters": filters,
	}), listSchema(false), c.Handler{Execute: p.list})
	list.Definition.Description = "List authorized onboarding cases by planned or rescheduled arrival day, department, owner or case ID. Views: all, today, overdue, ready, draft, approval, returned, cancelled, employees, exceptions. Use a returned caseNo for an id lookup. No private documents or family information."
	// The provider output schema is part of each published page's digest.
	workspaceList := list
	workspaceList.Definition.Version = listRevisionVersion
	workspaceList.Definition.Output = listSchema(true)
	opts := entry(referenceName, "Find a department or account for an HR form", "read", c.Object(fields{"source": c.Enum("departments", "accounts", "assignments"), "search": c.Str(0, 160), "ids": c.Array(number(), 0, 100)}, "source"), c.Object(fields{"items": many(c.FreeObject())}, "items"), c.Handler{Execute: p.options})
	entries := []registry.Entry{
		list, workspaceList, opts,
		entry(getName, "Open a private HR dossier", "dossier", c.Object(fields{"id": caseKey()}, "id"), detail, c.Handler{Execute: p.get}),
		entry(createName, "Create an onboarding record with the reviewed profile and resume", "write", createInput, created, c.Handler{ExecuteTx: p.create}, "hr.onboarding.created", "hr.document.uploaded"),
		entry(saveName, "Save a reviewed personnel record", "write", changeInput(fields{"profile": profile}, "profile"), ack(), c.Handler{ExecuteTx: p.save}, "hr.onboarding.saved"),
		entry(rescheduleName, "Reschedule an expected arrival", "write", changeInput(fields{"arrivalDate": dateSchema(), "reason": c.BusinessField(c.Str(1, 1000))}, "arrivalDate", "reason"), ack(), c.Handler{ExecuteTx: p.reschedule}, "hr.onboarding.rescheduled"),
		entry(cancelName, "Close an onboarding case without hiring", "write", changeInput(fields{"reason": c.BusinessField(c.Str(1, 1000))}, "reason"), ack(), c.Handler{ExecuteTx: p.cancel}, "hr.onboarding.cancelled"),
	}
	entries = append(entries, p.approvalEntries()...)
	entries = append(entries, p.supplementEntries()...)
	entries = append(entries, p.fileEntries()...)
	entries = append(entries, p.confirmationEntries()...)
	entries = append(entries, p.provisionEntries()...)
	entries = append(entries, p.staffEntries()...)
	entries = append(entries, p.temporaryEntries()...)
	entries = append(entries, p.selfEntries()...)
	entries = append(entries, p.agreementEntries()...)
	entries = append(entries, p.reminderEntries()...)
	entries = append(entries, p.catalogEntries()...)
	entries = append(entries, p.capacityEntries()...)
	entries = append(entries, p.reportEntries()...)
	entries = append(entries, p.performanceEntries()...)
	entries = append(entries, p.payTypeEntries()...)
	entries = append(entries, p.payerEntries()...)
	entries = append(entries, p.payPlanEntries()...)
	entries = append(entries, p.salaryEntries()...)
	entries = append(entries, p.settlementEntries()...)
	entries = append(entries, p.departureWeComEntries()...)
	for i := range entries {
		d := &entries[i].Definition
		// The aggregate ID must address the read directly. A pay-type change
		// uses a pay-type ID, not the employee ID expected by its read. Salary
		// changes use change IDs, not payroll assignment IDs. Agreement events
		// name a contract UUID, while agreement history takes an employee ID.
		// A file, version or template also cannot be located by a dossier ID alone.
		switch d.Name {
		case listName, getName, createName, saveName, cancelName, rescheduleName,
			previewName, storePreviewName, submitName, reserveName, releaseName, issueSupplementName,
			supplementName, uploadName, inspectName, confirmName, recordName, provisionName, claimName, receiptName,
			staffGetName, rosterImportName, completeEmployeeName, planName, evaluateName,
			reminderGetExpiryName, reminderSetExpiryName, serviceGetName, selfRequestName,
			payerGetName, payerCreateName, payPlanGetName, payPlanRequestName, payPlanReviewName, payPlanApplyName,
			settlementGetName, settlementSaveName, settlementReviewName, settlementPayName, settlementAdjustName:
			d.ObjectKey = d.Entity
			d.ObjectEvents = d.SuccessEvents
		case provisionGetName:
			d.ObjectKey = onboarding
			d.ReadEvents = []string{"hr.onboarding.confirmed", "hr.arrival.completed", "hr.provisioning.checked",
				"hr.provisioning.claimed", "hr.provisioning.received", "hr.provisioning.bound"}
		case bindName:
			d.ObjectKey, d.ObjectEvents = onboarding, []string{"hr.provisioning.bound"}
		case serviceDecideName:
			d.ObjectKey, d.ObjectEvents = serviceEntity, []string{"hr.service.decided"}
		}
		if len(d.Entities) == 0 {
			d.Entities = []string{onboarding}
		}
		if slices.Contains([]string{confirmName, recordName, rosterImportName}, d.Name) {
			d.Entities = append(d.Entities, personNumber)
		}
		if slices.Contains([]string{listName, getName, verifyName, recordName, confirmName, provisionName, provisionGetName, claimName, receiptName, bindName, saveName}, d.Name) {
			d.Entities = append(d.Entities, employee)
		}
		if slices.Contains([]string{confirmName, recordName, applyName, applyRecordName}, d.Name) {
			d.Entities = append(d.Entities, payTypeEntity, jobPayTypeEntity)
		}
		if d.Name == applyName || d.Name == applyRecordName {
			d.Entities = append(d.Entities, payTypeDecisionEntity)
		}
		if slices.Contains([]string{staffGetName, rosterName, applyName, applyRecordName}, d.Name) {
			d.Entities = append(d.Entities, settlementEntity, departureWeComEntityName)
		}
		if d.Name == taskName {
			d.Entities = append(d.Entities, departureWeComEntityName)
		}
		if d.Name == staffGetName {
			d.Entities = append(d.Entities, "organization")
		}
		if d.Name == staffGetName || d.Name == applyRecordName {
			d.Entities = append(d.Entities, "identity_wecom_account")
		}
		if slices.Contains([]string{createName, saveName, requestName}, d.Name) {
			d.Entities = append(d.Entities, catalogEntity)
		}
		if slices.Contains([]string{createName, getName, uploadName, inspectName, downloadName, prepareName, extractName, reviewName}, d.Name) {
			d.Entities = append(d.Entities, document, "file")
		}
	}
	return entries
}
func dateSchema() *c.Schema { return &c.Schema{Type: "string", Format: "date"} }
func parseDay(day, key string) error {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return c.Invalid("hrDate", key, "")
	}
	return nil
}

func changed(id string, revision int64, event string) c.Output {
	return c.Output{Data: object{"id": id, "revision": revision}, Events: []c.Event{{Type: event, AggregateType: onboarding, AggregateID: id, Payload: object{"id": id, "revision": revision}}}}
}

func (p Plugin) invoke(ctx context.Context, name string, input c.Input, key string) (object, error) {
	if p.gateway == nil {
		return nil, c.Problem("unavailable")
	}
	r, err := p.gateway.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input, IdempotencyKey: key})
	if err != nil {
		return nil, err
	}
	if r.Status != c.StatusSucceeded {
		return nil, r.Problem()
	}
	data, err := json.Marshal(r.Data)
	if err != nil {
		return nil, err
	}
	var result object
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func (p Plugin) child(ctx context.Context, name string, input c.Input) (object, error) {
	key := gateway.ChildKey(ctx, name)
	if strings.HasPrefix(name, "approval.") {
		input["requestId"] = key
	}
	return p.invoke(ctx, name, input, key)
}
