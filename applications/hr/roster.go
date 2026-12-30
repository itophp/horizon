package hr

import (
	"context"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	rosterName       = "hr.employee.list"
	rosterImportName = "hr.employee.import"
	rosterExportName = "hr.employee.export"
	rosterPageSize   = 20
)

var rosterViews = []string{"dashboard", "staff", "current", "active", "probation", "due", "late", "pending", "regularization", "transfer", "departure"}

// Keep string projections for employee views and CSV. An unknown date is
// blank on read, never an alternative input for confirmation or import.
func actualDateOutput() *c.Schema {
	return &c.Schema{AnyOf: []*c.Schema{dateSchema(), c.Enum("")}}
}

func (p Plugin) rosterEntries() []registry.Entry {
	filters, _ := rosterFilters()
	base := fields{"name": c.Text(), "employeeNo": c.Text(), "department": c.Text(), "job": c.Text(), "status": c.Text(), "actualDate": actualDateOutput()}
	export := entry(rosterExportName, "Export the filtered basic employee register", "read", c.Object(fields{"filters": filters}),
		c.Object(fields{"items": c.ConfidentialField(many(c.Object(base, "name", "employeeNo", "department", "job", "status", "actualDate")))}, "items"),
		c.Handler{Execute: p.exportRoster})
	row := fields{"changeId": caseKey(), "settlementStage": c.Text(), "wecomState": c.Text(), "lastWorkingDay": c.Text(), "id": caseKey(), "employeeId": caseKey(), "supervisor": c.Text(), "category": c.Text(), "employment": c.Text(), "grade": c.Text(), "probationDue": c.Text(), "remaining": c.Text(),
		"kind": c.Text(), "effectiveDate": dateSchema(), "step": c.Text(), "openTasks": c.Int(0, 1<<53-1)}
	for k, v := range base {
		row[k] = v
	}
	out := fields{"items": many(c.Object(row, "id", "employeeId", "name", "employeeNo", "department", "job", "status", "actualDate")),
		"total": c.Int(0, 1<<53-1), "page": number(), "pageSize": c.Int(1, 100)}
	for _, key := range dashboardMetrics {
		out[key] = c.Int(0, 1<<53-1)
	}
	views := append(append([]string{}, rosterViews...), departureViews...)
	listFilters, _ := departureFilters()
	list := entry(rosterName, "List employees, probation dates and personnel cases", "read",
		c.Object(fields{"view": c.Enum(views...), "page": c.Int(1, 1000000), "pageSize": c.Int(1, 100), "filters": listFilters}, "view"),
		c.Object(out, "items", "total", "page", "pageSize"), c.Handler{Execute: p.roster})
	return []registry.Entry{list, export, p.rosterImportEntry()}
}

// Filters operate on the current assignment only. Original onboarding and
// approval snapshots must never replace the employee's effective assignment.
const rosterFilterStart = `
 LEFT JOIN identity_departments d ON d.tenant_id=e.tenant_id AND d.organization_id=e.organization_id
  AND d.id=(e.assignment->>'departmentId')::bigint
 WHERE ` + staffScope + `
 AND NOT EXISTS (
  SELECT 1 FROM jsonb_to_recordset($5::jsonb) f(key text, condition text, value text)
  WHERE NOT CASE f.key
   WHEN 'keyword' THEN position(lower(f.value) in lower(concat_ws(' ',e.employee_no,e.assignment->>'name',d.name)))>0
   WHEN 'department' THEN position(lower(f.value) in lower(coalesce(d.name,'')))>0
   WHEN 'job' THEN position(lower(f.value) in lower(coalesce(e.assignment->>'job','')))>0
   WHEN 'category' THEN position(lower(f.value) in lower(coalesce(e.assignment->>'category','')))>0
   WHEN 'status' THEN e.status=f.value
   WHEN 'actualDate' THEN e.actual_date IS NOT NULL AND CASE f.condition
     WHEN 'gte' THEN e.actual_date>=f.value::date
     WHEN 'lte' THEN e.actual_date<=f.value::date
     ELSE e.actual_date=f.value::date END
`
const rosterFrom = rosterFilterStart + `   ELSE false END
 )`

const rosterBasic = `e.employee_no AS "employeeNo", coalesce(e.assignment->>'name','') AS name,
 coalesce(d.name,'') AS department, coalesce(e.assignment->>'job','') AS job,
 e.status, coalesce(e.actual_date::text,'') AS "actualDate"`

const openTaskCount = `(SELECT count(*) FROM jsonb_each(x.tasks) t WHERE coalesce(t.value->>'result','')='')`
const pendingCases = `(x.stage IN ('draft','preview','submitted') OR (x.stage='applied' AND ` + openTaskCount + `>0))`

// A date is compared as a calendar day in the workspace's configured time zone.
const probationWindow = `e.status='probation' AND e.probation_due<=$6::text::date+7`
const employeeViews = `
 AND CASE $7::text
  WHEN 'dashboard' THEN ` + probationWindow + `
  WHEN 'due' THEN ` + probationWindow + ` AND e.probation_due>=$6::text::date
  WHEN 'late' THEN e.status='probation' AND e.probation_due<$6::text::date
  WHEN 'current' THEN e.status<>'departed'
  WHEN 'staff' THEN true
  ELSE e.status=$7 END`

const employeesPage = `SELECT e.id::text AS id, e.id::text AS "employeeId",` + rosterBasic + `,
 coalesce(sup.full_name,'') AS supervisor,coalesce(e.assignment->>'category','') AS category,
 coalesce(e.assignment->>'employment','') AS employment,coalesce(e.assignment->>'grade','') AS grade,
 coalesce(e.probation_due::text,'') AS "probationDue",
 CASE WHEN e.status='probation' THEN coalesce((e.probation_due-$6::text::date)::text,'') ELSE '' END AS remaining
 FROM hr_employees e
 LEFT JOIN account_profile_directory sup ON sup.tenant_id=e.tenant_id AND sup.id=(e.assignment->>'supervisorId')::bigint` +
	rosterFrom + employeeViews + `
 ORDER BY CASE WHEN $7::text IN ('dashboard','probation','due','late') THEN e.probation_due END ASC NULLS LAST,
 e.actual_date DESC,e.id DESC`

const casesPage = `SELECT x.id::text AS id, e.id::text AS "employeeId",` + rosterBasic + `,x.kind,
 x.effective_date::text AS "effectiveDate",x.stage, ` + openTaskCount + ` AS "openTasks",
 a.snapshot->>'submissionStatus' AS submission,a.snapshot->>'syncStatus' AS sync,
 a.snapshot->'detail'->>'businessStatus' AS business
 FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id` +
	changeApprovalJoin + rosterFrom + `
 AND CASE WHEN $7::text='pending' THEN ` + pendingCases + ` ELSE x.kind=$7 END
 ORDER BY CASE WHEN $7::text='pending' AND x.effective_date<=$6::text::date THEN 0 ELSE 1 END,
 CASE WHEN $7::text='pending' THEN x.effective_date END ASC,
 x.created_at DESC, x.id DESC`

func (p Plugin) rosterArgs(ctx context.Context, action string, in c.Input) ([]any, error) {
	s, err := p.authorize(ctx, action)
	if err != nil {
		return nil, err
	}
	filters, err := c.ListFiltersJSON(in)
	if err != nil {
		return nil, err
	}
	return []any{s.tenant, s.all, s.actor, s.org, filters}, nil
}

func (p Plugin) roster(ctx context.Context, in c.Input) (c.Output, error) {
	args, err := p.rosterArgs(ctx, rosterName, in)
	if err != nil {
		return c.Output{}, err
	}
	today, err := p.today(ctx, args[0].(string))
	if err != nil {
		return c.Output{}, err
	}
	view := str(in, "view")
	page, size := integer(in, "page"), integer(in, "pageSize")
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = rosterPageSize
	}
	selection := employeesPage
	switch view {
	case "departure", "departureSettlement", "departureConfirm", "departureWaiting", "departureDue", "departureExceptions":
		selection = departuresPage
	case "pending", "regularization", "transfer":
		selection = casesPage
	}
	// Unpaged counts and the requested page share one statement and snapshot.
	// An offset beyond the last row still returns the current total.
	query := `WITH filtered AS MATERIALIZED (` + selection + `)
 SELECT (SELECT count(*) FROM filtered), coalesce(jsonb_agg(t),'[]'::jsonb)
 FROM (SELECT * FROM filtered LIMIT $8 OFFSET $9) t`
	var total int64
	var items []object
	args = append(args, today, view, size, (page-1)*size)
	if err = p.Core.Pool.QueryRow(ctx, query, args...).Scan(&total, &items); err != nil {
		return c.Output{}, err
	}
	for _, item := range items {
		if item["stage"] != nil {
			r := record{stage: str(item, "stage"), submission: str(item, "submission"), syncStatus: str(item, "sync"), business: str(item, "business")}
			item["step"] = r.status()
			for _, key := range []string{"stage", "submission", "sync", "business"} {
				delete(item, key)
			}
		}
	}
	data := object{"items": items, "page": page, "pageSize": size, "total": total}
	if view == "dashboard" {
		var current, active, probation, due, late, pending int64
		err = p.Core.Pool.QueryRow(ctx, `SELECT
 count(*) FILTER (WHERE e.status<>'departed'),
 count(*) FILTER (WHERE e.status='active'),
 count(*) FILTER (WHERE e.status='probation'),
 count(*) FILTER (WHERE `+probationWindow+` AND e.probation_due>=$6::text::date),
 count(*) FILTER (WHERE e.status='probation' AND e.probation_due<$6::text::date),
 coalesce(sum((SELECT count(*) FROM hr_changes x WHERE x.tenant_id=e.tenant_id AND x.employee_id=e.id AND `+pendingCases+`)),0)
 FROM hr_employees e`+rosterFrom, args[:6]...).Scan(&current, &active, &probation, &due, &late, &pending)
		if err != nil {
			return c.Output{}, err
		}
		data["current"], data["active"], data["probation"], data["due"], data["late"], data["pending"] = current, active, probation, due, late, pending
	}
	return c.Output{Data: data}, nil
}

func (p Plugin) exportRoster(ctx context.Context, in c.Input) (c.Output, error) {
	args, err := p.rosterArgs(ctx, rosterExportName, in)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := p.Core.Pool.Query(ctx, `SELECT `+rosterBasic+` FROM hr_employees e`+rosterFrom+` ORDER BY e.actual_date DESC,e.id DESC`, args...)
	if err != nil {
		return c.Output{}, err
	}
	defer rows.Close()
	items := []object{}
	for rows.Next() {
		var employeeNo, name, department, job, status, actual string
		if err = rows.Scan(&employeeNo, &name, &department, &job, &status, &actual); err != nil {
			return c.Output{}, err
		}
		items = append(items, object{"employeeNo": employeeNo, "name": name, "department": department, "job": job, "status": status, "actualDate": actual})
	}
	if err = rows.Err(); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items}}, nil
}
