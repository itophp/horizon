// Package digitalemployees manages synthetic workplace trials and their isolated ledger.
package digitalemployees

import (
	"context"
	"maps"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	version        = "1.0.0"
	prefix         = "digitalEmployee."
	reviewDue      = prefix + "item.reviewDue"
	autoFile       = prefix + "automation.file"
	taskEntity     = "digital_employee_task"
	receiptEntity  = "digital_employee_receipt"
	approvalEntity = "digital_employee_approval"
	manage         = "digitalEmployees:manage"
	employeeEntity = "digital_employee"
	dutyEntity     = "digital_employee_duty"
	itemEntity     = "digital_employee_item"
	recordEntity   = "digital_employee_record"
)

type Module struct {
	Pool *pgxpool.Pool
	ai   atomic.Pointer[harness.Service]
}

func New(pool *pgxpool.Pool) *Module { return &Module{Pool: pool} }

func (m *Module) Entries() []registry.Entry {
	var entries []registry.Entry
	for _, d := range definitions() {
		h := contracts.Handler{}
		if d.ReadOnly {
			h.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
				return m.read(ctx, d.Name, in)
			}
		} else {
			h.ExecuteTx = func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				return write(ctx, tx, d, in)
			}
		}
		entries = append(entries, registry.Entry{Definition: d, Handler: h})
	}
	for _, d := range postDefinitions() {
		h := contracts.Handler{}
		if d.ReadOnly {
			h.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
				return m.readPost(ctx, d.Name, in)
			}
		} else {
			h.ExecuteTx = func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
				return m.writePost(ctx, tx, d, in)
			}
		}
		entries = append(entries, registry.Entry{Definition: d, Handler: h})
	}
	return entries
}

func definition(op, title, entity string, in, out *contracts.Schema) contracts.Definition {
	return contracts.Definition{Name: prefix + op, Version: version, Title: title, Description: title,
		Domain: "digitalEmployees", Layer: contracts.LayerAtomic, Entity: entity,
		AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI}, Permission: manage,
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true,
		Tags: []string{"digitalEmployees", "read"}, Executor: "go:" + prefix + op, Input: in, Output: out}
}

func idField() *contracts.Schema { return contracts.Int(1, 1<<53) }
func list(op, title, entity string, row *contracts.Schema, related ...string) contracts.Definition {
	filters := map[string]*contracts.Schema{"page": contracts.Int(1, 1000000), "pageSize": contracts.Int(1, 100)}
	if entity == dutyEntity {
		filters["employeeId"] = idField()
	}
	d := definition(op, title, entity, contracts.Object(filters),
		contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(row, 0, 100), "total": contracts.Int(0, 1<<53)}, "items", "total"))
	d.Entities = append([]string{entity}, related...)
	return d
}

func mutation(op, title, entity, event string, in *contracts.Schema, related ...string) contracts.Definition {
	d := definition(op, title, entity, in, contracts.Object(map[string]*contracts.Schema{"id": idField()}, "id"))
	d.ReadOnly = false
	d.Risk = contracts.RiskMedium
	d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
	d.Entities = append([]string{entity}, related...)
	d.SuccessEvents = []string{prefix + event}
	switch d.Name {
	case prefix + "signal.receive":
		d.SuccessEvents = append(d.SuccessEvents, prefix+"signal.duplicate")
	case reviewDue:
		d.SuccessEvents = append(d.SuccessEvents, prefix+"item.reviewSkipped")
	case autoFile:
		d.SuccessEvents = append(d.SuccessEvents, prefix+"automation.skipped", prefix+"automation.receiptReused")
	case prefix + "task.file":
		d.SuccessEvents = append(d.SuccessEvents, prefix+"task.receiptReused")
	}
	d.Tags = []string{"digitalEmployees", "write"}
	if d.Name == reviewDue || d.Name == autoFile {
		d.Permission = ""
		d.Tags = []string{"digitalEmployees", "system-only", "internal"}
		d.AllowedOrigins = []contracts.Origin{contracts.OriginEvent}
	}
	return d
}

func definitions() []contracts.Definition {
	type fields = map[string]*contracts.Schema
	id := contracts.Object(fields{"id": idField()}, "id")
	profile := fields{"name": contracts.Str(1, 100), "role": contracts.Str(1, 100), "owner": contracts.Str(1, 100), "scope": contracts.Str(1, 500)}
	edit := maps.Clone(profile)
	edit["id"], edit["revision"] = idField(), idField()
	employee := maps.Clone(edit)
	employee["createdAt"] = contracts.Text()
	employeeRow := contracts.Object(employee, "id", "revision", "name", "role", "owner", "scope", "createdAt")
	duty := fields{"employeeId": idField(), "source": contracts.Enum("mail", "order"), "goal": contracts.Str(1, 500), "criteria": contracts.Str(1, 500), "agentRef": contracts.Str(0, 100)}
	dutyRow := maps.Clone(duty)
	dutyRow["id"], dutyRow["version"], dutyRow["enabled"] = idField(), idField(), contracts.Bool()
	dutyRow["employeeName"], dutyRow["createdAt"] = contracts.Text(), contracts.Text()
	dutyRow["agentLinked"] = contracts.Bool()
	dutyRow["autoEnabled"], dutyRow["approvalId"] = contracts.Bool(), idField()
	signal := fields{"id": idField(), "eventKey": contracts.Str(1, 120), "objectRef": contracts.Str(1, 120), "observedAt": contracts.Str(1, 40), "reviewAt": contracts.Str(0, 40),
		"sample": contracts.Enum("H01", "H02", "H03", "H04", "H05", "H06", "H07", "C01", "F01", "F02", "F03", "F04", "F05", "F06", "F07")}
	common := fields{"id": idField(), "employeeName": contracts.Text(), "dutyId": idField(), "version": idField(), "source": duty["source"],
		"objectRef": signal["objectRef"], "sample": signal["sample"], "observedAt": contracts.Text(), "action": contracts.Text(), "reason": contracts.Text(), "gap": contracts.Int(0, 1<<53)}
	items, records := maps.Clone(common), maps.Clone(common)
	items["reviewAt"], items["reviewed"] = contracts.Text(), contracts.Bool()
	records["eventKey"], records["itemId"], records["createdAt"] = signal["eventKey"], idField(), contracts.Text()
	base := []contracts.Definition{
		list("employee.list", "List digital employees", employeeEntity, employeeRow),
		definition("employee.get", "Get a digital employee", employeeEntity, id, employeeRow),
		mutation("employee.create", "Create a digital employee profile", employeeEntity, "employee.created", contracts.Object(profile, "name", "role", "owner", "scope")),
		mutation("employee.update", "Revise a digital employee profile", employeeEntity, "employee.updated", contracts.Object(edit, "id", "revision", "name", "role", "owner", "scope")),
		list("duty.list", "List published duty versions", dutyEntity, contracts.Object(dutyRow, "id", "employeeId", "employeeName", "version", "source", "goal", "criteria", "agentLinked", "enabled", "autoEnabled", "createdAt"), employeeEntity, approvalEntity),
		mutation("duty.publish", "Publish an inactive trial duty version", dutyEntity, "duty.published", contracts.Object(duty, "employeeId", "source", "goal", "criteria"), employeeEntity),
		mutation("duty.enable", "Enable a trial duty trigger", dutyEntity, "duty.enabled", id),
		mutation("duty.pause", "Pause a trial duty trigger", dutyEntity, "duty.paused", id, taskEntity),
		mutation("signal.receive", "Receive one synthetic observation and record a proposal", itemEntity, "signal.received", contracts.Object(signal, "id", "eventKey", "objectRef", "sample", "observedAt"), dutyEntity, recordEntity, taskEntity, approvalEntity),
		list("item.list", "List trial work items", itemEntity, contracts.Object(items, "id", "employeeName", "dutyId", "source", "version", "objectRef", "sample", "observedAt", "action", "reason", "reviewed"), employeeEntity, dutyEntity),
		list("record.list", "List trial observations and reviews", recordEntity, contracts.Object(records, "id", "employeeName", "dutyId", "source", "version", "objectRef", "sample", "observedAt", "action", "reason", "eventKey", "itemId", "createdAt"), employeeEntity, dutyEntity, itemEntity),
		mutation("item.reviewDue", "Record an overdue synthetic observation check", itemEntity, "item.reviewed", contracts.Object(fields{"id": idField(), "eventKey": signal["eventKey"]}, "id", "eventKey"), dutyEntity, recordEntity),
	}
	return append(base, handlingDefinitions()...)
}
