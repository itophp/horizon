package hr

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Assignments and plans share one snapshot. Outstanding approvals are a
// separate pipeline through the selected month, never part of occupancy.
// The linked predicate normally uses $2=all, $3=actor, $4=organization.
var capacityQuery = `WITH ` + workforceCTE + `,
 plans AS (
 SELECT DISTINCT ON (department_id,job_id) department_id,job_id,id,headcount,effective_month
 FROM hr_capacity_adjustments WHERE tenant_id=$1 AND organization_id=$2 AND effective_month<=$4::text::date
 ORDER BY department_id,job_id,effective_month DESC,id DESC
 ), pending_moves AS (
 SELECT x.previous_assignment,x.proposed_assignment
 FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id` +
	changeApprovalJoin + ` WHERE e.tenant_id=$1 AND e.organization_id=$2 AND e.status<>'departed'
 AND x.kind='transfer' AND x.stage='submitted' AND x.employee_revision=e.assignment_revision
 AND x.effective_date<$4::text::date+interval '1 month' AND ` + readyApproval + `
 ), assignments AS (
 SELECT assignment,'current' AS source FROM workforce
 UNION ALL
 SELECT h.profile,'arrival' ` + strings.NewReplacer("$2", "$5", "$3", "$6", "$4", "$2").Replace(linked) + `
 AND h.stage='submitted' AND ` + readyApproval + `
 AND coalesce(h.appointments->-1->>'arrivalDate',h.profile->>'plannedDate')<=to_char($4::text::date+interval '1 month - 1 day','YYYY-MM-DD')
 UNION ALL SELECT proposed_assignment,'incoming' FROM pending_moves
 UNION ALL SELECT previous_assignment,'outgoing' FROM pending_moves
 ), matched AS (
 SELECT (a.assignment->>'departmentId')::bigint AS department_id,` + matchCatalog("a.assignment", "job") + ` AS job_id,
 btrim(a.assignment->>'job') AS label,a.source FROM assignments a
 ), totals AS (
 SELECT department_id,job_id,CASE WHEN job_id IS NULL THEN label END AS unmatched,
 count(*) FILTER(WHERE source='current') AS occupied,count(*) FILTER(WHERE source='arrival') AS arrivals,
 count(*) FILTER(WHERE source='incoming') AS incoming,count(*) FILTER(WHERE source='outgoing') AS outgoing
 FROM matched GROUP BY 1,2,3
 ), compared AS (
 SELECT department_id,job_id,p.id AS "baseId",to_char(p.effective_month,'YYYY-MM') AS since,p.headcount,
 coalesce(t.occupied,0) AS occupied,coalesce(t.arrivals,0) AS arrivals,
 coalesce(t.incoming,0) AS incoming,coalesce(t.outgoing,0) AS outgoing,t.unmatched
 FROM plans p FULL JOIN totals t USING(department_id,job_id)
 ), labeled AS (
 SELECT x.department_id AS "departmentId",x.job_id AS "jobId",x."baseId",x.since,x.headcount,x.occupied,x.arrivals,x.incoming,x.outgoing,
 d.name||' · '||d.code AS department,coalesce(j.name||' · '||j.code,x.unmatched) AS job,
 CASE WHEN x.headcount IS NOT NULL THEN greatest(x.headcount-x.occupied,0) END AS vacancies,
 CASE WHEN x.headcount IS NOT NULL THEN greatest(x.occupied-x.headcount,0) END AS excess,
 CASE WHEN j.id IS NULL OR d.id IS NULL THEN 'unmatched' WHEN x.headcount IS NULL THEN 'unplanned'
      WHEN x.occupied<x.headcount THEN 'vacant' WHEN x.occupied>x.headcount THEN 'over' ELSE 'full' END AS status
 FROM compared x
 LEFT JOIN identity_departments d ON d.tenant_id=$1 AND d.organization_id=$2 AND d.id=x.department_id
 LEFT JOIN hr_catalog_entries j ON j.tenant_id=$1 AND j.organization_id=$2 AND j.kind='job' AND j.id=x.job_id
 ), ordered AS (
 SELECT row_number() OVER(ORDER BY department,job,"departmentId","jobId") AS id,* FROM labeled
 ), history AS (
 SELECT a.id,a.headcount,a.created_at AS "createdAt",d.name||' · '||d.code AS department,j.name||' · '||j.code AS job,
 coalesce(person.full_name,'') AS author
 FROM hr_capacity_adjustments a
 JOIN identity_departments d ON d.tenant_id=a.tenant_id AND d.organization_id=a.organization_id AND d.id=a.department_id
 JOIN hr_catalog_entries j ON j.tenant_id=a.tenant_id AND j.organization_id=a.organization_id AND j.id=a.job_id
 LEFT JOIN account_profile_directory person ON person.tenant_id=a.tenant_id AND person.id=a.created_by
 WHERE a.tenant_id=$1 AND a.organization_id=$2 AND a.effective_month=$4::text::date
 )
 SELECT coalesce(jsonb_agg(jsonb_strip_nulls(to_jsonb(o)) ORDER BY o.id),'[]'),
 coalesce(sum(headcount),0),coalesce(sum(occupied),0),coalesce(sum(vacancies),0),coalesce(sum(excess),0),
 coalesce(sum(occupied) FILTER(WHERE status='unplanned'),0),coalesce(sum(occupied) FILTER(WHERE status='unmatched'),0),
 (SELECT coalesce(jsonb_agg(to_jsonb(h) ORDER BY h.id DESC),'[]') FROM history h)
 FROM ordered o`

func (p Plugin) listCapacity(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.orgAccess(ctx, capacityListName)
	if err != nil {
		return c.Output{}, err
	}
	month, start, cutoff, _, err := p.monthWindow(ctx, s, in)
	if err != nil {
		return c.Output{}, err
	}
	var items, history []object
	var headcount, occupied, vacancies, excess, unplanned, unmatched int64
	err = p.Core.Pool.QueryRow(ctx, capacityQuery, s.tenant, s.org, cutoff, start, s.all, s.actor).Scan(
		&items, &headcount, &occupied, &vacancies, &excess, &unplanned, &unmatched, &history)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{
		"month": month, "cutoff": cutoff, "items": items, "history": history, "headcount": headcount, "occupied": occupied,
		"vacancies": vacancies, "excess": excess, "unplanned": unplanned, "unmatched": unmatched,
	}}, nil
}

func (p Plugin) adjustCapacity(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.orgAccessWith(ctx, tx, capacityAdjustName)
	if err != nil {
		return c.Output{}, err
	}
	if _, err = p.authorize(ctx, catalogName("job", "options")); err != nil {
		return c.Output{}, err
	}
	if _, err = p.authorize(ctx, referenceName); err != nil {
		return c.Output{}, err
	}
	month, err := time.Parse("2006-01", str(in, "month"))
	if err != nil || month.Year() == 0 {
		return c.Output{}, c.Invalid("hrMonth", "month", "")
	}
	department, job := integer(in, "departmentId"), integer(in, "jobId")
	options, err := p.Core.Identity.WithReadQueries(dbgen.New(tx)).ReferenceOptions(ctx, "departments", "", department)
	if err != nil {
		return c.Output{}, err
	}
	if len(options) != 1 || options[0].ID != department {
		return c.Output{}, c.Invalid("hrReference", "departmentId", "")
	}
	// Serialize even the first adjustment for this job. After obtaining the
	// lock, a new statement observes any competing writer's committed version.
	var locked int64
	err = tx.QueryRow(ctx, `SELECT j.id FROM hr_catalog_entries j JOIN identity_departments d
 ON d.tenant_id=j.tenant_id AND d.organization_id=j.organization_id AND d.id=$3 AND d.status='active'
 WHERE j.tenant_id=$1 AND j.organization_id=$2 AND j.id=$4 AND j.kind='job' AND j.active
 FOR UPDATE OF j FOR SHARE OF d`, s.tenant, s.org, department, job).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Invalid("hrReference", "jobId", "")
	}
	if err != nil {
		return c.Output{}, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_capacity_adjustments
 (tenant_id,organization_id,department_id,job_id,effective_month,headcount,created_by)
 SELECT $1,$2,$3,$4,$5::text::date,$6,$7 WHERE coalesce((
   SELECT id FROM hr_capacity_adjustments WHERE tenant_id=$1 AND organization_id=$2 AND department_id=$3
   AND job_id=$4 AND effective_month<=$5::text::date ORDER BY effective_month DESC,id DESC LIMIT 1),0)=$8 RETURNING id`,
		s.tenant, s.org, department, job, month.Format(time.DateOnly), integer(in, "headcount"), s.actor, integer(in, "baseId")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"id": id}, Events: []c.Event{{Type: "hr.capacity.adjusted", AggregateType: capacityEntity, AggregateID: strconv.FormatInt(id, 10), Payload: object{"id": id}}}}, nil
}
