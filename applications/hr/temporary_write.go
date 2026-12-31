package hr

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func numberOccupied(err error) bool {
	var e *pgconn.PgError
	return errors.As(err, &e) && e.Code == "23505" && (e.ConstraintName == "hr_person_number" || e.ConstraintName == "hr_temporary_number")
}

func temporaryDates(start, end string) error {
	if err := parseDay(start, "startDate"); err != nil {
		return err
	}
	if end != "" {
		if err := parseDay(end, "endDate"); err != nil {
			return err
		}
		if end < start {
			return c.Invalid("hrDate", "endDate", "")
		}
	}
	return nil
}

func (p Plugin) temporaryReferences(ctx context.Context, tx pgx.Tx, s access, in c.Input, oldDept, oldJob int64) error {
	dept, job := integer(in, "departmentId"), integer(in, "jobId")
	if dept != 0 && dept != oldDept {
		dir := p.Core.Identity.WithReadQueries(dbgen.New(tx))
		if _, err := authorizeHR(ctx, dir, referenceName); err != nil {
			return err
		}
		refs, err := dir.ReferenceOptions(ctx, "departments", "", dept)
		if err != nil {
			return err
		}
		if len(refs) != 1 || refs[0].ID != dept {
			return c.Invalid("hrReference", "departmentId", "")
		}
		var id int64
		err = tx.QueryRow(ctx, `SELECT id FROM identity_departments WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND status='active' FOR SHARE`, s.tenant, s.org, dept).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Invalid("hrReference", "departmentId", "")
		}
		if err != nil {
			return err
		}
	}
	if job != 0 && job != oldJob {
		if _, err := authorizeHR(ctx, p.Core.Identity.WithReadQueries(dbgen.New(tx)), catalogName("job", "options")); err != nil {
			return err
		}
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM hr_catalog_entries WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND active AND kind='job' FOR SHARE`, s.tenant, s.org, job).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Invalid("hrCatalogSelection", "jobId", "")
		}
		return err
	}
	return nil
}

func temporaryReceipt(row pgx.Row, event string) (c.Output, error) {
	var id, rev int64
	if err := row.Scan(&id, &rev); err != nil {
		if numberOccupied(err) {
			return c.Output{}, c.Invalid("hrDuplicateEmployee", "employeeNo", "")
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, c.Problem("conflict")
		}
		return c.Output{}, err
	}
	key := strconv.FormatInt(id, 10)
	data := object{"id": key, "revision": rev}
	return c.Output{Data: data, Events: []c.Event{{Type: event, AggregateType: temporaryWorker, AggregateID: key, Payload: data}}}, nil
}

func (p Plugin) createTemporary(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := authorizeHR(ctx, p.Core.Identity.WithReadQueries(dbgen.New(tx)), temporaryCreate)
	if err != nil {
		return c.Output{}, err
	}
	no, start, end := str(in, "employeeNo"), str(in, "startDate"), str(in, "endDate")
	if no == "" {
		return c.Output{}, c.Invalid("required", "employeeNo", "")
	}
	if err = required(in["profile"].(object), []string{"name"}); err != nil {
		return c.Output{}, err
	}
	if err = temporaryDates(start, end); err != nil {
		return c.Output{}, err
	}
	err = tx.QueryRow(ctx, `SELECT id FROM identity_organizations WHERE tenant_id=$1 AND status='active' AND ($2::bigint=0 OR id=$2)`, s.tenant, s.org).Scan(&s.org)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if err = p.temporaryReferences(ctx, tx, s, in, 0, 0); err != nil {
		return c.Output{}, err
	}
	return temporaryReceipt(tx.QueryRow(ctx, `INSERT INTO hr_temporary_workers
 (tenant_id,organization_id,owner_id,employee_no,start_date,end_date,department_id,job_id,profile)
 VALUES ($1,$2,$3,$4,$5::text::date,nullif($6::text,'')::date,nullif($7::bigint,0),nullif($8::bigint,0),$9) RETURNING id,revision`,
		s.tenant, s.org, s.actor, no, start, end, in["departmentId"], in["jobId"], in["profile"]), "hr.temporaryWorker.created")
}

func (p Plugin) updateTemporary(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.modifyTemporary(ctx, tx, in, temporaryUpdate)
}
func (p Plugin) endTemporary(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.modifyTemporary(ctx, tx, in, temporaryEnd)
}

func (p Plugin) modifyTemporary(ctx context.Context, tx pgx.Tx, in c.Input, op string) (c.Output, error) {
	s, err := authorizeHR(ctx, p.Core.Identity.WithReadQueries(dbgen.New(tx)), op)
	if err != nil {
		return c.Output{}, err
	}
	var start, oldEnd string
	var dept, job, id, rev, owner int64
	err = tx.QueryRow(ctx, `SELECT id,revision,start_date::text,organization_id,coalesce(department_id,0),coalesce(job_id,0),owner_id,coalesce(end_date::text,'')
 FROM hr_temporary_workers e WHERE `+staffScope+` AND e.id::text=$5 FOR UPDATE`, s.tenant, s.all, s.actor, s.org, str(in, "id")).Scan(&id, &rev, &start, &s.org, &dept, &job, &owner, &oldEnd)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if rev != integer(in, "revision") {
		return c.Output{}, c.Problem("conflict")
	}
	end := str(in, "endDate")
	if op == temporaryUpdate {
		start = str(in, "startDate")
		// Changing an existing end date has the same effect as recording a
		// departure, including when the editor clears a scheduled date.
		if end != oldEnd {
			endScope, err := authorizeHR(ctx, p.Core.Identity.WithReadQueries(dbgen.New(tx)), temporaryEnd)
			if err != nil {
				return c.Output{}, err
			}
			if (!endScope.all && endScope.actor != owner) || (endScope.org != 0 && endScope.org != s.org) {
				return c.Output{}, c.Problem("forbidden")
			}
		}
	}
	if err = temporaryDates(start, end); err != nil {
		return c.Output{}, err
	}
	const update = `UPDATE hr_temporary_workers e SET revision=revision+1,updated_at=now(),end_date=nullif($7::text,'')::date`
	const where = ` WHERE ` + staffScope + ` AND e.id=$5 AND revision=$6 RETURNING id,revision`
	args := []any{s.tenant, s.all, s.actor, s.org, id, rev, end}
	if op == temporaryEnd {
		return temporaryReceipt(tx.QueryRow(ctx, update+where, args...), "hr.temporaryWorker.ended")
	}
	if err = required(in["profile"].(object), []string{"name"}); err != nil {
		return c.Output{}, err
	}
	if err = p.temporaryReferences(ctx, tx, s, in, dept, job); err != nil {
		return c.Output{}, err
	}
	args = append(args, start, in["departmentId"], in["jobId"], in["profile"])
	return temporaryReceipt(tx.QueryRow(ctx, update+`,start_date=$8::text::date,department_id=nullif($9::bigint,0),job_id=nullif($10::bigint,0),profile=$11`+where, args...), "hr.temporaryWorker.updated")
}
