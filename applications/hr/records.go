package hr

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/hrdb"
)

type access struct {
	tenant     string
	actor, org int64
	all        bool
}

func (p Plugin) authorize(ctx context.Context, action string) (access, error) {
	return authorizeHR(ctx, p.Core.Identity, action)
}

func authorizeHR(ctx context.Context, service *identity.Service, action string) (access, error) {
	a, s, err := service.Authorize(ctx, action, true)
	if err != nil {
		return access{}, err
	}
	if a.Account == nil || a.Account.ID <= 0 || a.TenantID == "" {
		return access{}, c.Problem("forbidden")
	}
	full := s.All
	if s.ActingOrganizationID != 0 {
		for _, g := range a.PermanentGrants {
			if g.Permission == action && g.Effect == "allow" && g.Scope == "ALL" {
				full = true
			}
		}
	}
	if !full && s.OwnID != a.Account.ID {
		return access{}, c.Problem("forbidden")
	}
	return access{a.TenantID, a.Account.ID, s.ActingOrganizationID, full}, nil
}

// An unfinished access request is pinned to the department and position sent
// with the original hiring decision. Never reopen it for a departed employee.
const obsoleteAccess = `COALESCE(e.account_id IS NULL AND
 (e.status='departed' OR e.assignment->'departmentId'<>h.profile->'departmentId'
 OR e.assignment->'job'<>h.profile->'job' OR e.assignment->'jobId' IS DISTINCT FROM h.profile->'jobId'),false)`

type record struct {
	obsolete bool
	access
	id, stage                                                                string
	owner, organization, department, revision                                int64
	profile, approval                                                        object
	appointments, history                                                    []object
	departmentLabel, supervisorLabel                                         string
	instance, submission, syncStatus, business, external, reason, connection string
	sequence                                                                 int64
	employeeID, accountID                                                    int64
	actualDate, employeeNo                                                   string
	provision                                                                object
}

// Only the immutable approval bound by the submit step can contribute a decision.
// The generic approval detail, opinions and unrelated attachments are never projected.
const linked = `
 FROM hr_onboardings h
 LEFT JOIN identity_departments d ON d.tenant_id=h.tenant_id AND d.id=h.department_id AND d.organization_id=h.organization_id
 LEFT JOIN account_profile_directory sup ON sup.tenant_id=h.tenant_id AND sup.id=(h.profile->>'supervisorId')::bigint
 LEFT JOIN hr_employees e ON e.tenant_id=h.tenant_id AND e.onboarding_id=h.id
 LEFT JOIN approval_submissions s ON s.tenant_id=h.tenant_id AND s.request_id=h.approval->>'submissionKey'
 LEFT JOIN approval_instances a ON a.tenant_id=h.tenant_id AND a.id=s.instance_id
  AND a.applicant_id=(h.approval->>'applicantId')::bigint
  AND a.snapshot->>'previewId'=h.approval->>'previewId' AND a.snapshot->>'draftId'=h.approval->>'draftId'
  AND a.snapshot->>'version'=h.approval->>'version'
  AND a.snapshot->'values'=h.approval->'values'
 WHERE h.tenant_id=$1 AND ($2::boolean OR h.owner_id=$3)
  AND ($4::bigint=0 OR h.organization_id=$4)`

const outcome = `COALESCE(a.id,''),COALESCE(a.snapshot->>'submissionStatus',''),
 COALESCE(a.snapshot->>'syncStatus',''),COALESCE(a.snapshot->'detail'->>'businessStatus',''),
 COALESCE(a.snapshot->'detail'->>'sequence','0')::bigint,COALESCE(a.external_no,''),COALESCE(s.receipt->>'reasonCode','')`

func (r record) status() string {
	if r.stage != "submitted" {
		return r.stage
	}
	switch r.submission {
	case "failed":
		return "failed"
	case "accepted":
		switch r.syncStatus {
		case "pending", "":
			return "approval"
		case "synced":
			switch r.business {
			case "approved":
				return "ready"
			case "rejected", "revoked", "canceled", "deleted":
				return "returned"
			case "pending", "":
				return "approval"
			default:
				return "unverified"
			}
		default:
			return "unverified"
		}
	default:
		return "unknown"
	}
}

func (p Plugin) load(ctx context.Context, db dbgen.DBTX, action, id string, lock bool) (record, error) {
	scope, err := p.authorize(ctx, action)
	if err != nil {
		return record{}, err
	}
	r := record{access: scope, id: id}
	if lock {
		_, err = hrdb.New(db).LockOnboarding(ctx, hrdb.LockOnboardingParams{TenantID: r.tenant, ID: id, ActorID: r.actor, FullAccess: r.all, ActingOrg: r.org})
		if err != nil {
			return r, readError(err)
		}
	}
	err = db.QueryRow(ctx, `SELECT h.owner_id,h.organization_id,COALESCE(h.department_id,0),h.revision,h.stage,
 h.profile,h.approval,h.appointments,jsonb_build_array(jsonb_build_object('event','hr.onboarding.created','at',h.created_at,'actorId',h.owner_id,'revision',1))||h.history,COALESCE(d.name,''),COALESCE(sup.full_name,''),`+outcome+`,
 COALESCE(e.id,0),COALESCE(e.account_id,0),COALESCE(e.actual_date::text,''),COALESCE(e.employee_no,''),COALESCE(e.provision,'{}'::jsonb),COALESCE(a.connection_key,''),`+obsoleteAccess+
		linked+` AND h.id=$5`, r.tenant, r.all, r.actor, r.org, id).Scan(&r.owner, &r.organization, &r.department, &r.revision, &r.stage, &r.profile, &r.approval, &r.appointments, &r.history, &r.departmentLabel, &r.supervisorLabel, &r.instance, &r.submission, &r.syncStatus, &r.business, &r.sequence, &r.external, &r.reason, &r.employeeID, &r.accountID, &r.actualDate, &r.employeeNo, &r.provision, &r.connection, &r.obsolete)
	return r, readError(err)
}
func readError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Problem("not_found")
	}
	return err
}
func (p Plugin) current(ctx context.Context, tx pgx.Tx, action string, in c.Input) (record, error) {
	r, err := p.load(ctx, tx, action, str(in, "id"), true)
	if err == nil && r.revision != integer(in, "revision") {
		err = c.Problem("conflict")
	}
	return r, err
}

func (r record) store(ctx context.Context, tx pgx.Tx, event string, detail object) (c.Output, error) {
	entry := object{"event": event, "actorId": r.actor, "at": time.Now().UTC().Format(time.RFC3339), "revision": r.revision + 1}
	for k, v := range detail {
		entry[k] = v
	}
	params := hrdb.UpdateOnboardingParams{TenantID: r.tenant, ID: r.id, FullAccess: r.all, ActorID: r.actor, ActingOrg: r.org, ExpectedRevision: r.revision, Stage: r.stage, DepartmentID: r.department}
	for _, part := range []struct {
		target *[]byte
		value  any
	}{{&params.Entry, entry}, {&params.Profile, r.profile}, {&params.Approval, r.approval}, {&params.Appointments, r.appointments}} {
		raw, err := json.Marshal(part.value)
		if err != nil {
			return c.Output{}, err
		}
		*part.target = raw
	}
	revision, err := hrdb.New(tx).UpdateOnboarding(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return changed(r.id, revision, event), nil
}

func (p Plugin) checkReferences(ctx context.Context, tx pgx.Tx, profile object) error {
	if err := validateProfile(profile); err != nil {
		return err
	}
	for _, ref := range []struct{ key, source string }{{"departmentId", "departments"}, {"supervisorId", "accounts"}} {
		if id := integer(profile, ref.key); id != 0 {
			options, err := p.Core.Identity.WithReadQueries(dbgen.New(tx)).ReferenceOptions(ctx, ref.source, "", id)
			if err != nil {
				return err
			}
			if len(options) != 1 || options[0].ID != id {
				return c.Invalid("hrReference", "profile."+ref.key, "")
			}
		}
	}
	return nil
}
func (p Plugin) create(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	scope, err := p.authorize(ctx, createName)
	if err != nil {
		return c.Output{}, err
	}
	profile := in["profile"].(object)
	resume, withResume := in["resume"].(object)
	_, withSupplement := in["supplementToken"]
	if withResume || withSupplement {
		if err = required(profile, []string{"departmentId"}); err != nil {
			return c.Output{}, err
		}
	}
	if withResume {
		if _, err = p.authorize(ctx, uploadName); err != nil {
			return c.Output{}, err
		}
	}
	if err = p.checkReferences(ctx, tx, profile); err != nil {
		return c.Output{}, err
	}
	if err = p.validateCatalog(ctx, tx, profile, nil, "profile"); err != nil {
		return c.Output{}, err
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return c.Output{}, err
	}
	row, err := hrdb.New(tx).CreateOnboarding(ctx, hrdb.CreateOnboardingParams{TenantID: scope.tenant, OwnerID: scope.actor, DepartmentID: integer(profile, "departmentId"), Profile: raw, ActingOrg: scope.org})
	if err != nil {
		return c.Output{}, readError(err)
	}
	out := changed(row.ID, row.Revision, "hr.onboarding.created")
	if withSupplement {
		expires, err := issueSupplement(ctx, tx, scope.tenant, row.ID, str(in, "supplementToken"))
		if err != nil {
			return c.Output{}, err
		}
		out.Data.(object)["supplementExpiresAt"] = expires
	}
	if withResume {
		fileID, cleanup, err := p.newHRFile(ctx, tx, resume, scope.actor, purpose)
		if err != nil {
			return c.Output{}, err
		}
		if err = hrdb.New(tx).BindDocument(ctx, hrdb.BindDocumentParams{TenantID: scope.tenant, OnboardingID: row.ID, FileID: fileID, Category: "resume"}); err != nil {
			return c.Output{}, errors.Join(err, cleanup(context.WithoutCancel(ctx)))
		}
		out.Events = append(out.Events, changed(row.ID, row.Revision, "hr.document.uploaded").Events...)
	}
	return out, nil
}
func approvalChanged(a, b object) bool {
	for _, k := range []string{"name", "departmentId", "job", "jobId", "grade", "gradeId", "supervisorId", "employment", "plannedDate", "workplace", "probation", "contract", "note", "employer", "category"} {
		if str(a, k) != str(b, k) || integer(a, k) != integer(b, k) {
			return true
		}
	}
	return false
}

func (p Plugin) save(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, saveName, in)
	if err != nil {
		return c.Output{}, err
	}
	profile := in["profile"].(object)
	if err = p.checkReferences(ctx, tx, profile); err != nil {
		return c.Output{}, err
	}
	if err = p.validateCatalog(ctx, tx, profile, r.profile, "profile"); err != nil {
		return c.Output{}, err
	}
	modified := approvalChanged(r.profile, profile)
	detail := object{}
	switch r.status() {
	case "draft":
	case "confirmed":
		if modified || str(r.profile, "employeeNo") != str(profile, "employeeNo") || str(r.profile, "mobile") != str(profile, "mobile") {
			return c.Output{}, c.Invalid("hrImmutable", "profile", "")
		}
		// Until HR approves a contact replacement, the dossier is the live
		// source. A correction here must invalidate outstanding self edits.
		if c.Digest(contactProfile(r.profile)) != c.Digest(contactProfile(profile)) {
			if _, err = tx.Exec(ctx, `UPDATE hr_employees SET contact_revision=contact_revision+1
                WHERE tenant_id=$1 AND id=$2 AND onboarding_id=$3 AND contact_profile='{}'::jsonb`,
				r.tenant, r.employeeID, r.id); err != nil {
				return c.Output{}, err
			}
		}
	case "ready":
		if !modified && r.sameValues() {
			break
		}
		fallthrough
	case "returned", "failed", "preview":
		detail["previousApproval"] = r.publicApproval()
		if modified {
			r.appointments = []object{}
		}
		r.stage = "draft"
		r.approval = object{}
	default:
		return c.Output{}, c.Invalid("hrNotEditable", "id", "")
	}
	r.profile = profile
	r.department = integer(profile, "departmentId")
	return r.store(ctx, tx, "hr.onboarding.saved", detail)
}
func (p Plugin) reschedule(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, rescheduleName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.status() != "ready" {
		return c.Output{}, c.Invalid("hrApprovalRequired", "id", "")
	}
	day := str(in, "arrivalDate")
	if err = parseDay(day, "arrivalDate"); err != nil {
		return c.Output{}, err
	}
	if str(in, "reason") == "" {
		return c.Output{}, c.Invalid("required", "reason", "")
	}
	a := object{"arrivalDate": day, "reason": str(in, "reason"), "actorId": r.actor}
	r.appointments = append(r.appointments, a)
	return r.store(ctx, tx, "hr.onboarding.rescheduled", a)
}
func (p Plugin) cancel(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, cancelName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage == "confirmed" || r.stage == "cancelled" {
		return c.Output{}, c.Problem("conflict")
	}
	if strings.TrimSpace(in["reason"].(string)) == "" {
		return c.Output{}, c.Invalid("required", "reason", "")
	}
	if err = revokeSupplement(ctx, tx, r); err != nil {
		return c.Output{}, err
	}
	r.stage = "cancelled"
	return r.store(ctx, tx, "hr.onboarding.cancelled", object{"reason": str(in, "reason")})
}
