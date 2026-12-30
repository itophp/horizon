package hr

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

const serviceBase = `jsonb_build_object(
	'id',r.id,'employeeId',e.id::text,'employeeNo',e.employee_no,'name',e.assignment->>'name',
	'job',COALESCE(e.assignment->>'job',''),'department',COALESCE(d.name,''),'revision',r.revision,
	'kind',r.kind,'status',r.status,'createdAt',r.created_at,'reviewedAt',r.reviewed_at)`
const serviceJoin = ` JOIN hr_service_requests r ON r.tenant_id=e.tenant_id AND r.employee_id=e.id `

func (p Plugin) serviceList(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, serviceListName)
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
	var items []object
	var total, pending int64
	err = p.Core.Pool.QueryRow(ctx, `WITH visible AS (
	 SELECT jsonb_strip_nulls((`+serviceBase+` - 'id') || jsonb_build_object('requestId',r.id)) row,r.status,r.created_at,r.id`+staffJoins+serviceJoin+` WHERE `+staffScope+`
	) SELECT count(*),count(*) FILTER(WHERE status='pending'),
	  COALESCE((SELECT jsonb_agg(t.row) FROM (SELECT row FROM visible ORDER BY (status='pending') DESC,created_at DESC,id LIMIT $5 OFFSET $6)t),'[]'::jsonb)
	  FROM visible`, s.tenant, s.all, s.actor, s.org, size, (page-1)*size).Scan(&total, &pending, &items)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items, "total": total, "pending": pending, "page": page, "pageSize": size}}, nil
}

// Only the submitter or a scoped HR detail reader may read request contents.
// The queue and the employee view never include HR's private departure record.
func serviceRows(ctx context.Context, db dbgen.DBTX, s access, requestID string, employeeID int64) ([]object, error) {
	scope := staffScope + " AND r.id=$5"
	args := []any{s.tenant, s.all, s.actor, s.org, requestID}
	if employeeID != 0 {
		scope = selfScope + " AND r.applicant_id=$2 AND e.id=$4"
		args = []any{s.tenant, s.actor, s.org, employeeID}
	}
	rows, err := db.Query(ctx, `SELECT jsonb_strip_nulls(`+serviceBase+` || r.details || r.decision ||
	      jsonb_build_object('stale',r.status='pending' AND (r.applicant_id IS DISTINCT FROM e.account_id OR e.status='departed' OR
	      (r.kind='profile' AND e.contact_revision<>r.contact_revision)),
          'changeStale',x.stage NOT IN ('applied','cancelled') AND x.employee_revision<>e.assignment_revision)),
	    COALESCE(x.stage,''),COALESCE(a.snapshot->>'submissionStatus',''),COALESCE(a.snapshot->>'syncStatus',''),
	    COALESCE(a.snapshot->'detail'->>'businessStatus','')`+staffJoins+serviceJoin+`
	    LEFT JOIN hr_changes x ON x.tenant_id=r.tenant_id AND x.employee_id=r.employee_id AND x.id=r.change_id `+
		changeApprovalJoin+" WHERE "+scope+" ORDER BY r.created_at DESC,r.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []object{}
	for rows.Next() {
		var item object
		var state record
		if err = rows.Scan(&item, &state.stage, &state.submission, &state.syncStatus, &state.business); err != nil {
			return nil, err
		}
		if state.stage != "" {
			item["changeStatus"] = state.status()
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (p Plugin) serviceDetail(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, serviceGetName)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := serviceRows(ctx, p.Core.Pool, s, str(in, "id"), 0)
	if err != nil {
		return c.Output{}, err
	}
	if len(rows) == 0 {
		return c.Output{}, c.Problem("not_found")
	}
	return c.Output{Data: object{"items": rows}}, nil
}

func (p Plugin) decideService(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, serviceDecideName)
	if err != nil {
		return c.Output{}, err
	}
	id := str(in, "id")
	var employeeID, staffRevision, revision int64
	var kind, status string
	var details object
	var stale bool
	err = tx.QueryRow(ctx, `SELECT e.id,e.revision,r.kind,r.status,r.revision,r.details,
	 (r.applicant_id IS DISTINCT FROM e.account_id OR e.status='departed' OR
	 (r.kind='profile' AND e.contact_revision<>r.contact_revision))
	 FROM hr_employees e`+serviceJoin+" WHERE "+staffScope+" AND r.id=$5 FOR UPDATE OF e,r",
		s.tenant, s.all, s.actor, s.org, id).Scan(&employeeID, &staffRevision, &kind, &status, &revision, &details, &stale)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if status != "pending" || revision != integer(in, "revision") {
		return c.Output{}, c.Problem("conflict")
	}
	decision := object{"note": str(in, "note")}
	var changeID string
	var related []c.Event
	status = "rejected"
	if str(in, "decision") == "approve" {
		if stale {
			return c.Output{}, c.Invalid("hrServiceStale", "id", "")
		}
		status = "approved"
		switch kind {
		case "profile":
			tag, err := tx.Exec(ctx, `UPDATE hr_employees e SET contact_profile=$6,contact_revision=contact_revision+1
			  WHERE `+staffScope+" AND e.id=$5", s.tenant, s.all, s.actor, s.org, employeeID, details["profile"])
			if err != nil {
				return c.Output{}, err
			}
			if tag.RowsAffected() != 1 {
				return c.Output{}, c.Problem("conflict")
			}
		case "certificate":
			text := str(in, "certificate")
			if text == "" {
				return c.Output{}, c.Invalid("required", "certificate", "")
			}
			decision["certificate"] = text
		case "departure":
			// This transition creates only a draft. HR must be authorized for both
			// actions and must still preview, submit and confirm the original flow.
			draft := c.Input{"id": strconv.FormatInt(employeeID, 10), "revision": staffRevision, "kind": "departure",
				"effectiveDate": details["effectiveDate"], "reason": details["reason"], "type": "主动离职"}
			if last, ok := details["lastWorkingDay"]; ok {
				draft["lastWorkingDay"] = last
			}
			staff, err := p.staff(ctx, tx, requestName, draft, true)
			if err != nil {
				return c.Output{}, err
			}
			change, err := p.insertChange(ctx, tx, staff, draft)
			if err != nil {
				return c.Output{}, err
			}
			related = change.Events
			changeID = str(change.Data.(object), "id")
			status = "forwarded"
		}
	}
	err = tx.QueryRow(ctx, `UPDATE hr_service_requests r SET status=$7,decision=$8,change_id=NULLIF($9,''),reviewed_at=now(),reviewed_by=$3,
	  revision=r.revision+1 FROM hr_employees e WHERE `+staffScope+` AND r.tenant_id=e.tenant_id AND r.employee_id=e.id
	  AND r.id=$5 AND r.revision=$6 AND r.status='pending' RETURNING r.revision`,
		s.tenant, s.all, s.actor, s.org, id, revision, status, decision, changeID).Scan(&revision)
	if err != nil {
		return c.Output{}, readError(err)
	}
	out := serviceAck(id, revision, "hr.service.decided")
	out.Events = append(out.Events, related...)
	return out, nil
}
