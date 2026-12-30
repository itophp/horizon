package hr

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Only the approval bound to this request and its exact preview can contribute
// a decision. Employee scope, not the identity of the last approver, controls access.
const changeApprovalJoin = `
 LEFT JOIN approval_submissions s ON s.tenant_id=x.tenant_id AND s.request_id=x.approval->>'submissionKey'
 LEFT JOIN approval_instances a ON a.tenant_id=x.tenant_id AND a.id=s.instance_id
  AND a.applicant_id=(x.approval->>'applicantId')::bigint
  AND a.snapshot->>'templateCode'=x.approval->>'templateCode'
  AND a.snapshot->>'previewId'=x.approval->>'previewId' AND a.snapshot->>'draftId'=x.approval->>'draftId'
  AND a.snapshot->>'version'=x.approval->>'version' AND a.snapshot->'values'=x.approval->'values' `

type staffChange struct {
	record
	kind, effectiveDate, employeeStatus string
	employeeRevision, currentRevision   int64
	before, after, details, tasks       object
	log                                 object
	recoverable                         bool
}

// Regularization depends on the full probation record. A review edit alone
// cannot supersede a transfer or departure decision.
// A missing submission alone never proves that sending stopped. Saving a newer
// draft under the approval center's draft lock fences out the old preview.
const changeQuery = `SELECT x.id,x.revision,x.employee_id,x.employee_revision,
    CASE WHEN x.kind='regularization' THEN e.revision ELSE e.assignment_revision END,e.status,e.organization_id,e.owner_id,
    x.stage='submitted' AND s.request_id IS NULL AND EXISTS (
      SELECT 1 FROM approval_drafts d WHERE d.tenant_id=x.tenant_id AND d.owner_id=$3
      AND d.owner_id=(x.approval->>'applicantId')::bigint AND d.id=x.approval->>'draftId'
      AND d.revision>(x.approval->>'expectedRevision')::bigint),
    x.kind,x.stage,x.effective_date::text,x.previous_assignment,x.proposed_assignment,x.details,x.tasks,x.approval,` + outcome + `
    FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id ` + changeApprovalJoin +
	" WHERE " + staffScope

func (r *staffChange) scan(row pgx.Row) error {
	return readError(row.Scan(&r.id, &r.revision, &r.employeeID, &r.employeeRevision, &r.currentRevision, &r.employeeStatus,
		&r.organization, &r.owner, &r.recoverable, &r.kind, &r.stage, &r.effectiveDate, &r.before, &r.after, &r.details, &r.tasks, &r.approval,
		&r.instance, &r.submission, &r.syncStatus, &r.business, &r.sequence, &r.external, &r.reason))
}

func (r staffRecord) listChanges(ctx context.Context, db dbgen.DBTX, focus string) ([]object, error) {
	rows, err := db.Query(ctx, changeQuery+" AND x.employee_id=$5 AND ($6::text='' OR (x.kind='departure' AND x.id=$6)) ORDER BY x.created_at DESC,x.id DESC", r.tenant, r.all, r.actor, r.org, r.id, focus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changes := []object{}
	departures := map[int]staffChange{}
	for rows.Next() {
		var x staffChange
		if err = x.scan(rows); err != nil {
			return nil, err
		}
		changes = append(changes, object{"id": x.id, "revision": x.revision, "stage": x.stage, "status": x.status(),
			"kind": x.kind, "effectiveDate": x.effectiveDate, "before": x.before, "after": x.after, "details": x.details,
			"tasks": x.tasks, "approval": x.publicApproval(), "recoverable": x.recoverable,
			"stale": x.stage != "applied" && x.currentRevision != x.employeeRevision})
		if x.kind == "departure" && (x.status() == "ready" || x.stage == "applied") {
			x.access = r.access
			departures[len(changes)-1] = x
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i, x := range departures {
		stage, err := departureSettlementStage(ctx, db, x)
		if err != nil {
			return nil, err
		}
		if stage != "" {
			changes[i]["settlementStage"] = stage
		}
	}
	return changes, nil
}

func (p Plugin) loadChange(ctx context.Context, db dbgen.DBTX, action, id string, lock bool) (staffChange, error) {
	s, err := p.authorize(ctx, action)
	if err != nil {
		return staffChange{}, err
	}
	r := staffChange{record: record{access: s}}
	query := changeQuery + " AND x.id=$5"
	if lock {
		query += " FOR UPDATE OF e,x"
	}
	err = r.scan(db.QueryRow(ctx, query, s.tenant, s.all, s.actor, s.org, id))
	return r, err
}
func (p Plugin) currentChange(ctx context.Context, tx pgx.Tx, action string, in c.Input) (staffChange, error) {
	r, err := p.loadChange(ctx, tx, action, str(in, "id"), true)
	if err == nil && r.revision != integer(in, "revision") {
		err = c.Problem("conflict")
	}
	return r, err
}

func (r staffChange) saveChange(ctx context.Context, tx pgx.Tx, event string) (c.Output, error) {
	log := object{"event": event, "at": time.Now().UTC().Format(time.RFC3339), "actorId": r.actor, "revision": r.revision + 1}
	if r.log != nil {
		log["detail"] = r.log
	}
	if r.instance != "" {
		log["instance"] = r.instance
	}
	var rev int64
	err := tx.QueryRow(ctx, `UPDATE hr_changes x SET stage=$7,approval=$8,tasks=$9,
        history=x.history||jsonb_build_array($10::jsonb),revision=x.revision+1,updated_at=now()
        FROM hr_employees e WHERE `+staffScope+` AND x.tenant_id=e.tenant_id AND x.employee_id=e.id
        AND x.id=$5 AND x.revision=$6 RETURNING x.revision`, r.tenant, r.all, r.actor, r.org, r.id, r.revision,
		r.stage, r.approval, r.tasks, log).Scan(&rev)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return lifeApprovalAck(r.id, rev, event), nil
}
