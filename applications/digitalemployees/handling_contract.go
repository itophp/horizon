package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

var taskStates = []string{"open", "held", "waiting", "done", "declined", "superseded"}
var taskKinds = []string{"intake", "verify", "customer", "order", "followup"}

func handlingDefinitions() []contracts.Definition {
	type fields = map[string]*contracts.Schema
	task := contracts.Object(fields{
		"id": idField(), "itemId": idField(), "dutyId": idField(), "employeeName": contracts.Text(), "version": idField(),
		"objectRef": contracts.Text(), "eventKey": contracts.Text(), "sample": contracts.Text(), "part": contracts.Int(0, 2),
		"kind": contracts.Enum(taskKinds...), "state": contracts.Enum(taskStates...), "revision": idField(),
		"createdAt": contracts.Text(), "automatic": contracts.Bool(), "mine": contracts.Bool(), "available": contracts.Bool(),
		"note": contracts.Text(), "parentId": idField(), "receiptId": idField(),
	}, "id", "itemId", "dutyId", "employeeName", "version", "objectRef", "eventKey", "sample", "part", "kind", "state", "revision", "createdAt", "automatic", "mine", "available")
	tasks := list("task.list", "Review synthetic tasks and their outcomes", taskEntity, task, itemEntity, dutyEntity, employeeEntity, receiptEntity)
	tasks.Input.Properties["state"] = contracts.Enum(append([]string{"", "all"}, taskStates...)...)
	target := contracts.Object(fields{"id": idField(), "employeeName": contracts.Text(), "version": idField(), "goal": contracts.Text(), "taskId": idField(), "revision": idField()}, "id", "employeeName", "version", "goal", "taskId", "revision")
	targets := list("task.targets", "Search active follow-up duties for a customer request", taskEntity, target, dutyEntity, employeeEntity)
	targets.Input.Properties["taskId"] = idField()
	targets.Input.Required = []string{"taskId"}
	targets.Input.Properties["keyword"] = contracts.Text()
	receipt := contracts.Object(fields{
		"id": idField(), "taskId": idField(), "objectRef": contracts.Text(), "part": idField(), "eventKey": contracts.Text(),
		"sample": contracts.Text(), "automatic": contracts.Bool(), "createdAt": contracts.Text(),
	}, "id", "taskId", "objectRef", "part", "eventKey", "sample", "automatic", "createdAt")
	receipts := list("receipt.list", "Check synthetic intake receipts", receiptEntity, receipt, taskEntity)
	edit := contracts.Object(fields{"id": idField(), "revision": idField()}, "id", "revision")
	decision := contracts.Object(fields{"id": idField(), "revision": idField(), "note": contracts.Str(0, 500)}, "id", "revision")
	forward := contracts.Object(fields{"id": idField(), "revision": idField(), "targetDutyId": idField()}, "id", "revision", "targetDutyId")
	return []contracts.Definition{
		tasks, targets, receipts,
		mutation("task.take", "Take over a trial task", taskEntity, "task.taken", edit, itemEntity, dutyEntity),
		mutation("task.release", "Release a trial task", taskEntity, "task.released", edit, itemEntity, dutyEntity),
		mutation("task.forward", "Request a delivery check from a follow-up duty", taskEntity, "task.forwarded", forward, itemEntity, dutyEntity),
		mutation("task.complete", "Record a human review or follow-up result", taskEntity, "task.completed", decision, itemEntity, dutyEntity),
		mutation("task.decline", "Decline a trial task", taskEntity, "task.declined", decision, itemEntity, dutyEntity),
		mutation("task.file", "Confirm an eligible attachment in the synthetic ledger", taskEntity, "task.filed", edit, itemEntity, dutyEntity, receiptEntity),
		mutation("automation.approve", "Authorize future H01 intake for one duty version", approvalEntity, "automation.approved", contracts.Object(fields{"id": idField()}, "id"), dutyEntity),
		mutation("automation.revoke", "Revoke one H01 approval and disarm outstanding tasks", approvalEntity, "automation.revoked", contracts.Object(fields{"id": idField(), "approvalId": idField()}, "id", "approvalId"), dutyEntity, taskEntity),
		mutation("automation.file", "Process one authorized H01 attachment in the synthetic ledger", taskEntity, "automation.filed", edit, approvalEntity, itemEntity, dutyEntity, receiptEntity),
	}
}
