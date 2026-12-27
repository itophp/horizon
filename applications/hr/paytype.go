package hr

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// A job rename or a new department, grade or supervisor does not start
// another posting. Never merge legacy free text with a matching job code.
const payJobChanged = `(x.previous_assignment->'jobId' IS DISTINCT FROM x.proposed_assignment->'jobId'
 OR (x.proposed_assignment->>'jobId' IS NULL AND
 btrim(x.previous_assignment->>'job') IS DISTINCT FROM btrim(x.proposed_assignment->>'job')))`

// A later entry for a given date supersedes the original version, without
// changing any subsequent effective date or spilling into a later posting.
const payPostings = `WITH ` + workforceCTE + `, postings AS (
 SELECT w.*,coalesce(m.employee_revision,0) AS posting,coalesce(m.effective_date,w.actual_date) AS since,
 (w.assignment->>'jobId')::bigint AS job_id
 FROM workforce w LEFT JOIN LATERAL (
  SELECT x.employee_revision,x.effective_date FROM hr_changes x
  WHERE x.tenant_id=w.tenant_id AND x.employee_id=w.id AND x.kind='transfer' AND x.stage='applied'
  AND x.effective_date<=$3::text::date AND ` + payJobChanged + `
  ORDER BY x.employee_revision DESC LIMIT 1
 ) m ON true
), payroll AS (
 SELECT w.*,p.id AS version_id,p.pay_type,p.source,p.prior_id,p.effective_date
 FROM postings w LEFT JOIN LATERAL (
  SELECT p.* FROM hr_pay_types p WHERE p.tenant_id=w.tenant_id AND p.organization_id=w.organization_id
  AND p.employee_id=w.id AND p.posting_revision=w.posting AND p.effective_date<=$3::text::date
  ORDER BY p.effective_date DESC,p.id DESC LIMIT 1
 ) p ON true
) `

type payBasis struct {
	employee, posting, job, version, prior, defaultID int64
	day, source, value, previous, jobDefault          string
}

func (b *payBasis) jobBasis(ctx context.Context, db dbgen.DBTX, s access, lock bool) error {
	if b.job == 0 {
		return nil
	}
	if lock {
		var job int64
		if err := db.QueryRow(ctx, `SELECT id FROM hr_catalog_entries WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND kind='job' FOR SHARE`, s.tenant, s.org, b.job).Scan(&job); err != nil {
			return readError(err)
		}
	}
	err := db.QueryRow(ctx, `SELECT id,pay_type FROM hr_job_pay_types WHERE tenant_id=$1 AND organization_id=$2
 AND job_id=$3 AND effective_date<=$4::text::date ORDER BY effective_date DESC,id DESC LIMIT 1`, s.tenant, s.org, b.job, b.day).Scan(&b.defaultID, &b.jobDefault)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func (b payBasis) save(ctx context.Context, tx pgx.Tx, s access) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO hr_pay_types(tenant_id,organization_id,employee_id,posting_revision,job_id,
 effective_date,pay_type,source,default_id,prior_id,created_by)
 VALUES($1,$2,$3,$4,nullif($5::bigint,0),$6::text::date,$7,$8,nullif($9::bigint,0),nullif($10::bigint,0),$11)
 RETURNING id`, s.tenant, s.org, b.employee, b.posting, b.job, b.day, b.value, b.source, b.defaultID, b.prior, s.actor).Scan(&id)
	return id, err
}

// The caller owns the new employee or holds the employee lock. No employee
// number, wage or pay type is copied into the ordinary HR event or dossier.
func captureArrivalPayType(ctx context.Context, tx pgx.Tx, r record, employeeID int64, day string) error {
	s := r.access
	s.org = r.organization
	b := payBasis{employee: employeeID, job: integer(r.profile, "jobId"), day: day}
	if err := b.jobBasis(ctx, tx, s, true); err != nil || b.defaultID == 0 {
		return err
	}
	b.source, b.value = "default", b.jobDefault
	_, err := b.save(ctx, tx, s)
	return err
}

func payResult(id int64, entity, event string) c.Output {
	return c.Output{Data: object{"id": id}, Events: []c.Event{{Type: event, AggregateType: entity, AggregateID: strconv.FormatInt(id, 10), Payload: object{"id": id}}}}
}

func (p Plugin) listJobPayTypes(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, jobPayTypeListName)
	if err != nil {
		return c.Output{}, err
	}
	day, err := p.today(ctx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	var items []object
	err = p.Core.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('id',v.id,'jobId',j.id,
 'job',j.name||' · '||j.code,'effectiveDate',v.effective_date,'payType',v.pay_type,
 'createdAt',v.created_at,'author',coalesce(a.full_name,'')) ORDER BY v.effective_date DESC,v.id DESC),'[]')
 FROM hr_job_pay_types v
 JOIN hr_catalog_entries j ON j.tenant_id=v.tenant_id AND j.organization_id=v.organization_id AND j.id=v.job_id
 LEFT JOIN account_profile_directory a ON a.tenant_id=v.tenant_id AND a.id=v.created_by
 WHERE v.tenant_id=$1 AND v.organization_id=$2`, s.tenant, s.org).Scan(&items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"day": day, "items": items}}, nil
}

func (p Plugin) setJobPayType(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, jobPayTypeSetName)
	if err != nil {
		return c.Output{}, err
	}
	if _, err = p.orgAccessWith(ctx, tx, jobPayTypeListName); err != nil {
		return c.Output{}, err
	}
	if _, err = p.authorize(ctx, catalogName("job", "options")); err != nil {
		return c.Output{}, err
	}
	day, job := str(in, "effectiveDate"), integer(in, "jobId")
	if err = parseDay(day, "effectiveDate"); err != nil {
		return c.Output{}, err
	}
	var id int64
	err = tx.QueryRow(ctx, `SELECT id FROM hr_catalog_entries WHERE tenant_id=$1 AND organization_id=$2 AND id=$3
 AND kind='job' AND active FOR UPDATE`, s.tenant, s.org, job).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Invalid("hrReference", "jobId", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO hr_job_pay_types(tenant_id,organization_id,job_id,effective_date,pay_type,created_by)
 SELECT $1,$2,$3,$4::text::date,$5,$6 WHERE coalesce((SELECT id FROM hr_job_pay_types
 WHERE tenant_id=$1 AND organization_id=$2 AND job_id=$3 AND effective_date<=$4::text::date
 ORDER BY effective_date DESC,id DESC LIMIT 1),0)=$7 RETURNING id`,
		s.tenant, s.org, job, day, str(in, "payType"), s.actor, integer(in, "baseId")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return payResult(id, jobPayTypeEntity, "hr.payType.defaultSet"), nil
}
