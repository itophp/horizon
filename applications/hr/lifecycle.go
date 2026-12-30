package hr

import (
	"context"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func addLastWorkingDay(details object, in c.Input, start, effective string) error {
	day := str(in, "lastWorkingDay")
	if day == "" {
		return nil
	}
	if err := parseDay(day, "lastWorkingDay"); err != nil {
		return err
	}
	// The employee is no longer in the attendance population on effective.
	if day < start || day >= effective {
		return c.Invalid("hrLastWorkingDay", "lastWorkingDay", "")
	}
	details["lastWorkingDay"] = day
	return nil
}

func (p Plugin) requestChange(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.staff(ctx, tx, requestName, in, true)
	if err != nil {
		return c.Output{}, err
	}
	return p.insertChange(ctx, tx, r, in)
}

// Both HR initiation and a reviewed employee departure create the same draft.
// The caller holds the employee lock and has checked hr.lifecycle.request.
func (p Plugin) insertChange(ctx context.Context, tx pgx.Tx, r staffRecord, in c.Input) (c.Output, error) {
	var err error
	kind, day := str(in, "kind"), str(in, "effectiveDate")
	if err = parseDay(day, "effectiveDate"); err != nil {
		return c.Output{}, err
	}
	if r.actualDate != "" && day < r.actualDate {
		return c.Output{}, c.Invalid("hrBeforeArrival", "effectiveDate", "")
	}
	if r.status == "departed" || kind == "regularization" && r.status != "probation" {
		return c.Output{}, c.Invalid("hrChangeState", "kind", "")
	}
	before := maps.Clone(r.assignment)
	before["department"], before["supervisor"] = r.department, r.supervisor
	after := maps.Clone(before)
	patch, _ := in["assignment"].(object)
	if kind == "transfer" {
		for key, value := range patch {
			if key == "departmentId" || key == "supervisorId" || key == "jobId" || key == "gradeId" {
				after[key] = value
			} else {
				after[key] = str(patch, key)
			}
		}
		for _, kind := range []string{"job", "grade"} {
			if _, changed := patch[kind]; changed && integer(patch, kind+"Id") == 0 {
				delete(after, kind+"Id")
			}
		}
		if err = p.validateCatalog(ctx, tx, after, before, "assignment"); err != nil {
			return c.Output{}, err
		}
		if str(after, "job") == "" || str(after, "employment") == "" {
			return c.Output{}, c.Invalid("required", "assignment", "")
		}
		if err = p.checkReferences(ctx, tx, after); err != nil {
			return c.Output{}, err
		}
		if c.Digest(before) == c.Digest(after) {
			return c.Output{}, c.Invalid("hrNoTransfer", "assignment", "")
		}
		var dept, sup string
		err = tx.QueryRow(ctx, `SELECT d.name,s.full_name FROM identity_departments d
            JOIN account_profile_directory s ON s.tenant_id=d.tenant_id AND s.id=$4
            WHERE d.tenant_id=$1 AND d.organization_id=$2 AND d.id=$3`, r.tenant, r.organization,
			integer(after, "departmentId"), integer(after, "supervisorId")).Scan(&dept, &sup)
		if err != nil {
			return c.Output{}, readError(err)
		}
		after["department"], after["supervisor"] = dept, sup
	} else if len(patch) > 0 {
		return c.Output{}, c.Invalid("hrChangeState", "assignment", "")
	}
	tasks := object{}
	if kind != "regularization" {
		for _, key := range []string{"organization", "account", "wecom", "handover", "duties"} {
			tasks[key] = object{}
		}
		if kind == "departure" {
			tasks["assets"], tasks["certificate"] = object{}, object{}
		}
	}
	details := object{"reason": str(in, "reason"), "type": str(in, "type")}
	if kind == "departure" {
		if err = addLastWorkingDay(details, in, r.actualDate, day); err != nil {
			return c.Output{}, err
		}
	}
	var id string
	var rev int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_changes
        (tenant_id,employee_id,employee_revision,owner_id,kind,effective_date,previous_assignment,proposed_assignment,details,tasks)
        SELECT e.tenant_id,e.id,CASE WHEN $7='regularization' THEN e.revision ELSE e.assignment_revision END,
        $3,$7,$8::text::date,$9,$10,$11,$12 FROM hr_employees e WHERE `+staffScope+`
        AND e.id=$5 AND e.revision=$6 RETURNING id,revision`, r.tenant, r.all, r.actor, r.org, r.id, r.revision,
		kind, day, before, after, details, tasks).Scan(&id, &rev)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return lifeApprovalAck(id, rev, "hr.lifecycle.requested"), nil
}

func (p Plugin) cancelChange(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.currentChange(ctx, tx, cancelChangeName, in)
	if err != nil {
		return c.Output{}, err
	}
	switch r.status() {
	case "draft", "preview", "returned", "failed":
	case "unknown":
		if !r.recoverable {
			return c.Output{}, c.Invalid("hrCheckReceipt", "id", "")
		}
	case "ready":
		if r.employeeRevision == r.currentRevision {
			return c.Output{}, c.Problem("conflict")
		}
	default:
		return c.Output{}, c.Problem("conflict")
	}
	r.stage = "cancelled"
	r.log = object{"reason": str(in, "reason")}
	return r.saveChange(ctx, tx, "hr.lifecycle.cancelled")
}

// A receipt documents what the authorized operator did in the owning system.
// No role, login, membership or external directory entry is changed here.
func (p Plugin) taskReceipt(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.currentChange(ctx, tx, taskName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage != "applied" {
		if r.status() != "ready" || r.employeeRevision != r.currentRevision {
			return c.Output{}, c.Invalid("hrTaskState", "id", "")
		}
		if err = r.lockChangeDecision(ctx, tx); err != nil {
			return c.Output{}, err
		}
	}
	key, result := str(in, "key"), str(in, "result")
	prev, ok := r.tasks[key].(object)
	if r.kind == "departure" && key == "wecom" {
		// Only historical confirmed cases without a removal job can use a
		// legacy manual receipt. A note must never complete a real deletion.
		if r.stage != "applied" {
			return c.Output{}, c.Invalid("hrTaskState", "key", "")
		}
		var tracked bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_departure_wecom WHERE tenant_id=$1 AND change_id=$2)`, r.tenant, r.id).Scan(&tracked); err != nil {
			return c.Output{}, err
		}
		if tracked {
			return c.Output{}, c.Invalid("hrTaskState", "key", "")
		}
	}
	if !ok {
		return c.Output{}, c.Invalid("hrTaskState", "key", "")
	}
	if result == "" && (r.kind != "departure" || integer(in, "ownerId") == 0 && integer(in, "successorId") == 0 && str(in, "dueDate") == "") {
		return c.Output{}, c.Invalid("required", "result", "")
	}
	a, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	r.log = maps.Clone(prev)
	r.log["key"], r.log["actor"], r.log["at"] = key, a.Account.FullName, time.Now().UTC().Format(time.RFC3339)
	if result != "" {
		r.log["result"] = result
	}
	if r.kind == "departure" {
		if due := str(in, "dueDate"); due != "" {
			if err = parseDay(due, "dueDate"); err != nil {
				return c.Output{}, err
			}
			r.log["dueDate"] = due
		}
		for _, field := range []string{"owner", "successor"} {
			id := integer(in, field+"Id")
			if id == 0 {
				continue
			}
			options, err := p.Core.Identity.WithReadQueries(dbgen.New(tx)).ReferenceOptions(ctx, "accounts", "", id)
			if err != nil {
				return c.Output{}, err
			}
			if len(options) != 1 || options[0].ID != id {
				return c.Output{}, c.Invalid("hrReference", field+"Id", "")
			}
			r.log[field+"Id"], r.log[field+"Name"] = id, options[0].Label
		}
	}
	r.tasks[key] = r.log
	return r.saveChange(ctx, tx, "hr.lifecycle.taskRecorded")
}

func (r staffChange) eligible(today string) error {
	if r.status() != "ready" {
		return c.Invalid("hrApprovalRequired", "id", "")
	}
	if r.employeeRevision != r.currentRevision || r.employeeStatus == "departed" {
		return c.Invalid("hrLifeEmployeeChanged", "id", "")
	}
	if r.effectiveDate > today {
		return c.Invalid("hrEffectiveDate", "effectiveDate", "")
	}
	return nil
}

func (p Plugin) applyChange(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.loadChange(ctx, p.Core.Pool, applyName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	if r.revision != integer(in, "revision") {
		return c.Output{}, c.Problem("conflict")
	}
	today, err := p.today(ctx, r.tenant)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.eligible(today); err != nil {
		return c.Output{}, err
	}
	if err = p.liveChangeApproved(ctx, r); err != nil {
		return c.Output{}, err
	}
	data, err := p.child(ctx, applyRecordName, c.Input{"id": r.id, "revision": r.revision, "sequence": r.sequence, "instance": r.instance})
	if err != nil {
		return c.Output{}, err
	}
	rev := integer(data, "revision")
	if r.kind == "departure" {
		// The personnel transaction and the pending removal must commit before
		// contacting the external directory. Never replay the HR change on retry.
		rev, err = p.dispatchDepartureWeCom(ctx, in, rev)
		if err != nil {
			return c.Output{}, err
		}
	}
	return lifeApprovalAck(r.id, rev, "hr.lifecycle.confirmed"), nil
}

func (p Plugin) recordChange(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.currentChange(ctx, tx, applyName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.instance != str(in, "instance") || r.sequence != integer(in, "sequence") {
		return c.Output{}, c.Invalid("hrApprovalRequired", "id", "")
	}
	today, err := p.todayWith(ctx, tx, r.tenant)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.eligible(today); err != nil {
		return c.Output{}, err
	}
	if err = r.lockChangeDecision(ctx, tx); err != nil {
		return c.Output{}, err
	}
	status := r.employeeStatus
	assignment := maps.Clone(r.after)
	delete(assignment, "department")
	delete(assignment, "supervisor")
	switch r.kind {
	case "regularization":
		status = "regular"
	case "departure":
		if err = requireDepartureSettlement(ctx, tx, r); err != nil {
			return c.Output{}, err
		}
		status = "departed"
	case "transfer":
		if err = p.checkReferences(ctx, tx, assignment); err != nil {
			return c.Output{}, err
		}
	}
	log := object{"event": r.kind, "changeId": r.id, "actorId": r.actor, "at": time.Now().UTC().Format(time.RFC3339), "effectiveDate": r.effectiveDate}
	tag, err := tx.Exec(ctx, `UPDATE hr_employees e SET status=$7,assignment=$8,
       probation=CASE WHEN e.assignment->'supervisorId' IS DISTINCT FROM $8::jsonb->'supervisorId'
            THEN probation-'managerReview' ELSE probation END,
       history=jsonb_build_array($9::jsonb)||history,assignment_revision=revision+1,revision=revision+1
       WHERE `+staffScope+` AND id=$5 AND CASE WHEN $10='regularization' THEN revision ELSE assignment_revision END=$6`,
		r.tenant, r.all, r.actor, r.org, r.employeeID, r.employeeRevision, status, assignment, log, r.kind)
	if err != nil {
		return c.Output{}, err
	}
	if tag.RowsAffected() != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	if r.kind == "transfer" {
		if err = captureTransferPayType(ctx, tx, r); err != nil {
			return c.Output{}, err
		}
	}
	if r.kind == "departure" {
		if err = p.prepareDepartureWeCom(ctx, tx, r); err != nil {
			return c.Output{}, err
		}
	}
	r.stage = "applied"
	return r.saveChange(ctx, tx, "hr.lifecycle.applied")
}
