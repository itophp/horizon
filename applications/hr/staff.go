package hr

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type staffRecord struct {
	access
	id, revision, organization                                   int64
	status, actualDate, due, employeeNo, onboardingID, provision string
	department, supervisor                                       string
	assignment, probation                                        object
	history                                                      []object
	confirmedAt                                                  time.Time
	confirmedBy                                                  int64
}

const staffJoins = `
 FROM hr_employees e
 LEFT JOIN identity_departments d ON d.tenant_id=e.tenant_id AND d.organization_id=e.organization_id
     AND d.id=(e.assignment->>'departmentId')::bigint
 LEFT JOIN account_profile_directory sup ON sup.tenant_id=e.tenant_id AND sup.id=(e.assignment->>'supervisorId')::bigint`

const staffScope = ` e.tenant_id=$1 AND ($2::boolean OR e.owner_id=$3)
    AND ($4::bigint=0 OR e.organization_id=$4)`

func (p Plugin) staff(ctx context.Context, db dbgen.DBTX, action string, in c.Input, lock bool) (staffRecord, error) {
	scope, err := p.authorize(ctx, action)
	if err != nil {
		return staffRecord{}, err
	}
	id, err := strconv.ParseInt(str(in, "id"), 10, 64)
	if err != nil || id <= 0 {
		return staffRecord{}, c.Problem("not_found")
	}
	r := staffRecord{access: scope, id: id}
	sql := `SELECT e.revision,e.organization_id,e.status,COALESCE(e.actual_date::text,''),COALESCE(e.probation_due::text,''),
    e.employee_no,COALESCE(e.onboarding_id,''),CASE WHEN h.id IS NOT NULL AND ` + obsoleteAccess + ` THEN 'review' ELSE e.provision->>'state' END,
    COALESCE(d.name,''),COALESCE(sup.full_name,''),e.assignment,e.probation,e.history,e.confirmed_at,e.confirmed_by` + staffJoins + `
    LEFT JOIN hr_onboardings h ON h.tenant_id=e.tenant_id AND h.id=e.onboarding_id WHERE ` + staffScope + " AND e.id=$5"
	if lock {
		sql += " FOR UPDATE OF e"
	}
	err = db.QueryRow(ctx, sql, scope.tenant, scope.all, scope.actor, scope.org, id).Scan(
		&r.revision, &r.organization, &r.status, &r.actualDate, &r.due, &r.employeeNo, &r.onboardingID, &r.provision,
		&r.department, &r.supervisor, &r.assignment, &r.probation, &r.history, &r.confirmedAt, &r.confirmedBy)
	if err != nil {
		return r, readError(err)
	}
	if lock && r.revision != integer(in, "revision") {
		return r, c.Problem("conflict")
	}
	return r, nil
}

func (p Plugin) getStaff(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.staff(ctx, p.Core.Pool, staffGetName, in, false)
	if err != nil {
		return c.Output{}, err
	}
	today, err := p.today(ctx, r.tenant)
	if err != nil {
		return c.Output{}, err
	}
	focus := str(in, "changeId")
	changes, err := r.listChanges(ctx, p.Core.Pool, focus)
	if err != nil {
		return c.Output{}, err
	}
	if focus != "" && len(changes) == 0 {
		return c.Output{}, c.Problem("not_found")
	}
	if err = p.enrichDepartureWeCom(ctx, p.Core.Pool, r.tenant, changes); err != nil {
		return c.Output{}, err
	}
	var contact object
	err = p.Core.Pool.QueryRow(ctx, "SELECT "+contactFields+" FROM hr_employees e"+sourceJoin+" WHERE "+staffScope+" AND e.id=$5",
		r.tenant, r.all, r.actor, r.org, r.id).Scan(&contact)
	if err != nil {
		return c.Output{}, readError(err)
	}
	for i, item := range array(contact, "contacts") {
		item.(object)["index"] = i + 1
	}
	source := "arrival"
	if r.onboardingID == "" {
		source = "import"
	}
	r.history = append(r.history, object{"at": r.confirmedAt.UTC().Format(time.RFC3339), "event": source, "actorId": r.confirmedBy, "effectiveDate": r.actualDate})
	if err = p.historyNames(ctx, record{access: r.access, history: r.history}); err != nil {
		return c.Output{}, err
	}
	for i, item := range r.history {
		item["actor"] = item["actorName"]
		item["index"] = i + 1
		delete(item, "actorId")
		delete(item, "actorName")
	}
	data := object{
		"id": strconv.FormatInt(r.id, 10), "revision": r.revision, "name": str(r.assignment, "name"), "employeeNo": r.employeeNo,
		"mobile": contact["mobile"], "email": contact["email"], "address": contact["address"], "contacts": contact["contacts"],
		"department": r.department, "supervisor": r.supervisor, "assignment": r.assignment, "actualDate": r.actualDate,
		"job": str(r.assignment, "job"), "workplace": str(r.assignment, "workplace"), "grade": str(r.assignment, "grade"),
		"employment": str(r.assignment, "employment"), "category": str(r.assignment, "category"), "employer": str(r.assignment, "employer"),
		"probationDue": r.due, "probation": r.probation, "provision": r.provision, "onboardingId": r.onboardingID,
		"status": r.status, "today": today, "history": r.history, "changes": changes,
	}
	if focus != "" {
		data["focusedChangeId"] = focus
	}
	return c.Output{Data: data}, nil
}

func employeeEvent(id, rev int64, event string) c.Output {
	out := changed(strconv.FormatInt(id, 10), rev, event)
	out.Events[0].AggregateType = employee
	return out
}

func (p Plugin) planProbation(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.staff(ctx, tx, planName, in, true)
	if err != nil {
		return c.Output{}, err
	}
	status := str(in, "status")
	if r.status != "active" && !(r.status == "probation" && status == "probation") {
		return c.Output{}, c.Invalid("hrPlanState", "status", "")
	}
	due := str(in, "probationDue")
	goals := str(in, "goals")
	if status == "probation" {
		if err = parseDay(due, "probationDue"); err != nil {
			return c.Output{}, err
		}
		if r.actualDate != "" && due < r.actualDate {
			return c.Output{}, c.Invalid("hrBeforeArrival", "probationDue", "")
		}
		r.probation["goals"] = goals
	} else if due != "" || goals != "" {
		return c.Output{}, c.Invalid("hrPlanState", "status", "")
	}
	var rev int64
	err = tx.QueryRow(ctx, `UPDATE hr_employees e SET status=$7,probation_due=NULLIF($8,'')::date,probation=$9,
        assignment_revision=CASE WHEN status<>$7 THEN revision+1 ELSE assignment_revision END,
        history=jsonb_build_array(jsonb_build_object('actorId',$3::bigint,'event','plan','at',now(),'effectiveDate',$8::text,'status',$7::text))||history,
        revision=revision+1 WHERE `+staffScope+` AND id=$5 AND revision=$6 RETURNING revision`,
		r.tenant, r.all, r.actor, r.org, r.id, r.revision, status, due, r.probation).Scan(&rev)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return employeeEvent(r.id, rev, "hr.probation.planned"), nil
}

// An authenticated member can never use the probation endpoint to read an HR dossier.
// The employee and supervisor are derived from the current assignment, not the request.
func reviewer(ctx context.Context) (access, error) {
	a, err := identity.Current(ctx)
	if err != nil {
		return access{}, err
	}
	if !a.IsAuthenticatedMember() {
		return access{}, c.Problem("forbidden")
	}
	return access{tenant: a.TenantID, actor: a.Account.ID, org: a.ActingOrganization.OrganizationID}, nil
}

const reviewScope = `e.tenant_id=$1 AND ($2::bigint=0 OR e.organization_id=$2) AND e.status='probation'`
const isSelf = `COALESCE(e.account_id=$3,false)`
const isManager = `(e.assignment->>'supervisorId')::bigint=$3 AND e.account_id IS DISTINCT FROM $3`

func (p Plugin) listReviews(ctx context.Context, _ c.Input) (c.Output, error) {
	s, err := reviewer(ctx)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := p.Core.Pool.Query(ctx, `SELECT e.id::text,e.revision,e.assignment->>'name',COALESCE(d.name,''),COALESCE(e.assignment->>'job',''),
        e.probation_due::text,COALESCE(e.probation->>'goals',''),COALESCE(e.probation->>'selfReview',''),
        CASE WHEN `+isManager+` THEN COALESCE(e.probation->>'managerReview','') ELSE '' END,`+isSelf+`,`+isManager+
		staffJoins+` WHERE `+reviewScope+` AND (`+isSelf+` OR (`+isManager+`)) ORDER BY e.probation_due,e.id`, s.tenant, s.org, s.actor)
	if err != nil {
		return c.Output{}, err
	}
	defer rows.Close()
	items := []object{}
	for rows.Next() {
		var id, name, dept, job, due, goals, selfReview, managerReview string
		var rev int64
		var self, manager bool
		if err = rows.Scan(&id, &rev, &name, &dept, &job, &due, &goals, &selfReview, &managerReview, &self, &manager); err != nil {
			return c.Output{}, err
		}
		items = append(items, object{"id": id, "revision": rev, "name": name, "department": dept, "job": job, "probationDue": due, "goals": goals, "selfReview": selfReview, "managerReview": managerReview, "canSelfReview": self, "canManagerReview": manager})
	}
	if err = rows.Err(); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items}}, nil
}
func (p Plugin) evaluate(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := reviewer(ctx)
	if err != nil {
		return c.Output{}, err
	}
	id, err := strconv.ParseInt(str(in, "id"), 10, 64)
	if err != nil {
		return c.Output{}, c.Problem("not_found")
	}
	role, review := str(in, "role"), str(in, "review")
	if review == "" {
		return c.Output{}, c.Invalid("required", "review", "")
	}
	predicate := isSelf
	if role == "manager" {
		predicate = isManager
	}
	var rev int64
	err = tx.QueryRow(ctx, `UPDATE hr_employees e SET probation=probation||jsonb_build_object($6::text||'Review',$7::text),
        history=jsonb_build_array(jsonb_build_object('event',$6::text,'at',now(),'actorId',$3::bigint,'review',$7::text))||history,
        revision=revision+1 WHERE `+reviewScope+` AND (`+predicate+`) AND id=$4 AND revision=$5 RETURNING revision`,
		s.tenant, s.org, s.actor, id, integer(in, "revision"), role, review).Scan(&rev)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return employeeEvent(id, rev, "hr.probation.evaluated"), nil
}
