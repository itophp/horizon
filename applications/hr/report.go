package hr

import (
	"context"
	"math"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const reportName = "hr.report.monthly"

func (p Plugin) reportEntries() []registry.Entry {
	count := c.Int(0, 1<<53-1)
	decimal := &c.Schema{Type: "number"}
	distribution := many(c.Object(fields{
		"id": number(), "label": c.Text(), "code": c.Text(), "count": count, "share": decimal,
	}, "id", "label", "code", "count", "share"))
	output := c.Object(fields{
		"month": c.Str(7, 7), "latestMonth": c.Str(7, 7), "start": dateSchema(), "cutoff": dateSchema(),
		"opening": count, "closing": count, "hires": count, "regularizations": count, "transfers": count, "departures": count,
		"average": decimal, "turnover": decimal,
		"departments": distribution, "jobs": distribution, "grades": distribution, "tenure": distribution,
	}, "month", "latestMonth", "start", "cutoff", "opening", "closing", "hires", "regularizations", "transfers", "departures",
		"average", "departments", "jobs", "grades", "tenure")
	read := entry(reportName, "Summarize monthly staffing, effective movements and tenure", "read",
		c.Object(fields{"month": c.Str(7, 7)}), output, c.Handler{Execute: p.monthlyReport})
	read.Definition.Entity = employee
	read.Definition.Entities = []string{employee, changeEntity, catalogEntity, "department"}
	return []registry.Entry{read}
}

// Use a single statement so the event totals and every breakdown refer to the
// same snapshot. Neither the row keys nor the data contain employee identifiers.
var monthlyReportQuery = "WITH " + workforceCTE + `,
report_flows AS (
 SELECT count(*) FILTER (WHERE x.kind='regularization') AS regularizations,
        count(*) FILTER (WHERE x.kind='transfer') AS transfers,
        count(*) FILTER (WHERE x.kind='departure') AS departures
 FROM hr_changes x JOIN hr_employees e ON x.tenant_id=e.tenant_id AND x.employee_id=e.id
 WHERE e.tenant_id=$1 AND e.organization_id=$2 AND e.actual_date IS NOT NULL AND x.stage='applied'
   AND x.effective_date BETWEEN $4::text::date AND $3::text::date
), report_buckets AS (
 SELECT g.dimension, g.label, g.code, count(*) AS n
 FROM workforce w
 LEFT JOIN identity_departments d ON d.tenant_id=$1 AND d.organization_id=$2 AND d.id=(w.assignment->>'departmentId')::bigint
 LEFT JOIN hr_catalog_entries j ON j.tenant_id=$1 AND j.organization_id=$2 AND j.kind='job' AND j.id=` + matchCatalog("w.assignment", "job") + `
 LEFT JOIN hr_catalog_entries l ON l.tenant_id=$1 AND l.organization_id=$2 AND l.kind='grade' AND l.id=` + matchCatalog("w.assignment", "grade") + `
 CROSS JOIN LATERAL (VALUES
   ('departments',d.name,d.code),
   ('jobs',j.name,j.code),
   ('grades',l.name,l.code),
   ('tenure',extract(year FROM age($3::text::date,w.actual_date))::int::text,'')
 ) AS g(dimension,label,code)
 GROUP BY g.dimension,g.label,g.code
)
SELECT (SELECT count(*) FROM workforce),
       (SELECT count(*) FROM hr_employees e WHERE e.tenant_id=$1 AND e.organization_id=$2
        AND e.actual_date BETWEEN $4::text::date AND $3::text::date),
       f.regularizations,f.transfers,f.departures,
       COALESCE((SELECT jsonb_agg(jsonb_build_object(
         'dimension',dimension,'label',coalesce(label,''),'code',coalesce(code,''),'count',n)
         ORDER BY dimension, CASE WHEN dimension='tenure' THEN label::int END, n DESC,label,code)
         FROM report_buckets),'[]'::jsonb)
FROM report_flows f`

func (p Plugin) monthlyReport(ctx context.Context, in c.Input) (c.Output, error) {
	scope, err := p.orgAccess(ctx, reportName)
	if err != nil {
		return c.Output{}, err
	}
	month, start, cutoff, currentMonth, err := p.monthWindow(ctx, scope, in)
	if err != nil {
		return c.Output{}, err
	}
	if start > cutoff {
		return c.Output{}, c.Invalid("hrFutureMonth", "month", "")
	}
	var closing, hires, regularizations, transfers, departures int64
	var groups []object
	err = p.Core.Pool.QueryRow(ctx, monthlyReportQuery, scope.tenant, scope.org, cutoff, start).Scan(
		&closing, &hires, &regularizations, &transfers, &departures, &groups)
	if err != nil {
		return c.Output{}, err
	}

	// Reversing this month's arrivals and departures gives headcount at
	// the end of the preceding day, including first-day departures.
	opening := closing - hires + departures
	average := float64(opening+closing) / 2
	result := object{
		"month": month, "latestMonth": currentMonth, "start": start, "cutoff": cutoff, "opening": opening, "closing": closing,
		"hires": hires, "regularizations": regularizations, "transfers": transfers, "departures": departures,
		"average": average, "departments": []object{}, "jobs": []object{}, "grades": []object{}, "tenure": []object{},
	}
	if average > 0 {
		result["turnover"] = reportPercent(departures, average)
	}
	for _, group := range groups {
		key := str(group, "dimension")
		delete(group, "dimension")
		rows := result[key].([]object)
		group["id"] = len(rows) + 1
		group["share"] = reportPercent(integer(group, "count"), float64(closing))
		result[key] = append(rows, group)
	}
	return c.Output{Data: result}, nil
}

func reportPercent(n int64, denominator float64) float64 {
	return math.Round(float64(n)*10000/denominator) / 100
}
