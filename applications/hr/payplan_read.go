package hr

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

// Resolve the effective version BEFORE testing scope and pay type. A narrower
// successor must not accidentally make its predecessor applicable again.
const payPlanEligible = ` FROM hr_pay_plans p
 WHERE p.tenant_id=$1 AND p.organization_id=$2 AND p.payer_id=$3
 AND p.stage='effective' AND p.effective_date<=$4::text::date AND NOT EXISTS (
   SELECT 1 FROM hr_pay_plans n WHERE n.tenant_id=p.tenant_id AND n.organization_id=p.organization_id
    AND n.payer_id=p.payer_id AND n.code=p.code AND n.stage='effective'
    AND n.effective_date>p.effective_date AND n.effective_date<=$4::text::date)
 AND p.pay_type=$5 AND (p.department_id IS NULL OR p.department_id=$6) AND (p.job_id IS NULL OR p.job_id=$7)`

func applicablePayPlan(ctx context.Context, tx pgx.Tx, s access, payerID, planID int64, day, payType string, assignment object) (payPlan, error) {
	var p payPlan
	if err := payerAllowed(ctx, tx, s, payerID); err != nil {
		return p, err
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM hr_payers WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 FOR SHARE`, s.tenant, s.org, payerID); err != nil {
		return p, err
	}
	err := tx.QueryRow(ctx, `SELECT id,payer_id,code,name,pay_type,basis,incentive,version,items`+payPlanEligible+` AND p.id=$8`,
		s.tenant, s.org, payerID, day, payType, integer(assignment, "departmentId"), integer(assignment, "jobId"), planID).
		Scan(&p.ID, &p.PayerID, &p.Code, &p.Name, &p.PayType, &p.Basis, &p.Incentive, &p.Version, &p.Items)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, c.Invalid("hrPayPlanScope", "planId", "")
	}
	return p, err
}

func (p Plugin) payPlanOptions(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payPlanOptionsName)
	if err != nil {
		return c.Output{}, err
	}
	var req struct {
		IDs                          []int64
		PayerID, DepartmentID, JobID int64
		Search, Day, PayType         string
	}
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	if err = payerAllowed(ctx, p.Core.Pool, s, req.PayerID); err != nil {
		return c.Output{}, err
	}
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(v ORDER BY v.code),'[]'::jsonb) FROM (
 SELECT id,name AS label,code,true AS active,basis,incentive,version,items`+payPlanEligible+`
 AND CASE WHEN cardinality($8::bigint[])>0 THEN p.id=ANY($8) ELSE position(lower($9) in lower(p.name||' '||p.code))>0 END
 ORDER BY code LIMIT 100) v`, s.tenant, s.org, req.PayerID, req.Day, req.PayType, req.DepartmentID, req.JobID, req.IDs, req.Search).Scan(&items)
	return c.Output{Data: object{"items": items}}, err
}

const payPlanSummary = `jsonb_build_object('id',p.id::text,'code',p.code,'name',p.name,'version',p.version,'stage',p.stage,
 'effectiveDate',p.effective_date,'basis',p.basis,'incentive',p.incentive,'payer',a.name||' · '||a.code,
 'department',coalesce(d.name||' · '||d.code,''),'job',coalesce(j.name||' · '||j.code,''))`
const payPlanSource = ` FROM hr_pay_plans p
 JOIN hr_payers a ON a.tenant_id=p.tenant_id AND a.organization_id=p.organization_id AND a.id=p.payer_id
 LEFT JOIN identity_departments d ON d.tenant_id=p.tenant_id AND d.organization_id=p.organization_id AND d.id=p.department_id
 LEFT JOIN hr_catalog_entries j ON j.tenant_id=p.tenant_id AND j.organization_id=p.organization_id AND j.id=p.job_id`
const payPlanAccess = ` WHERE p.tenant_id=$1 AND p.organization_id=$2 AND p.payer_id IN (` + payerAccessSQL + `)`

func (p Plugin) payPlanList(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payPlanListName)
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
	var total, pending, approved, effective int64
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `WITH visible AS (
 SELECT p.id,p.stage,`+payPlanSummary+` AS item`+payPlanSource+payPlanAccess+`
 AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset($4::jsonb) f(key text,value text)
 WHERE NOT CASE f.key WHEN 'keyword' THEN position(lower(f.value) in lower(concat_ws(' ',p.name,p.code,a.code,a.name,d.name,j.name)))>0
 WHEN 'stage' THEN p.stage=f.value END))
 SELECT count(*),count(*) FILTER(WHERE stage='pending'),count(*) FILTER(WHERE stage='approved'),count(*) FILTER(WHERE stage='effective'),
 coalesce((SELECT jsonb_agg(item ORDER BY id DESC) FROM (SELECT * FROM visible ORDER BY id DESC LIMIT $5 OFFSET $6) v),'[]'::jsonb)
 FROM visible`, s.tenant, s.org, s.actor, filters, size, (page-1)*size).Scan(&total, &pending, &approved, &effective, &items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items, "page": page, "pageSize": size, "total": total, "pending": pending, "approved": approved, "effective": effective}}, nil
}

func (p Plugin) payPlanGet(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payPlanGetName)
	if err != nil {
		return c.Output{}, err
	}
	today, err := p.today(ctx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	var item object
	err = p.Core.Pool.QueryRow(ctx, "SELECT "+payPlanSummary+` || jsonb_strip_nulls(jsonb_build_object(
 'revision',p.revision,'payerId',p.payer_id,'departmentId',p.department_id,'jobId',p.job_id,'items',p.items,'trial',p.trial,
 'rounding',p.rounding,'cost',p.cost,'createdAt',p.created_at,'reviewedAt',p.reviewed_at,'appliedAt',p.applied_at,'reviewNote',p.review_note,
 'author',maker.full_name,'reviewer',checker.full_name,'operator',operator.full_name,'own',p.created_by=$3,'due',p.effective_date<=$5::text::date,
 'latest',NOT EXISTS(SELECT 1 FROM hr_pay_plans n WHERE n.tenant_id=p.tenant_id AND n.organization_id=p.organization_id
  AND n.payer_id=p.payer_id AND n.code=p.code AND n.version>p.version)))`+payPlanSource+`
 LEFT JOIN account_profile_directory maker ON maker.tenant_id=p.tenant_id AND maker.id=p.created_by
 LEFT JOIN account_profile_directory checker ON checker.tenant_id=p.tenant_id AND checker.id=p.reviewed_by
 LEFT JOIN account_profile_directory operator ON operator.tenant_id=p.tenant_id AND operator.id=p.applied_by`+payPlanAccess+` AND p.id::text=$4`,
		s.tenant, s.org, s.actor, str(in, "id"), today).Scan(&item)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return c.Output{Data: item}, nil
}
