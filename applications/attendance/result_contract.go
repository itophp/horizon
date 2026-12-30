package attendance

import (
	"maps"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	policyEntity       = "attendance_policy"
	confirmationEntity = "attendance_confirmation"
	feedbackEntity     = "attendance_feedback"
	shorteningEntity   = "attendance_leave_return"
	confirmedEvent     = "attendance.report.confirmed"
	feedbackEvent      = "attendance.feedback.created"
	repliedEvent       = "attendance.feedback.replied"
	shortenedEvent     = "attendance.leave.shortened"
	policyPublished    = "attendance.policy.published"
	policyDisabled     = "attendance.policy.disabled"
)

func related(entity string, e registry.Entry, reads ...string) registry.Entry {
	e.Definition.Entity = entity
	e.Definition.Reads = append([]string{entity}, reads...)
	if !e.Definition.ReadOnly {
		e.Definition.Writes = []string{entity}
	}
	return e
}

func resultFields(names ...string) fields {
	out := fields{}
	for _, key := range names {
		out[key] = c.Text()
	}
	return out
}

func (p Plugin) resultEntries() []registry.Entry {
	var out []registry.Entry
	ack := required(fields{"id": number()})
	month := c.Str(7, 7)
	basis := c.Str(64, 64)
	day := resultFields("id", "employeeNo", "displayName", "department", "punches", "workIntervals", "actual", "normal", "extra", "leave", "outing", "corrections", "ruleName", "lateDuration", "earlyDuration", "reviewHours", "usedExtra", "offset")
	day["date"] = dateSchema()
	day["payType"] = c.Enum("hourly", "monthly", "pending")
	day["issue"] = c.Enum("not_due", "pending", "exempt", "clear", "no_card", "missing_in", "missing_out", "review", "late", "early")
	day["remind"] = c.Bool()
	report := resultFields("id", "employeeNo", "displayName", "department", "payType", "days", "target", "saturdays", "hours", "normal", "extra", "leave", "personal", "offset", "net", "remaining", "billable", "fullAttendance", "confirmation", "basis", "difference", "month", "ruleName", "balances")
	summary := required(fields{"month": month, "latestMonth": month, "items": c.ConfidentialField(many(required(report)))})
	feedback := resultFields("id", "employeeNo", "displayName", "date", "reason", "reply")
	feedback["revision"] = number()
	for _, own := range []bool{true, false} {
		action, read, review, settle := "list", "read", "review", "settle"
		columns := maps.Clone(day)
		if own {
			action, read, review, settle = "mine", "", "", ""
		} else {
			columns["employeeId"] = number()
			columns["returnable"] = c.Bool()
			columns["leaveBasis"] = c.Text()
		}
		out = append(out,
			related(punchEntity, entry("attendance.day."+action, "Read effective attendance by day", read, listInput(!own), paged(columns), c.Handler{Execute: p.resultDays(own)}), policyEntity, holidayEntity, shorteningEntity),
			related(periodEntity, entry("attendance.report."+action, "Read computed monthly attendance results", settle, c.Object(fields{"month": month}), summary, c.Handler{Execute: p.resultMonth(own)}), confirmationEntity, policyEntity, punchEntity, holidayEntity, shorteningEntity),
			related(feedbackEntity, entry("attendance.feedback."+action, "Read employee feedback on dated results", review, listInput(!own), paged(feedback), c.Handler{Execute: p.resultFeedback(own)})))
	}
	reason := c.ConfidentialField(c.Str(1, 1000))
	out = append(out,
		related(confirmationEntity, entry("attendance.report.confirm", "Confirm my exact monthly result", "", required(fields{"month": month, "basis": basis}), ack, c.Handler{ExecuteTx: p.confirmResult}, confirmedEvent), periodEntity),
		related(feedbackEntity, entry("attendance.feedback.create", "Question a day in my monthly result", "", required(fields{"date": dateSchema(), "basis": basis, "reason": reason}), ack, c.Handler{ExecuteTx: p.createFeedback}, feedbackEvent), periodEntity),
		related(feedbackEntity, entry("attendance.feedback.reply", "Reply to a dated attendance question", "review", required(fields{"id": c.Str(1, 20), "revision": number(), "reply": reason}), ack, c.Handler{ExecuteTx: p.replyFeedback}, repliedEvent)),
		related(shorteningEntity, entry("attendance.leave.shorten", "Record an early return against effective leave", "review", required(fields{"employeeId": number(), "date": dateSchema(), "endTime": c.Str(5, 5), "basis": basis}), ack, c.Handler{ExecuteTx: p.shortenLeave}, shortenedEvent), policyEntity))
	return out
}

func (p Plugin) policyEntries() []registry.Entry {
	var out []registry.Entry
	for _, v := range []struct{ name, perm string }{{"attendance.workbench.open", "read"}, {"attendance.settings.open", "manage"}} {
		out = append(out, related(policyEntity, entry(v.name, "Check access to attendance workspace", v.perm, c.Object(nil), required(fields{"allowed": c.Bool()}), c.Handler{Execute: p.checkAccess(v.name)})))
	}
	for _, target := range []string{"people", "departments", "jobs"} {
		input := c.Object(fields{"keyword": c.Str(0, 160), "page": number(), "pageSize": c.Int(1, 200)})
		out = append(out, related(policyEntity, entry("attendance.policy."+target, "Search policy "+target, "manage", input, paged(fields{"id": number(), "name": c.Text()}), c.Handler{Execute: p.scopeOptions(target)})))
	}
	data := fields{"name": c.Str(1, 160), "payType": c.Enum("hourly", "monthly"), "effectiveDate": dateSchema(), "mode": c.Enum("fixed", "free"), "standardMinutes": c.Int(1, 1440), "windows": c.Str(0, 1000), "weekend": c.Enum("double", "alternating"), "outingDays": count(), "overtimeStart": c.Str(5, 5), "paidOvertime": c.Bool(), "correctionDays": count(), "correctionLimit": count(), "extraCorrectionDays": count(), "extraCorrectionLimit": count(), "sharedLimit": c.Bool()}
	// Optional form sections are omitted by Runtime when hidden. Paid
	// overtime, in particular, has no field on an hourly policy.
	mandatory := maps.Clone(data)
	for _, k := range []string{"paidOvertime", "sharedLimit", "windows"} {
		delete(mandatory, k)
	}
	input := required(mandatory)
	maps.Copy(input.Properties, data)
	optional := fields{"breaks": c.Str(0, 1000), "freeCount": count(), "gapMinutes": c.Int(0, 1440), "id": c.Text(), "employeeId": count(), "departmentId": count(), "jobId": count(), "wecomGroupId": count()}
	optional["flexibleUntil"] = c.Str(0, 5)
	optional["overtimeAfter"] = c.Int(0, 1440)
	optional["mandatoryPay"] = c.Bool()
	maps.Copy(input.Properties, optional)
	maps.Copy(data, optional)
	maps.Copy(data, resultFields("scopeName", "employeeName", "departmentName", "jobName"))
	data["disabled"] = c.Bool()
	data["revision"] = number()
	row := required(data)
	ack := required(fields{"id": number()})
	return append(out,
		related(policyEntity, entry("attendance.policy.list", "List effective attendance policies", "manage", c.Object(nil), required(fields{"items": c.ConfidentialField(many(row))}), c.Handler{Execute: p.listPolicies})),
		related(policyEntity, entry("attendance.policy.save", "Publish an effective attendance policy", "manage", input, ack, c.Handler{ExecuteTx: p.writePolicy(false)}, policyPublished)),
		related(policyEntity, entry("attendance.policy.disable", "End the effective use of a policy", "manage", required(fields{"id": c.Str(1, 20), "effectiveDate": dateSchema()}), ack, c.Handler{ExecuteTx: p.writePolicy(true)}, policyDisabled)))
}
