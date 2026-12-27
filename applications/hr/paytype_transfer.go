package hr

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// The decision is pinned to a particular transfer, personal designation
// and target default. A new personal designation never inherits consent.
type payMove struct {
	payBasis
	change, jobLabel, choice string
	decision, actor          int64
}

func (m *payMove) basis(ctx context.Context, db dbgen.DBTX, s access, lock bool) error {
	err := db.QueryRow(ctx, payPostings+`SELECT
 CASE WHEN p.source='decision' THEN p.prior_id ELSE p.version_id END,coalesce(prev.pay_type,p.pay_type)
 FROM payroll p LEFT JOIN hr_pay_types prev ON prev.tenant_id=p.tenant_id AND prev.organization_id=p.organization_id
 AND prev.employee_id=p.id AND prev.id=p.prior_id AND p.source='decision'
 WHERE p.id=$4 AND p.source IN ('personal','retained','decision')`, s.tenant, s.org, m.day, m.employee).Scan(&m.prior, &m.previous)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err = m.jobBasis(ctx, db, s, lock); err != nil || m.prior == 0 {
		return err
	}
	var prior, defaultID int64
	err = db.QueryRow(ctx, `SELECT id,choice,prior_id,coalesce(default_id,0),created_by FROM hr_pay_type_decisions
 WHERE tenant_id=$1 AND organization_id=$2 AND employee_id=$3 AND change_id=$4 ORDER BY id DESC LIMIT 1`,
		s.tenant, s.org, m.employee, m.change).Scan(&m.decision, &m.choice, &prior, &defaultID, &m.actor)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if prior != m.prior || m.choice == "default" && defaultID != m.defaultID {
		m.choice = ""
	}
	return nil
}

// A proposal never changes an assignment. A missing or obsolete decision
// leaves pay pending from the transfer date, while the HR transfer stands.
func captureTransferPayType(ctx context.Context, tx pgx.Tx, r staffChange) error {
	job := integer(r.after, "jobId")
	if job == integer(r.before, "jobId") && (job != 0 || str(r.before, "job") == str(r.after, "job")) {
		return nil
	}
	s := r.access
	s.org = r.organization
	m := payMove{payBasis: payBasis{employee: r.employeeID, posting: r.employeeRevision, day: r.effectiveDate, job: job}, change: r.id}
	if err := m.basis(ctx, tx, s, true); err != nil {
		return err
	}
	if m.choice != "" {
		s.actor = m.actor
	}
	switch {
	case m.choice == "retain":
		m.source, m.value, m.defaultID = "retained", m.previous, 0
	case m.prior != 0 && m.choice == "":
		m.source, m.value, m.defaultID = "decision", "pending", 0
	case m.defaultID != 0:
		m.source, m.value, m.prior = "default", m.jobDefault, 0
	default:
		return nil
	}
	_, err := m.save(ctx, tx, s)
	return err
}

// Only include live proposals tied to the current assignment revision.
const payMovesSQL = `SELECT x.id,x.effective_date::text,coalesce((x.proposed_assignment->>'jobId')::bigint,0),x.proposed_assignment->>'job'
 FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id
 WHERE x.tenant_id=$1 AND e.organization_id=$2 AND x.employee_id=$3 AND x.kind='transfer'
 AND x.stage IN ('draft','preview','submitted') AND e.status<>'departed'
 AND x.employee_revision=e.assignment_revision AND ` + payJobChanged

func pendingPayMoves(ctx context.Context, db dbgen.DBTX, s access, employeeID int64) ([]object, error) {
	rows, err := db.Query(ctx, payMovesSQL+` ORDER BY x.effective_date,x.id`, s.tenant, s.org, employeeID)
	if err != nil {
		return nil, err
	}
	moves, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (payMove, error) {
		m := payMove{payBasis: payBasis{employee: employeeID}}
		err := row.Scan(&m.change, &m.day, &m.job, &m.jobLabel)
		return m, err
	})
	if err != nil {
		return nil, err
	}
	result := []object{}
	for _, m := range moves {
		if err = m.basis(ctx, db, s, false); err != nil {
			return nil, err
		}
		if m.prior == 0 {
			continue
		}
		result = append(result, object{"changeId": m.change, "effectiveDate": m.day, "job": m.jobLabel,
			"priorId": m.prior, "previousType": m.previous, "defaultId": m.defaultID, "jobDefault": m.jobDefault,
			"baseId": m.decision, "choice": m.choice})
	}
	return result, nil
}

func (p Plugin) decidePayType(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, employeeID, err := p.lockPayEmployee(ctx, tx, in, payTypeDecideName)
	if err != nil {
		return c.Output{}, err
	}
	m := payMove{payBasis: payBasis{employee: employeeID}, change: str(in, "changeId")}
	err = tx.QueryRow(ctx, payMovesSQL+` AND x.id=$4 FOR UPDATE OF x`, s.tenant, s.org, employeeID, m.change).Scan(&m.change, &m.day, &m.job, &m.jobLabel)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if err = m.basis(ctx, tx, s, true); err != nil {
		return c.Output{}, err
	}
	if m.prior == 0 || m.prior != integer(in, "priorId") || m.decision != integer(in, "baseId") || m.defaultID != integer(in, "defaultId") {
		return c.Output{}, c.Problem("conflict")
	}
	choice := str(in, "choice")
	if choice == "default" && m.defaultID == 0 {
		return c.Output{}, c.Invalid("hrPayTypeDefault", "choice", "")
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_pay_type_decisions(tenant_id,organization_id,employee_id,change_id,
 prior_id,job_id,default_id,choice,created_by) VALUES($1,$2,$3,$4,$5,nullif($6::bigint,0),nullif($7::bigint,0),$8,$9)
 RETURNING id`, s.tenant, s.org, employeeID, m.change, m.prior, m.job, m.defaultID, choice, s.actor).Scan(&id)
	if err != nil {
		return c.Output{}, err
	}
	return payResult(id, payTypeDecisionEntity, "hr.payType.decided"), nil
}
