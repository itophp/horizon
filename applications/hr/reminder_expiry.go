package hr

import (
	"context"
	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func (p Plugin) expiryDate(ctx context.Context, db dbgen.DBTX, staff staffRecord) (string, error) {
	var date string
	err := db.QueryRow(ctx, `SELECT coalesce(e.id_expiry::text,btrim(h.profile->>'idExpiry'),'')
 FROM hr_employees e LEFT JOIN hr_onboardings h ON h.tenant_id=e.tenant_id AND h.id=e.onboarding_id
 WHERE `+staffScope+` AND e.id=$5 AND e.revision=$6`, staff.tenant, staff.all, staff.actor, staff.org, staff.id, staff.revision).Scan(&date)
	return date, readError(err)
}

func (p Plugin) getExpiry(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.staff(ctx, p.Core.Pool, reminderGetExpiryName, in, false)
	if err != nil {
		return c.Output{}, err
	}
	date, err := p.expiryDate(ctx, p.Core.Pool, r)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"id": str(in, "id"), "revision": r.revision, "idExpiry": date}}, nil
}

func (p Plugin) setExpiry(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.staff(ctx, tx, reminderSetExpiryName, in, true)
	if err != nil {
		return c.Output{}, err
	}
	date, err := p.expiryDate(ctx, tx, r)
	if err != nil {
		return c.Output{}, err
	}
	if date != "" {
		return c.Output{}, c.Problem("conflict")
	}
	var rev int64
	err = tx.QueryRow(ctx, `UPDATE hr_employees e SET id_expiry=$7::text::date,revision=revision+1
 WHERE `+staffScope+` AND e.id=$5 AND e.revision=$6 AND e.id_expiry IS NULL RETURNING revision`,
		r.tenant, r.all, r.actor, r.org, r.id, r.revision, str(in, "idExpiry")).Scan(&rev)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return employeeEvent(r.id, rev, "hr.employee.expiryAdded"), nil
}
