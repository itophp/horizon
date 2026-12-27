package hr

import (
	"context"
	"fmt"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// These resources describe the whole organization. Never present totals
// calculated from the operator's own HR cases as organization-wide totals.
func (p Plugin) orgAccess(ctx context.Context, action string) (access, error) {
	return p.orgAccessWith(ctx, p.Core.Pool, action)
}

func (p Plugin) orgAccessWith(ctx context.Context, db dbgen.DBTX, action string) (access, error) {
	s, err := p.authorize(ctx, action)
	if err != nil {
		return access{}, err
	}
	if !s.all {
		return access{}, c.Problem("forbidden")
	}
	err = db.QueryRow(ctx, `SELECT id FROM identity_organizations
 WHERE tenant_id=$1 AND status='active' AND ($2::bigint=0 OR id=$2)`, s.tenant, s.org).Scan(&s.org)
	return s, readError(err)
}

func (p Plugin) monthWindow(ctx context.Context, s access, in c.Input) (month, start, cutoff, currentMonth string, err error) {
	today, err := p.today(ctx, s.tenant)
	if err != nil {
		return "", "", "", "", err
	}
	month = str(in, "month")
	if month == "" {
		month = today[:7]
	}
	first, err := time.Parse("2006-01", month)
	if err != nil || first.Year() == 0 {
		return "", "", "", "", c.Invalid("hrMonth", "month", "")
	}
	last := first.AddDate(0, 1, -1).Format(time.DateOnly)
	return month, first.Format(time.DateOnly), min(today, last), today[:7], nil
}

// Parameters are tenant, organization and the inclusive cut-off day.
// Transfers are confirmed against the prior assignment revision. At equal
// or backdated effective dates the last confirmed eligible revision wins.
// The first transfer's before-image also covers imported employees.
const workforceCTE = `workforce AS (
 SELECT e.id,e.tenant_id,e.organization_id,e.actual_date,
   coalesce(current_move.proposed_assignment,initial_move.previous_assignment,e.assignment) AS assignment
 FROM hr_employees e
 LEFT JOIN LATERAL (
   SELECT x.proposed_assignment FROM hr_changes x
   WHERE x.tenant_id=e.tenant_id AND x.employee_id=e.id AND x.stage='applied'
    AND x.kind='transfer' AND x.effective_date<=$3::text::date
   ORDER BY x.employee_revision DESC LIMIT 1
 ) current_move ON true
 LEFT JOIN LATERAL (
   SELECT x.previous_assignment FROM hr_changes x
   WHERE x.tenant_id=e.tenant_id AND x.employee_id=e.id AND x.stage='applied' AND x.kind='transfer'
   ORDER BY x.employee_revision LIMIT 1
 ) initial_move ON current_move.proposed_assignment IS NULL
 WHERE e.tenant_id=$1 AND e.organization_id=$2 AND e.actual_date<=$3::text::date
 AND NOT EXISTS (SELECT 1 FROM hr_changes x WHERE x.tenant_id=e.tenant_id
   AND x.employee_id=e.id AND x.kind='departure' AND x.stage='applied' AND x.effective_date<=$3::text::date)
)`

// Only constant SQL expressions from the report and capacity queries are
// supplied here. A stable reference always wins, including disabled entries.
// Legacy names participate only when exactly one entry matches.
func matchCatalog(source, kind string) string {
	return fmt.Sprintf(`(CASE WHEN %[1]s->>'%[2]sId' IS NOT NULL THEN (%[1]s->>'%[2]sId')::bigint
 ELSE (SELECT min(ref.id) FROM hr_catalog_entries ref WHERE ref.tenant_id=$1 AND ref.organization_id=$2
  AND ref.kind='%[2]s' AND ref.name=btrim(%[1]s->>'%[2]s') HAVING count(*)=1) END)`, source, kind)
}
