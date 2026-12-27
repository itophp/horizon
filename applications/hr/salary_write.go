package hr

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

type salaryRequest struct {
	ID, EmployeeNo, Day, Source, PlanCode, Reason string
	Version, PlanID, PreviousID, PayTypeID        int64
	Keep                                          bool
	salaryValues
}

func (p Plugin) salaryAccess(ctx context.Context, tx pgx.Tx, action string) (access, error) {
	s, err := p.orgAccessWith(ctx, tx, action)
	if err != nil {
		return s, err
	}
	_, err = p.orgAccessWith(ctx, tx, salaryGetName)
	return s, err
}

func (p Plugin) requestSalary(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.salaryAccess(ctx, tx, salaryRequestName)
	if err != nil {
		return c.Output{}, err
	}
	var req struct{ Request salaryRequest }
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	return saveSalary(ctx, tx, s, req.Request, 0)
}

func (p Plugin) importSalaries(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.salaryAccess(ctx, tx, salaryImportName)
	if err != nil {
		return c.Output{}, err
	}
	var req struct {
		PayerID int64
		Rows    []salaryRequest
	}
	if err = c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	if err = payerAllowed(ctx, tx, s, req.PayerID); err != nil {
		return c.Output{}, err
	}
	// Acquire locks in the same order for overlapping batches.
	sort.Slice(req.Rows, func(i, j int) bool {
		return strings.ToLower(strings.TrimSpace(req.Rows[i].EmployeeNo)) < strings.ToLower(strings.TrimSpace(req.Rows[j].EmployeeNo))
	})
	out := c.Output{Data: object{"count": len(req.Rows)}}
	for _, r := range req.Rows {
		result, err := saveSalary(ctx, tx, s, r, req.PayerID)
		if err != nil {
			return c.Output{}, err
		}
		out.Events = append(out.Events, result.Events...)
	}
	return out, nil
}

func saveSalary(ctx context.Context, tx pgx.Tx, s access, r salaryRequest, batchPayer int64) (c.Output, error) {
	if err := parseDay(r.Day, "day"); err != nil {
		return c.Output{}, err
	}
	var link string
	err := tx.QueryRow(ctx, salaryScope+`
 SELECT a.id::text FROM authorized a JOIN hr_employees e ON e.tenant_id=a.tenant_id AND e.id=a.employee_id
 WHERE ($4::bigint=0 AND a.id::text=$5 OR a.payer_id=$4 AND lower(a.employee_no)=lower($6))
 AND a.effective_date<=$7::text::date AND (a.until IS NULL OR a.until>$7::text::date)
 FOR UPDATE OF e`, s.tenant, s.org, s.actor, batchPayer, r.ID, strings.TrimSpace(r.EmployeeNo), r.Day).Scan(&link)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Invalid("hrSalaryPeriod", "day", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	v, err := salaryAt(ctx, tx, s, link, r.Day)
	if err != nil {
		return c.Output{}, err
	}
	if v.payType == "pending" {
		return c.Output{}, c.Invalid("hrSalaryPending", "day", "")
	}
	if v.previous != r.PreviousID || batchPayer == 0 && r.PayTypeID != v.payTypeID {
		return c.Output{}, c.Problem("conflict")
	}
	if batchPayer != 0 {
		// Bulk entry creates initial profiles only. Match the explicit plan
		// version, then validate it against the employee's actual posting.
		err = tx.QueryRow(ctx, `SELECT p.id FROM hr_pay_plans p WHERE p.tenant_id=$1 AND p.organization_id=$2 AND p.payer_id=$3
 AND p.code=$4 AND p.version=$5 AND NOT EXISTS(SELECT 1 FROM hr_salary_changes h WHERE h.tenant_id=$1 AND h.assignment_id=$6 AND h.stage<>'rejected')`,
			s.tenant, s.org, batchPayer, strings.TrimSpace(r.PlanCode), r.Version, v.link).Scan(&r.PlanID)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, c.Invalid("hrSalaryImport", "rows", "")
		}
		if err != nil {
			return c.Output{}, err
		}
		r.Source = "start"
	}
	if r.Source != "" {
		var valid bool
		err = tx.QueryRow(ctx, salaryScope+`SELECT EXISTS(SELECT 1 FROM open_tasks WHERE link=$4 AND source=$5 AND day<=$6::text::date)`, s.tenant, s.org, s.actor, v.link, r.Source, r.Day).Scan(&valid)
		if err != nil {
			return c.Output{}, err
		}
		if !valid {
			return c.Output{}, c.Problem("conflict")
		}
	}
	kind := "initial"
	if v.previous != 0 {
		kind = "adjust"
	}
	if r.Keep {
		if v.previous == 0 || r.PlanID != 0 || r.Standard != "" || r.Target != "" || len(r.Fixed) > 0 {
			return c.Output{}, c.Invalid("hrSalaryKeep", "keep", "")
		}
		kind = "keep"
		r.PlanID = v.plan
		r.salaryValues = v.before.salaryValues
	}
	plan, err := applicablePayPlan(ctx, tx, s, v.payer, r.PlanID, r.Day, v.payType, v.assignment)
	if err != nil {
		return c.Output{}, err
	}
	values, err := normalizeSalary(plan, r.salaryValues)
	if err != nil {
		return c.Output{}, err
	}
	data := salarySnapshot{salaryValues: values, DepartmentID: integer(v.assignment, "departmentId"), JobID: integer(v.assignment, "jobId"),
		Job: str(v.assignment, "job"), PreviousID: v.previous, Reason: strings.TrimSpace(r.Reason)}
	if v.previous != 0 && plan.Basis == v.basis {
		standard, _ := payCents(values.Standard)
		before, ok := payCents(v.before.Standard)
		if !ok {
			return c.Output{}, c.Problem("conflict")
		}
		data.Delta = payAmount(standard - before)
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_salary_changes
 (tenant_id,organization_id,payer_id,employee_id,assignment_id,plan_id,pay_type_id,effective_date,source_key,kind,snapshot,stage,created_by)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8::text::date,$9,$10,$11,'pending',$12) ON CONFLICT DO NOTHING RETURNING id`,
		s.tenant, s.org, v.payer, v.employee, v.link, plan.ID, v.payTypeID, r.Day, r.Source, kind, data, s.actor).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return payChange(id, 1, salaryEntity, "hr.salary.requested"), nil
}

func (p Plugin) reviewSalary(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.decideSalary(ctx, tx, in, salaryReviewName)
}
func (p Plugin) applySalary(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.decideSalary(ctx, tx, in, salaryApplyName)
}
func (p Plugin) decideSalary(ctx context.Context, tx pgx.Tx, in c.Input, action string) (c.Output, error) {
	s, err := p.salaryAccess(ctx, tx, action)
	if err != nil {
		return c.Output{}, err
	}
	var id, payer, author, planID, payTypeID int64
	var link, day, stage string
	var data salarySnapshot
	err = tx.QueryRow(ctx, `SELECT v.id,v.assignment_id::text,v.payer_id,v.created_by,v.effective_date::text,v.stage,v.plan_id,v.pay_type_id,v.snapshot
 FROM hr_salary_changes v JOIN hr_employees e ON e.tenant_id=v.tenant_id AND e.id=v.employee_id AND e.organization_id=v.organization_id
 WHERE v.tenant_id=$1 AND v.organization_id=$2 AND v.payer_id IN (`+payerAccessSQL+`)
 AND e.account_id IS DISTINCT FROM $3 AND v.id::text=$4 AND v.revision=$5 FOR UPDATE OF e,v`, s.tenant, s.org, s.actor, str(in, "id"), integer(in, "revision")).Scan(
		&id, &link, &payer, &author, &day, &stage, &planID, &payTypeID, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	if err = payerAllowed(ctx, tx, s, payer); err != nil {
		return c.Output{}, err
	}
	var revision int64
	event := "hr.salary.reviewed"
	if action == salaryReviewName {
		if s.actor == author {
			return c.Output{}, c.Problem("forbidden")
		}
		next := "rejected"
		if in["approve"] == true {
			next = "approved"
		}
		if stage != "pending" && !(stage == "approved" && next == "rejected") {
			return c.Output{}, c.Problem("conflict")
		}
		err = tx.QueryRow(ctx, `UPDATE hr_salary_changes v SET stage=$3,revision=revision+1,reviewed_by=$4,reviewed_at=now(),review_note=$5,
 prior_review=CASE WHEN stage='approved' THEN jsonb_build_object(
 'name',(SELECT full_name FROM account_profile_directory WHERE tenant_id=v.tenant_id AND id=v.reviewed_by),
 'at',v.reviewed_at,'note',v.review_note) END
 WHERE tenant_id=$1 AND id=$2 RETURNING revision`, s.tenant, id, next, s.actor, str(in, "note")).Scan(&revision)
	} else {
		if stage != "approved" {
			return c.Output{}, c.Problem("conflict")
		}
		today, errDate := p.todayWith(ctx, tx, s.tenant)
		if errDate != nil {
			return c.Output{}, errDate
		}
		if day > today {
			return c.Output{}, c.Invalid("hrPayPlanFuture", "id", "")
		}
		current, errRead := salaryAt(ctx, tx, s, link, day)
		if errRead != nil {
			return c.Output{}, errRead
		}
		if current.previous != data.PreviousID || current.payTypeID != payTypeID || integer(current.assignment, "departmentId") != data.DepartmentID ||
			integer(current.assignment, "jobId") != data.JobID || str(current.assignment, "job") != data.Job {
			return c.Output{}, c.Invalid("hrSalaryStale", "id", "")
		}
		if _, err = applicablePayPlan(ctx, tx, s, payer, planID, day, current.payType, current.assignment); err != nil {
			return c.Output{}, err
		}
		event = "hr.salary.applied"
		err = tx.QueryRow(ctx, `UPDATE hr_salary_changes SET stage='effective',revision=revision+1,applied_by=$3,applied_at=now()
 WHERE tenant_id=$1 AND id=$2 RETURNING revision`, s.tenant, id, s.actor).Scan(&revision)
	}
	if err != nil {
		return c.Output{}, err
	}
	return payChange(id, revision, salaryEntity, event), nil
}
