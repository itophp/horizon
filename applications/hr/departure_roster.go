package hr

import ar "horizon/foundation/kernel/applicationruntime"

var departureViews = []string{"departureSettlement", "departureConfirm", "departureWaiting", "departureDue", "departureExceptions"}

func departureFilterFields() []ar.ListFilterField {
	state := func(name, prefix string, values ...string) ar.ListFilterField {
		f := ar.ListFilterField{Key: name, LabelKey: "hr:departure." + name, ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq"}
		for _, v := range values {
			f.Options = append(f.Options, ar.ListFilterOption{Value: v, LabelKey: "hr:departure." + prefix + "." + v})
		}
		return f
	}
	return []ar.ListFilterField{
		{Key: "effectiveDate", LabelKey: "hr:roster.effective", ValueType: "date", Conditions: []string{"eq", "gte", "lte"}, DefaultCondition: "eq", DefaultVisible: true},
		state("settlementStage", "settlementStages", "notStarted", "draft", "pending", "returned", "approved", "historical"),
		state("wecomState", "wecomStates", "notStarted", "pending", "sending", "failed", "unknown", "removed", "verified", "notApplicable", "historical"),
	}
}

// List only recorded workflow states. Recheck live payroll/attendance evidence
// in detail and under lock when confirming. Never project financial amounts here.
const departuresPage = `SELECT x.id AS id, x.id AS "changeId", e.id::text AS "employeeId",` + rosterBasic + `,x.kind,
 x.effective_date::text AS "effectiveDate", coalesce(x.details->>'lastWorkingDay','') AS "lastWorkingDay",
 x.stage, ` + openTaskCount + ` AS "openTasks",a.snapshot->>'submissionStatus' AS submission,
 a.snapshot->>'syncStatus' AS sync,a.snapshot->'detail'->>'businessStatus' AS business,
 progress.settlement AS "settlementStage",progress.removal AS "wecomState"
 FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id` +
	changeApprovalJoin + `
 LEFT JOIN hr_departure_settlements ds ON ds.tenant_id=x.tenant_id AND ds.change_id=x.id
 LEFT JOIN hr_departure_wecom dw ON dw.tenant_id=x.tenant_id AND dw.change_id=x.id
 CROSS JOIN LATERAL (SELECT x.stage='submitted' AND x.employee_revision=e.assignment_revision AND e.status<>'departed'
   AND a.snapshot->>'submissionStatus'='accepted' AND a.snapshot->>'syncStatus'='synced'
   AND a.snapshot->'detail'->>'businessStatus'='approved' AS ready) auth
 CROSS JOIN LATERAL (SELECT
  coalesce(ds.stage,CASE WHEN auth.ready THEN 'draft' WHEN x.stage='applied' THEN 'historical' ELSE 'notStarted' END) AS settlement,
  coalesce(dw.state,CASE WHEN x.stage='applied' THEN 'historical' ELSE 'notStarted' END) AS removal) progress` +
	rosterFilterStart + `
   WHEN 'effectiveDate' THEN CASE f.condition
      WHEN 'gte' THEN x.effective_date>=f.value::date
      WHEN 'lte' THEN x.effective_date<=f.value::date
      ELSE x.effective_date=f.value::date END
   WHEN 'settlementStage' THEN progress.settlement=f.value
   WHEN 'wecomState' THEN progress.removal=f.value
   ELSE false END
 ) AND x.kind='departure'
 AND CASE $7::text
  WHEN 'departure' THEN true
  WHEN 'departureSettlement' THEN auth.ready OR (x.stage='applied' AND ds.stage='approved')
  WHEN 'departureConfirm' THEN x.stage='applied' OR (auth.ready AND ds.stage='approved')
  WHEN 'departureWaiting' THEN auth.ready AND progress.settlement<>'approved'
  WHEN 'departureDue' THEN auth.ready AND x.effective_date<=$6::text::date
  WHEN 'departureExceptions' THEN dw.state IN ('pending','failed','unknown','sending')
  ELSE false END
 ORDER BY CASE WHEN x.stage='applied' THEN 2 WHEN x.effective_date<=$6::text::date THEN 0 ELSE 1 END,
 x.effective_date DESC,x.created_at DESC,x.id DESC`
