package attendance

import c "horizon/foundation/kernel/capability/contracts"

const (
	ruleEntity        = "attendance_rule"
	holidayEntity     = "attendance_holiday"
	coverageEntity    = "attendance_coverage"
	recognitionEntity = "attendance_recognition"
	periodEntity      = "attendance_period"
	ruleEvent         = "attendance.rule.published"
	holidayEvent      = "attendance.calendar.changed"
	coverageEvent     = "attendance.coverage.confirmed"
	recognitionEvent  = "attendance.recognition.confirmed"
	calculatedEvent   = "attendance.period.calculated"
	closedEvent       = "attendance.period.closed"
)

func entities() []c.Entity {
	attr := func(name string, k c.AttributeKind, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: k, Type: t, Required: true}
	}
	sys := func(name string, t c.AttributeType) c.Attribute { return attr(name, c.AttributeSystem, t) }
	biz := func(name string, t c.AttributeType) c.Attribute { return attr(name, c.AttributeBusiness, t) }
	ref := func(name string) c.Attribute { return attr(name, c.AttributeReference, c.TypeReference) }
	enum := func(name string, values ...string) c.Attribute { v := biz(name, c.TypeEnum); v.Enum = values; return v }
	period := func(name string) c.Attribute { return enum(name, "am", "pm", "full", "none") }
	entity := func(name, table, description string, extra ...c.Attribute) c.Entity {
		return c.Entity{Name: name, Domain: "attendance", Table: table, Key: "id", Description: description,
			Attributes: append([]c.Attribute{sys("id", c.TypeInteger), sys("tenantId", c.TypeString), ref("organizationId"), ref("createdBy"), sys("createdAt", c.TypeTimestamp)}, extra...),
			Relations:  []c.Relation{{Name: "organization", Kind: "one", Target: "organization", Via: "organization_id", Required: true}, {Name: "author", Kind: "one", Target: "account", Via: "created_by", Required: true}}}
	}
	day := biz("day", c.TypeDate)
	pay := enum("payType", "monthly", "hourly")
	reason := biz("reason", c.TypeString)
	reason.Sensitive = true
	revision := sys("revision", c.TypeInteger)
	rule := entity(ruleEntity, "attendance_rules", "Effective versions of monthly and hourly attendance rules.", pay, biz("effectiveDate", c.TypeDate), biz("splitTime", c.TypeString), biz("description", c.TypeString))
	holiday := entity(holidayEntity, "attendance_holidays", "Company calendar including make-up workdays, cancelled and partial holidays.", day, enum("period", "am", "pm", "full", "none", "makeup"), biz("label", c.TypeString), revision)
	coverage := entity(coverageEntity, "attendance_coverage", "Operator attestation of complete source coverage for one local day.", day, reason)
	recognition := entity(recognitionEntity, "attendance_recognitions", "Daily determination based on a specific revision of attendance evidence.", ref("employeeId"), day, revision, sys("basis", c.TypeString), pay, period("attendance"), period("holidayWork"), biz("minutes", c.TypeInteger), biz("holidayMinutes", c.TypeInteger), reason)
	recognition.Relations = append(recognition.Relations, c.Relation{Name: "employee", Kind: "one", Target: "hr_employee", Via: "employee_id", Required: true})
	state := enum("state", "calculated", "closed")
	state.Kind = c.AttributeState
	snapshot := biz("snapshot", c.TypeJSON)
	snapshot.Shape = "object"
	snapshot.Sensitive = true
	settlement := entity(periodEntity, "attendance_periods", "Versioned monthly settlement with immutable evidence and results.", biz("month", c.TypeString), sys("version", c.TypeInteger), state, sys("digest", c.TypeString), snapshot,
		c.Attribute{Name: "closedBy", Kind: c.AttributeReference, Type: c.TypeReference, Nullable: true}, c.Attribute{Name: "closedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true})
	settlement.Relations = append(settlement.Relations, c.Relation{Name: "closer", Kind: "one", Target: "account", Via: "closed_by"})
	settlement.States = []c.State{{Name: "calculated"}, {Name: "closed", Terminal: true}}
	settlement.Transitions = []c.Transition{{To: "calculated", Capability: "attendance.period.calculate"}, {From: []string{"calculated"}, To: "closed", Capability: "attendance.period.close"}}
	result := []c.Entity{rule, holiday, coverage, recognition, settlement}
	details := func(name string) c.Attribute {
		a := biz(name, c.TypeJSON)
		a.Shape = "object"
		a.Sensitive = true
		return a
	}
	policy := entity(policyEntity, "attendance_policies", "Versioned working time policy with an effective employee or organization scope.", pay, biz("effectiveDate", c.TypeDate), biz("scopeKey", c.TypeString), biz("disabled", c.TypeBoolean), details("config"))
	result = append(result, policy)
	localRule := entity(checkinRuleEntity, "attendance_checkin_rules", "Local check-in configuration and current revision.", revision)
	localRevision := entity(checkinRevisionEntity, "attendance_checkin_rule_revisions", "Complete local check-in configuration and roster at one revision.", ref("ruleId"), revision, sys("schemaVersion", c.TypeInteger), details("config"))
	localRevision.Relations = append(localRevision.Relations, c.Relation{Name: "rule", Kind: "one", Target: checkinRuleEntity, Via: "rule_id", Required: true})
	result = append(result, localRule, localRevision)
	employeeRecord := func(name, table, desc string, attrs ...c.Attribute) c.Entity {
		v := entity(name, table, desc, append([]c.Attribute{ref("employeeId")}, attrs...)...)
		v.Relations = append(v.Relations, c.Relation{Name: "employee", Kind: "one", Target: "hr_employee", Via: "employee_id", Required: true})
		return v
	}
	reply := biz("reply", c.TypeString)
	reply.Sensitive = true
	result = append(result, employeeRecord(confirmationEntity, "attendance_confirmations", "Employee confirmation of a specific computed result.", biz("month", c.TypeString), sys("basis", c.TypeString), details("result")),
		employeeRecord(feedbackEntity, "attendance_feedback", "Employee initiated daily feedback and the authorized response.", day, sys("basis", c.TypeString), revision, reason, reply, c.Attribute{Name: "answeredBy", Kind: c.AttributeReference, Type: c.TypeReference, Nullable: true}, c.Attribute{Name: "answeredAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true}),
		employeeRecord(shorteningEntity, "attendance_leave_returns", "Verified earlier end of an effective absence.", day, sys("sourceKey", c.TypeString), biz("endTime", c.TypeTimestamp)))
	result[len(result)-2].Relations = append(result[len(result)-2].Relations, c.Relation{Name: "respondent", Kind: "one", Target: "account", Via: "answered_by"})
	result = append(result, intakeEntities()...)
	return append(result, requestEntities()...)
}
