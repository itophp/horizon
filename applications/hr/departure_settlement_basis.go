package hr

import (
	"context"
	"slices"
	"time"

	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Each segment begins at a payer or wage change. Only a salary that was
// effective inside its own payroll assignment may supply a rate.
type settlementRate struct {
	PayerID, AssignmentID, SalaryID             int64
	Payer, Day, Basis, Standard, Plan, Rounding string
}

type settlementSource struct {
	Rates   []settlementRate
	Account int64
	Stamp   string
}

func (r staffChange) settlementCutoff() string {
	day, _ := time.Parse(time.DateOnly, r.effectiveDate)
	return day.AddDate(0, 0, -1).Format(time.DateOnly)
}

func settlementSourceFor(ctx context.Context, db dbgen.DBTX, r staffChange, form settlementForm) (settlementSource, error) {
	var src settlementSource
	end := form.Cutoff
	if end == "" {
		end = r.settlementCutoff()
	}
	start := form.Start
	if start == "" {
		start = end
	}
	var actual string
	var types []int64
	err := db.QueryRow(ctx, `SELECT coalesce(e.account_id,0),coalesce(e.actual_date::text,''),
        ARRAY(SELECT id FROM hr_pay_types t WHERE t.tenant_id=e.tenant_id AND t.organization_id=e.organization_id AND t.employee_id=e.id
            AND t.effective_date<=$6::text::date ORDER BY id)
        FROM hr_employees e WHERE `+staffScope+` AND e.id=$5`, r.tenant, r.all, r.actor, r.org, r.employeeID, end).Scan(&src.Account, &actual, &types)
	if err != nil {
		return src, readError(err)
	}

	rows, err := db.Query(ctx, `WITH links AS (
        SELECT a.id,a.payer_id,a.effective_date,lead(a.effective_date) OVER(ORDER BY a.effective_date) AS next_day
        FROM hr_payer_assignments a WHERE a.tenant_id=$1 AND a.organization_id=$2 AND a.employee_id=$3
    ), ranges AS (
        SELECT l.id,l.payer_id,greatest(l.effective_date,$4::text::date) AS first_day,least(l.next_day-1,$5::text::date) AS last_day
        FROM links l WHERE l.effective_date<=$5::text::date AND (l.next_day IS NULL OR l.next_day>$4::text::date)
    ), segments AS (
        SELECT id,payer_id,first_day FROM ranges
        UNION
        SELECT a.id,a.payer_id,v.effective_date FROM ranges a JOIN hr_salary_changes v
          ON v.tenant_id=$1 AND v.organization_id=$2 AND v.employee_id=$3 AND v.assignment_id=a.id
          AND v.stage='effective' AND v.effective_date>a.first_day AND v.effective_date<=a.last_day
    )
    SELECT a.payer_id,a.id,coalesce(v.id,0),p.name,a.first_day::text,coalesce(plan.basis,''),coalesce(v.snapshot->>'standard',''),
        coalesce(plan.name||' · '||plan.code||' v'||plan.version,''),coalesce(plan.rounding,'')
    FROM segments a JOIN hr_payers p ON p.tenant_id=$1 AND p.organization_id=$2 AND p.id=a.payer_id
    LEFT JOIN LATERAL (SELECT id,snapshot,plan_id FROM hr_salary_changes v WHERE v.tenant_id=$1 AND v.organization_id=$2
        AND v.employee_id=$3 AND v.assignment_id=a.id AND v.stage='effective' AND v.effective_date<=a.first_day
        ORDER BY v.effective_date DESC,v.id DESC LIMIT 1) v ON true
    LEFT JOIN hr_pay_plans plan ON plan.tenant_id=$1 AND plan.organization_id=$2 AND plan.id=v.plan_id
    ORDER BY a.first_day`, r.tenant, r.organization, r.employeeID, start, end)
	if err != nil {
		return src, err
	}
	for rows.Next() {
		var rate settlementRate
		if err = rows.Scan(&rate.PayerID, &rate.AssignmentID, &rate.SalaryID, &rate.Payer, &rate.Day, &rate.Basis, &rate.Standard, &rate.Plan, &rate.Rounding); err != nil {
			rows.Close()
			return src, err
		}
		src.Rates = append(src.Rates, rate)
	}
	if err = rows.Err(); err != nil {
		return src, err
	}
	evidence, err := port.SettlementBasis(ctx, db, r.tenant, r.organization, r.employeeID, src.Account, start, end)
	if err != nil {
		return src, err
	}
	src.Stamp = c.Digest(c.Input{"change": r.id, "date": r.effectiveDate, "instance": r.instance, "assignment": r.employeeRevision,
		"actual": actual, "start": start, "cutoff": end, "account": src.Account, "rates": src.Rates, "payTypes": types, "attendance": evidence})
	return src, nil
}

// Payment receipts and historical notes survive amendments. Keep their
// original payer scope even when the revised period no longer covers it.
func (s *departureSettlement) authorizeRates(ctx context.Context, db dbgen.DBTX) error {
	if s.source.Account == s.actor {
		return c.Problem("forbidden")
	}
	scope := s.access
	scope.org = s.organization
	for _, v := range s.source.Rates {
		if !slices.Contains(s.sheet.PayerIDs, v.PayerID) {
			s.sheet.PayerIDs = append(s.sheet.PayerIDs, v.PayerID)
		}
	}
	for _, id := range s.sheet.PayerIDs {
		if err := payerAllowed(ctx, db, scope, id); err != nil {
			return err
		}
	}
	return nil
}

// This aggregate-only projection is also used by HR operators who have no
// permission to view payroll. It must never include amounts or notes.
func departureSettlementStage(ctx context.Context, db dbgen.DBTX, r staffChange) (string, error) {
	if r.kind != "departure" || r.status() != "ready" && r.stage != "applied" {
		return "", nil
	}
	var stage, stamp string
	var form settlementForm
	err := db.QueryRow(ctx, `SELECT coalesce(ds.stage,''),coalesce(ds.basis,''),
        coalesce(ds.sheet#>>'{form,start}',''),coalesce(ds.sheet#>>'{form,cutoff}','')
        FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id
        LEFT JOIN hr_departure_settlements ds ON ds.tenant_id=x.tenant_id AND ds.change_id=x.id
        WHERE `+staffScope+` AND x.id=$5 AND x.kind='departure'`, r.tenant, r.all, r.actor, r.org, r.id).Scan(&stage, &stamp, &form.Start, &form.Cutoff)
	if err != nil {
		return "", readError(err)
	}
	if r.stage == "applied" {
		return stage, nil
	}
	if stage == "" {
		return "draft", nil
	}
	if stage == "approved" || stage == "pending" {
		src, err := settlementSourceFor(ctx, db, r, form)
		if err != nil {
			return "", err
		}
		if src.Stamp != stamp {
			return "stale", nil
		}
	}
	return stage, nil
}

func requireDepartureSettlement(ctx context.Context, tx dbgen.DBTX, r staffChange) error {
	stage, err := departureSettlementStage(ctx, tx, r)
	if err != nil {
		return err
	}
	if stage == "stale" {
		return c.Invalid("hrSettlementBasis", "id", "")
	}
	if stage != "approved" {
		return c.Invalid("hrSettlementRequired", "id", "")
	}
	return nil
}
