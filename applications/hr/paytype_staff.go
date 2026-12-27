package hr

import (
	"context"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

// The current job default is informational. Only p.pay_type and p.source
// describe the employee. Before the first confirmed entry show a gap.
const payPeople = payPostings + `, people AS (
 SELECT p.id::text AS id,e.employee_no AS "employeeNo",p.assignment->>'name' AS name,
 coalesce(d.name,'') AS department,coalesce(j.name||' · '||j.code,p.assignment->>'job','') AS job,
 $3::text AS day,p.posting AS "postingRevision",p.since AS "postingDate",coalesce(p.version_id,0) AS "baseId",
 coalesce(p.pay_type,'pending') AS "payType",coalesce(p.source,'unknown') AS source,
 coalesce(p.effective_date,p.since) AS "effectiveDate",
 coalesce(v.id,0) AS "defaultId",coalesce(v.pay_type,'') AS "jobDefault",coalesce(prev.pay_type,'') AS "previousType",
 CASE WHEN EXISTS(SELECT 1 FROM hr_changes x WHERE x.tenant_id=p.tenant_id AND x.employee_id=p.id
 AND x.kind='transfer' AND x.stage IN ('draft','preview','submitted') AND x.employee_revision=e.assignment_revision
 AND e.status<>'departed' AND ` + payJobChanged + `) THEN 'proposed' ELSE 'none' END AS transfer
 FROM payroll p JOIN hr_employees e ON e.tenant_id=p.tenant_id AND e.id=p.id
 LEFT JOIN identity_departments d ON d.tenant_id=p.tenant_id AND d.organization_id=p.organization_id
 AND d.id=(p.assignment->>'departmentId')::bigint
 LEFT JOIN hr_catalog_entries j ON j.tenant_id=p.tenant_id AND j.organization_id=p.organization_id AND j.id=p.job_id
 LEFT JOIN hr_pay_types prev ON prev.tenant_id=p.tenant_id AND prev.organization_id=p.organization_id
 AND prev.employee_id=p.id AND prev.id=p.prior_id
 LEFT JOIN LATERAL (
 SELECT id,pay_type FROM hr_job_pay_types v WHERE v.tenant_id=p.tenant_id AND v.organization_id=p.organization_id
 AND v.job_id=p.job_id AND v.effective_date<=CASE WHEN p.source='decision' THEN p.since ELSE $3::text::date END ORDER BY v.effective_date DESC,v.id DESC LIMIT 1
 ) v ON true
) `

func (p Plugin) listPayTypes(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payTypeListName)
	if err != nil {
		return c.Output{}, err
	}
	day := str(in, "day")
	if day == "" {
		day, err = p.today(ctx, s.tenant)
	} else {
		err = parseDay(day, "day")
	}
	if err != nil {
		return c.Output{}, err
	}
	filters, err := c.ListFiltersJSON(in)
	if err != nil {
		return c.Output{}, err
	}
	page, size := integer(in, "page"), integer(in, "pageSize")
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = rosterPageSize
	}
	var items []object
	var monthly, hourly, pending int64
	err = p.Core.Pool.QueryRow(ctx, payPeople+`, visible AS (
 SELECT * FROM people v WHERE NOT EXISTS (
 SELECT 1 FROM jsonb_to_recordset($4::jsonb) f(key text,value text)
 WHERE NOT CASE f.key
 WHEN 'keyword' THEN position(lower(f.value) in lower(concat_ws(' ',v.name,v."employeeNo",v.job,v.department)))>0
 WHEN 'payType' THEN v."payType"=f.value END)
 ) SELECT coalesce((SELECT jsonb_agg(to_jsonb(v) ORDER BY ("payType"='pending') DESC,transfer DESC,"employeeNo",id)
 FROM (SELECT * FROM visible ORDER BY ("payType"='pending') DESC,transfer DESC,"employeeNo",id LIMIT $5 OFFSET $6) v),'[]'),
 count(*) FILTER(WHERE "payType"='monthly'),count(*) FILTER(WHERE "payType"='hourly'),
 count(*) FILTER(WHERE "payType"='pending') FROM visible`,
		s.tenant, s.org, day, filters, size, (page-1)*size).Scan(&items, &monthly, &hourly, &pending)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"day": day, "page": page, "pageSize": size, "total": monthly + hourly + pending, "items": items, "monthly": monthly, "hourly": hourly, "pending": pending}}, nil
}

func (p Plugin) getPayType(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payTypeGetName)
	if err != nil {
		return c.Output{}, err
	}
	day := str(in, "day")
	if err = parseDay(day, "day"); err != nil {
		return c.Output{}, err
	}
	var person object
	var employeeID int64
	var history []object
	err = p.Core.Pool.QueryRow(ctx, payPeople+`SELECT to_jsonb(v),v.id::bigint,(
 SELECT coalesce(jsonb_agg(jsonb_build_object('id',h.id,'effectiveDate',h.effective_date,
 'job',coalesce(j.name||' · '||j.code,m.proposed_assignment->>'job',first_move.previous_assignment->>'job',e.assignment->>'job',''),
 'payType',h.pay_type,'source',h.source,'createdAt',h.created_at,'author',coalesce(a.full_name,''),
 'defaultSince',coalesce(jd.effective_date::text,'')) ORDER BY h.effective_date DESC,h.id DESC),'[]')
 FROM hr_pay_types h
 JOIN hr_employees e ON e.tenant_id=h.tenant_id AND e.id=h.employee_id
 LEFT JOIN hr_catalog_entries j ON j.tenant_id=h.tenant_id AND j.organization_id=h.organization_id AND j.id=h.job_id
 LEFT JOIN hr_job_pay_types jd ON jd.tenant_id=h.tenant_id AND jd.organization_id=h.organization_id AND jd.id=h.default_id
 LEFT JOIN account_profile_directory a ON a.tenant_id=h.tenant_id AND a.id=h.created_by
 LEFT JOIN hr_changes m ON m.tenant_id=h.tenant_id AND m.employee_id=h.employee_id AND m.employee_revision=h.posting_revision
 AND m.kind='transfer' AND m.stage='applied'
 LEFT JOIN LATERAL (
 SELECT x.previous_assignment FROM hr_changes x WHERE x.tenant_id=e.tenant_id AND x.employee_id=e.id
 AND x.kind='transfer' AND x.stage='applied' ORDER BY x.employee_revision LIMIT 1
 ) first_move ON h.posting_revision=0
 WHERE h.tenant_id=$1 AND h.organization_id=$2 AND h.employee_id=v.id::bigint)
 FROM people v WHERE v.id=$4`, s.tenant, s.org, day, str(in, "id")).Scan(&person, &employeeID, &history)
	if err != nil {
		return c.Output{}, readError(err)
	}
	moves, err := pendingPayMoves(ctx, p.Core.Pool, s, employeeID)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"person": person, "history": history, "moves": moves}}, nil
}

func (p Plugin) lockPayEmployee(ctx context.Context, tx pgx.Tx, in c.Input, action string) (access, int64, error) {
	s, err := p.orgAccessWith(ctx, tx, action)
	if err != nil {
		return s, 0, err
	}
	if _, err = p.orgAccessWith(ctx, tx, payTypeGetName); err != nil {
		return s, 0, err
	}
	var employeeID int64
	err = tx.QueryRow(ctx, `SELECT id FROM hr_employees WHERE tenant_id=$1 AND organization_id=$2 AND id::text=$3 FOR UPDATE`, s.tenant, s.org, str(in, "id")).Scan(&employeeID)
	return s, employeeID, readError(err)
}

func (p Plugin) assignPayType(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, employeeID, err := p.lockPayEmployee(ctx, tx, in, payTypeAssignName)
	if err != nil {
		return c.Output{}, err
	}
	b := payBasis{employee: employeeID, day: str(in, "day")}
	if err = parseDay(b.day, "day"); err != nil {
		return c.Output{}, err
	}
	var since string
	err = tx.QueryRow(ctx, payPostings+`SELECT p.posting,p.since::text,coalesce(p.job_id,0),coalesce(p.version_id,0),
 coalesce(p.source,'unknown'),coalesce(p.prior_id,0),coalesce(prev.pay_type,'')
 FROM payroll p LEFT JOIN hr_pay_types prev ON prev.tenant_id=p.tenant_id AND prev.organization_id=p.organization_id
 AND prev.employee_id=p.id AND prev.id=p.prior_id WHERE p.id=$4`, s.tenant, s.org, b.day, employeeID).
		Scan(&b.posting, &since, &b.job, &b.version, &b.source, &b.prior, &b.previous)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if b.posting != integer(in, "postingRevision") || b.version != integer(in, "baseId") {
		return c.Output{}, c.Problem("conflict")
	}
	choice := str(in, "choice")
	if b.source == "decision" {
		if choice != "default" && choice != "retain" {
			return c.Output{}, c.Invalid("hrPayTypeDecision", "choice", "")
		}
		// A late decision resolves the whole pending posting from its first day.
		b.day = since
	}
	switch choice {
	case "default":
		if err = b.jobBasis(ctx, tx, s, true); err != nil {
			return c.Output{}, err
		}
		if b.defaultID == 0 {
			return c.Output{}, c.Invalid("hrPayTypeDefault", "choice", "")
		}
		if b.defaultID != integer(in, "defaultId") {
			return c.Output{}, c.Problem("conflict")
		}
		b.value, b.source, b.prior = b.jobDefault, "default", 0
	case "retain":
		if b.source != "decision" {
			return c.Output{}, c.Invalid("hrPayTypeDecision", "choice", "")
		}
		b.value, b.source = b.previous, "retained"
	default:
		b.value, b.source, b.prior = choice, "personal", 0
	}
	id, err := b.save(ctx, tx, s)
	if err != nil {
		return c.Output{}, err
	}
	return payResult(id, payTypeEntity, "hr.payType.assigned"), nil
}
