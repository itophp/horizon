package hr

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Derive tasks from effective personnel history, including imports and late
// confirmations. No salary or task failure can block a personnel decision.
const salaryScope = `WITH links AS (
 SELECT b.*,lead(b.effective_date) OVER(PARTITION BY b.employee_id ORDER BY b.effective_date) AS until
 FROM hr_payer_assignments b WHERE b.tenant_id=$1 AND b.organization_id=$2
), authorized AS (
 SELECT b.*,e.employee_no,e.assignment->>'name' AS name,e.actual_date,p.name||' · '||p.code AS payer
 FROM links b JOIN hr_employees e ON e.tenant_id=b.tenant_id AND e.organization_id=b.organization_id AND e.id=b.employee_id
 JOIN hr_payers p ON p.tenant_id=b.tenant_id AND p.organization_id=b.organization_id AND p.id=b.payer_id
 WHERE b.payer_id IN (` + payerAccessSQL + `) AND e.account_id IS DISTINCT FROM $3
), tasks AS (
 SELECT a.id AS link,'start' AS source,CASE WHEN a.actual_date=a.effective_date THEN 'arrival' ELSE 'payer' END AS kind,a.effective_date AS day
 FROM authorized a
 UNION ALL
 SELECT a.id,x.id,x.kind,x.effective_date FROM authorized a
 JOIN hr_changes x ON x.tenant_id=a.tenant_id AND x.employee_id=a.employee_id AND x.stage='applied'
 AND x.kind IN ('regularization','transfer') AND x.effective_date>=a.effective_date AND (a.until IS NULL OR x.effective_date<a.until)
), open_tasks AS (
 SELECT t.* FROM tasks t WHERE NOT EXISTS (SELECT 1 FROM hr_salary_changes v
 WHERE v.tenant_id=$1 AND v.assignment_id=t.link AND (v.source_key=t.source OR (t.source='start' AND v.kind='initial')) AND v.stage='effective')
) `

func (p Plugin) salaryList(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, salaryListName)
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
	var total, waiting, pending, approved int64
	err = p.Core.Pool.QueryRow(ctx, salaryScope+`, rows AS (
 SELECT a.id::text AS id,a.employee_no AS "employeeNo",a.name,a.payer,a.effective_date AS since,
 coalesce(a.until::text,'') AS until,t.tasks,coalesce(v.stage,CASE WHEN t.tasks>0 THEN 'waiting' ELSE 'effective' END) AS stage
 FROM authorized a
 CROSS JOIN LATERAL (SELECT count(*) AS tasks FROM open_tasks t WHERE t.link=a.id) t
 LEFT JOIN hr_salary_changes v ON v.tenant_id=$1 AND v.assignment_id=a.id AND v.stage IN ('pending','approved')
 ), visible AS (SELECT * FROM rows r WHERE NOT EXISTS (SELECT 1 FROM jsonb_to_recordset($4::jsonb) f(key text,value text)
 WHERE NOT CASE f.key WHEN 'keyword' THEN position(lower(f.value) in lower(concat_ws(' ',r.name,r."employeeNo",r.payer)))>0
 WHEN 'stage' THEN r.stage=f.value END))
 SELECT count(*),count(*) FILTER (WHERE stage='waiting'),count(*) FILTER (WHERE stage='pending'),count(*) FILTER (WHERE stage='approved'),
 coalesce((SELECT jsonb_agg(to_jsonb(v)-'rank' ORDER BY rank,"employeeNo",since DESC) FROM (
 SELECT *,CASE stage WHEN 'approved' THEN 1 WHEN 'pending' THEN 2 WHEN 'waiting' THEN 3 ELSE 4 END AS rank
 FROM visible ORDER BY rank,"employeeNo",since DESC LIMIT $5 OFFSET $6) v),'[]')
 FROM visible`, s.tenant, s.org, s.actor, filters, size, (page-1)*size).Scan(&total, &waiting, &pending, &approved, &items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items, "page": page, "pageSize": size, "total": total, "waiting": waiting, "pending": pending, "approved": approved}}, nil
}

func (p Plugin) salaryGet(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, salaryGetName)
	if err != nil {
		return c.Output{}, err
	}
	today, err := p.today(ctx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	var result object
	err = p.Core.Pool.QueryRow(ctx, salaryScope+`SELECT jsonb_build_object(
 'id',a.id::text,'name',a.name,'employeeNo',a.employee_no,'payer',a.payer,'payerId',a.payer_id,
 'since',a.effective_date,'until',coalesce(a.until::text,''),'today',$5::text,
 'tasks',coalesce((SELECT jsonb_agg(to_jsonb(t)-'link' ORDER BY day,source) FROM open_tasks t WHERE t.link=a.id),'[]'),
 'history',coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'id',v.id::text,'revision',v.revision,'kind',v.kind,'source',v.source_key,'stage',v.stage,'day',v.effective_date,
 'own',v.created_by=$3,'author',maker.full_name,'reviewer',reviewer.full_name,'operator',operator.full_name,
 'createdAt',v.created_at,'reviewedAt',v.reviewed_at,'appliedAt',v.applied_at,'note',v.review_note,'priorReview',v.prior_review,
 'plan',p.name||' · '||p.code,'planVersion',p.version,'basis',p.basis,'incentive',p.incentive,'snapshot',v.snapshot))
 ORDER BY (v.stage IN ('approved','pending')) DESC,v.effective_date DESC,v.id DESC)
 FROM hr_salary_changes v JOIN hr_pay_plans p ON p.tenant_id=v.tenant_id AND p.id=v.plan_id
 LEFT JOIN account_profile_directory maker ON maker.tenant_id=v.tenant_id AND maker.id=v.created_by
 LEFT JOIN account_profile_directory reviewer ON reviewer.tenant_id=v.tenant_id AND reviewer.id=v.reviewed_by
 LEFT JOIN account_profile_directory operator ON operator.tenant_id=v.tenant_id AND operator.id=v.applied_by
 WHERE v.tenant_id=a.tenant_id AND v.assignment_id=a.id),'[]'))
 FROM authorized a WHERE a.id::text=$4`, s.tenant, s.org, s.actor, str(in, "id"), today).Scan(&result)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return c.Output{Data: result}, nil
}

type salaryContext struct {
	link, payer, employee, payTypeID, previous, plan int64
	payType, basis                                   string
	assignment                                       object
	before                                           salarySnapshot
}

// Resolve the authorization interval before selecting personnel or wage
// history. Never use today's posting as a substitute for an earlier date.
func salaryAt(ctx context.Context, db dbgen.DBTX, s access, id, day string) (salaryContext, error) {
	var v salaryContext
	if err := parseDay(day, "day"); err != nil {
		return v, err
	}
	err := db.QueryRow(ctx, payPostings+`
 SELECT a.id,a.payer_id,a.employee_id,w.assignment,coalesce(w.pay_type,'pending'),coalesce(w.version_id,0),
 coalesce(prev.id,0),coalesce(prev.plan_id,0),coalesce(prev.snapshot,'{}'),coalesce(p.basis,'')
 FROM hr_payer_assignments a JOIN payroll w ON w.id=a.employee_id
 JOIN hr_employees e ON e.tenant_id=a.tenant_id AND e.id=a.employee_id
 LEFT JOIN LATERAL(SELECT v.id,v.plan_id,v.snapshot FROM hr_salary_changes v WHERE v.tenant_id=a.tenant_id AND v.assignment_id=a.id
 AND v.stage='effective' AND v.effective_date<=$3::text::date ORDER BY v.effective_date DESC,v.id DESC LIMIT 1) prev ON true
 LEFT JOIN hr_pay_plans p ON p.tenant_id=a.tenant_id AND p.id=prev.plan_id
 WHERE a.tenant_id=$1 AND a.organization_id=$2 AND a.id::text=$4 AND e.account_id IS DISTINCT FROM $5
 AND EXISTS(SELECT 1 FROM hr_payer_grants g WHERE g.tenant_id=$1 AND g.organization_id=$2 AND g.account_id=$5 AND g.payer_id=a.payer_id AND g.granted)
 AND a.effective_date<=$3::text::date AND NOT EXISTS (SELECT 1 FROM hr_payer_assignments b WHERE b.tenant_id=$1 AND b.organization_id=$2
 AND b.employee_id=a.employee_id AND b.effective_date>a.effective_date AND b.effective_date<=$3::text::date)`,
		s.tenant, s.org, day, id, s.actor).Scan(&v.link, &v.payer, &v.employee, &v.assignment, &v.payType, &v.payTypeID, &v.previous, &v.plan, &v.before, &v.basis)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, c.Invalid("hrSalaryPeriod", "day", "")
	}
	return v, err
}
func (p Plugin) salaryContext(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, salaryContextName)
	if err != nil {
		return c.Output{}, err
	}
	if _, err = p.orgAccess(ctx, salaryGetName); err != nil {
		return c.Output{}, err
	}
	v, err := salaryAt(ctx, p.Core.Pool, s, str(in, "id"), str(in, "day"))
	if err != nil {
		return c.Output{}, err
	}
	out := object{"payType": v.payType, "previousId": v.previous, "departmentId": integer(v.assignment, "departmentId"), "job": str(v.assignment, "job"), "payTypeId": v.payTypeID}
	if job := integer(v.assignment, "jobId"); job > 0 {
		out["jobId"] = job
	}
	if v.previous != 0 {
		out["previous"] = v.before
		out["basis"] = v.basis
	}
	return c.Output{Data: out}, nil
}
