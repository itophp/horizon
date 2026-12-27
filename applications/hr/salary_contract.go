package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	salaryEntity      = "hr_salary_change"
	salaryListName    = "hr.salary.list"
	salaryGetName     = "hr.salary.get"
	salaryContextName = "hr.salary.context"
	salaryRequestName = "hr.salary.request"
	salaryImportName  = "hr.salary.import"
	salaryReviewName  = "hr.salary.review"
	salaryApplyName   = "hr.salary.apply"
)

func (p Plugin) salaryEntries() []registry.Entry {
	name, count := c.Str(1, 255), c.Int(0, 1<<53-1)
	stage := c.Enum("waiting", "pending", "approved", "effective", "rejected")
	amount := c.Str(1, 16)
	fixed := many(c.Object(fields{"code": name, "amount": amount}, "code", "amount"))
	request := c.Object(fields{"id": caseKey(), "day": dateSchema(), "previousId": count, "payTypeId": number(), "source": c.Str(0, 64),
		"planId": number(), "keep": c.Bool(), "standard": amount, "target": amount, "fixed": fixed, "reason": c.Str(0, 1000)},
		"id", "day", "previousId", "payTypeId", "source", "keep", "reason")
	row := c.Object(fields{"employeeNo": name, "day": dateSchema(), "planCode": name, "version": number(), "standard": amount, "target": amount, "fixed": fixed, "reason": c.Str(0, 1000)},
		"employeeNo", "day", "planCode", "version", "standard", "fixed", "reason")
	summary := fields{"id": caseKey(), "employeeNo": c.Text(), "name": c.Text(), "payer": c.Text(), "since": dateSchema(), "until": c.Text()}
	listRow := fields{"stage": stage, "tasks": count}
	for k, v := range summary {
		listRow[k] = v
	}
	task := c.Object(fields{"source": caseKey(), "kind": c.Enum("arrival", "payer", "regularization", "transfer"), "day": dateSchema()}, "source", "kind", "day")
	snapshot := c.Object(fields{"standard": amount, "target": amount, "fixed": many(c.Object(fields{"name": name, "code": name, "amount": amount}, "name", "code", "amount")),
		"departmentId": number(), "jobId": number(), "job": c.Text(), "previousId": count, "reason": c.Text(), "delta": c.Text()}, "standard", "fixed", "previousId", "reason", "job", "departmentId")
	history := c.Object(fields{"id": caseKey(), "revision": number(), "day": dateSchema(), "kind": c.Enum("initial", "keep", "adjust"), "source": c.Text(),
		"stage": stage, "own": c.Bool(), "author": c.Text(), "reviewer": c.Text(), "operator": c.Text(), "createdAt": c.Text(), "reviewedAt": c.Text(), "appliedAt": c.Text(),
		"priorReview": c.Object(fields{"name": c.Text(), "at": c.Text(), "note": c.Text()}, "name", "at"), "note": c.Text(), "plan": c.Text(), "planVersion": number(), "basis": c.Text(), "incentive": c.Text(), "snapshot": snapshot},
		"id", "revision", "day", "kind", "source", "stage", "own", "plan", "planVersion", "basis", "incentive", "snapshot")
	summary["history"] = many(history)
	summary["tasks"] = many(task)
	summary["today"] = dateSchema()
	summary["payerId"] = number()
	context := c.Object(fields{"payType": c.Enum("pending", "monthly", "hourly"), "payTypeId": count, "departmentId": number(), "jobId": number(), "job": c.Text(), "previousId": count,
		"previous": snapshot, "basis": c.Text()}, "payType", "payTypeId", "departmentId", "job", "previousId")
	filters, _ := salaryFilters()
	list := c.Object(fields{"page": c.Int(1, 1000000), "pageSize": c.Int(1, 100), "filters": filters})
	result := c.Object(fields{"page": number(), "pageSize": number(), "total": count, "waiting": count, "pending": count, "approved": count,
		"items": c.ConfidentialField(many(c.Object(listRow, "id", "employeeNo", "name", "payer", "since", "until", "stage", "tasks")))},
		"page", "pageSize", "total", "waiting", "pending", "approved", "items")
	records := []registry.Entry{
		entry(salaryListName, "List payroll assignments and salary tasks without amounts", "read", list, result, c.Handler{Execute: p.salaryList}),
		entry(salaryGetName, "Read salary history for one authorized payroll assignment", "read", c.Object(fields{"id": caseKey()}, "id"), c.ConfidentialField(c.Object(summary, "id", "name", "employeeNo", "payer", "payerId", "since", "until", "history", "tasks", "today")), c.Handler{Execute: p.salaryGet}),
		entry(salaryContextName, "Check salary basis and previous amounts on the selected day", "read", c.Object(fields{"id": caseKey(), "day": dateSchema()}, "id", "day"), c.ConfidentialField(context), c.Handler{Execute: p.salaryContext}),
		entry(salaryRequestName, "Submit a salary change for independent review", "write", c.Object(fields{"request": c.ConfidentialField(request)}, "request"), ack(), c.Handler{ExecuteTx: p.requestSalary}, "hr.salary.requested"),
		entry(salaryImportName, "Submit initial salary records for individual review", "write", c.Object(fields{"payerId": number(), "rows": c.ConfidentialField(c.Array(row, 1, 1<<31-1))}, "payerId", "rows"), c.Object(fields{"count": number()}, "count"), c.Handler{ExecuteTx: p.importSalaries}, "hr.salary.requested"),
		entry(salaryReviewName, "Review or return a salary change prepared by another operator", "confirm", changeInput(fields{"approve": c.Bool(), "note": c.ConfidentialField(c.Str(0, 1000))}, "approve", "note"), ack(), c.Handler{ExecuteTx: p.reviewSalary}, "hr.salary.reviewed"),
		entry(salaryApplyName, "Confirm an approved salary change on or after its effective day", "confirm", changeInput(nil), ack(), c.Handler{ExecuteTx: p.applySalary}, "hr.salary.applied"),
	}
	for i := range records {
		d := &records[i].Definition
		d.Entity = salaryEntity
		d.Entities = []string{salaryEntity, payerEntity, payerGrantEntity, payerAssignmentEntity, payPlanEntity, employee, payTypeEntity, changeEntity}
	}
	return records
}
