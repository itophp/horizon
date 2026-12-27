package hr

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Submit recalculates the sample and verifies the digest of the exact rules,
// author and result. Only the server's recomputed amounts are retained.
func (p Plugin) preparePayPlan(ctx context.Context, db dbgen.DBTX, s access, in c.Input) (planDefinition, object, error) {
	var d planDefinition
	if err := c.Bind(in, &struct{ Definition *planDefinition }{&d}); err != nil {
		return d, nil, err
	}
	if err := payerAllowed(ctx, db, s, d.PayerID); err != nil {
		return d, nil, err
	}
	if d.DepartmentID != 0 {
		if _, err := p.authorize(ctx, referenceName); err != nil {
			return d, nil, err
		}
		options, err := p.Core.Identity.WithReadQueries(dbgen.New(db)).ReferenceOptions(ctx, "departments", "", d.DepartmentID)
		if err != nil {
			return d, nil, err
		}
		if len(options) != 1 || options[0].ID != d.DepartmentID {
			return d, nil, c.Invalid("hrReference", "departmentId", "")
		}
		err = db.QueryRow(ctx, `SELECT id FROM identity_departments WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND status='active' FOR SHARE`, s.tenant, s.org, d.DepartmentID).Scan(&d.DepartmentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return d, nil, c.Invalid("hrReference", "departmentId", "")
		}
		if err != nil {
			return d, nil, err
		}
	}
	if d.JobID != 0 {
		if _, err := p.authorize(ctx, catalogName("job", "options")); err != nil {
			return d, nil, err
		}
		err := db.QueryRow(ctx, `SELECT id FROM hr_catalog_entries WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND kind='job' AND active FOR SHARE`, s.tenant, s.org, d.JobID).Scan(&d.JobID)
		if errors.Is(err, pgx.ErrNoRows) {
			return d, nil, c.Invalid("hrReference", "jobId", "")
		}
		if err != nil {
			return d, nil, err
		}
	}
	trial, err := planTrial(&d)
	if err != nil {
		return d, nil, err
	}
	trial["token"] = c.Digest(c.Input{"tenant": s.tenant, "organization": s.org, "actor": s.actor, "definition": d, "trial": trial})
	return d, trial, nil
}

func (p Plugin) payPlanPreview(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, payPlanPreviewName)
	if err != nil {
		return c.Output{}, err
	}
	_, trial, err := p.preparePayPlan(ctx, p.Core.Pool, s, in)
	return c.Output{Data: trial}, err
}

func (p Plugin) payPlanRequest(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, payPlanRequestName)
	if err != nil {
		return c.Output{}, err
	}
	if _, err = p.authorize(ctx, payPlanPreviewName); err != nil {
		return c.Output{}, err
	}
	d, trial, err := p.preparePayPlan(ctx, tx, s, in)
	if err != nil {
		return c.Output{}, err
	}
	if trial["token"] != str(in, "token") {
		return c.Output{}, c.Invalid("hrPayPlanPreview", "token", "")
	}
	payType := "monthly"
	if d.Basis == "hourly" {
		payType = "hourly"
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_pay_plans
 (tenant_id,organization_id,payer_id,code,name,version,stage,effective_date,department_id,job_id,pay_type,basis,incentive,rounding,cost,items,trial,created_by)
 SELECT $1,$2,$3,$4,$5,$6::bigint+1,'pending',$7::text::date,nullif($8::bigint,0),nullif($9::bigint,0),$10,$11,$12,$13,$14,$15,$16,$17
 WHERE (SELECT coalesce(max(version),0) FROM hr_pay_plans WHERE tenant_id=$1 AND organization_id=$2 AND payer_id=$3 AND code=$4)=$6
 ON CONFLICT DO NOTHING RETURNING id`, s.tenant, s.org, d.PayerID, d.Code, d.Name, d.BaseVersion, d.EffectiveDate, d.DepartmentID, d.JobID, payType, d.Basis, d.Incentive, d.Rounding, d.Cost, d.Items, trial, s.actor).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Invalid("hrPayPlanVersion", "definition.code", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	return payChange(id, 1, payPlanEntity, "hr.payPlan.requested"), nil
}

func (p Plugin) lockPayPlan(ctx context.Context, tx pgx.Tx, in c.Input, action, stage string) (access, int64, error) {
	s, err := p.orgAccessWith(ctx, tx, action)
	if err != nil {
		return s, 0, err
	}
	var id, payer, author int64
	var day string
	err = tx.QueryRow(ctx, `SELECT id,payer_id,created_by,effective_date::text FROM hr_pay_plans
 WHERE tenant_id=$1 AND organization_id=$2 AND payer_id IN (`+payerAccessSQL+`)
 AND id::text=$4 AND revision=$5 AND stage=$6 FOR UPDATE`, s.tenant, s.org, s.actor, str(in, "id"), integer(in, "revision"), stage).Scan(&id, &payer, &author, &day)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, 0, c.Problem("conflict")
	}
	if err != nil {
		return s, 0, err
	}
	if err = payerAllowed(ctx, tx, s, payer); err != nil {
		return s, 0, err
	}
	if action == payPlanReviewName && author == s.actor {
		return s, 0, c.Problem("forbidden")
	}
	if action == payPlanApplyName {
		today, err := p.todayWith(ctx, tx, s.tenant)
		if err != nil {
			return s, 0, err
		}
		if today < day {
			return s, 0, c.Invalid("hrPayPlanFuture", "id", "")
		}
	}
	return s, id, nil
}

func (p Plugin) payPlanReview(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, id, err := p.lockPayPlan(ctx, tx, in, payPlanReviewName, "pending")
	if err != nil {
		return c.Output{}, err
	}
	stage := "rejected"
	if in["approve"] == true {
		stage = "approved"
	}
	var revision int64
	err = tx.QueryRow(ctx, `UPDATE hr_pay_plans SET stage=$3,revision=revision+1,reviewed_by=$4,reviewed_at=now(),review_note=$5
 WHERE tenant_id=$1 AND id=$2 RETURNING revision`, s.tenant, id, stage, s.actor, str(in, "note")).Scan(&revision)
	if err != nil {
		return c.Output{}, err
	}
	return payChange(id, revision, payPlanEntity, "hr.payPlan.reviewed"), nil
}

func (p Plugin) payPlanApply(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, id, err := p.lockPayPlan(ctx, tx, in, payPlanApplyName, "approved")
	if err != nil {
		return c.Output{}, err
	}
	// Lock the payer before activation so a concurrent salary confirmation
	// observes a consistent set of effective rules for the selected day.
	if _, err = tx.Exec(ctx, `SELECT id FROM hr_payers WHERE tenant_id=$1 AND id=(SELECT payer_id FROM hr_pay_plans WHERE tenant_id=$1 AND id=$2) FOR NO KEY UPDATE`, s.tenant, id); err != nil {
		return c.Output{}, err
	}
	var revision int64
	err = tx.QueryRow(ctx, `UPDATE hr_pay_plans SET stage='effective',revision=revision+1,applied_by=$3,applied_at=now()
 WHERE tenant_id=$1 AND id=$2 RETURNING revision`, s.tenant, id, s.actor).Scan(&revision)
	if err != nil {
		return c.Output{}, err
	}
	return payChange(id, revision, payPlanEntity, "hr.payPlan.applied"), nil
}
