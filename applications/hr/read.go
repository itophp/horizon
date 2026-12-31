package hr

import (
	"context"
	"slices"
	"strings"
	"time"

	identityapp "horizon/applications/identity"
	genidentity "horizon/foundation/gen/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/hrdb"
)

func listSchema(withRevision bool) *c.Schema {
	item := c.Object(fields{"caseNo": caseKey(), "name": c.Text(), "department": c.Text(), "job": c.Text(), "plannedDate": c.Text(), "arrivalDate": c.Text(), "status": c.Text(), "provision": c.Text(), "actualDate": c.Text(), "owner": c.Text(), "updatedAt": c.Text(), "issue": c.Text(), "employeeNo": c.Text()}, "caseNo", "name", "status", "department", "job", "arrivalDate", "provision", "owner")
	item.Properties["supplement"] = c.Enum("none", "waiting", "expired", "submitted")
	if withRevision {
		item.Properties["revision"] = number()
	}
	shape := fields{"items": many(item), "registration": c.FreeObject()}
	for _, key := range []string{"all", "draft", "approval", "ready", "employees", "exceptions", "today", "overdue", "returned", "cancelled", "total"} {
		shape[key] = c.Int(0, 1<<53-1)
	}
	return c.Object(shape, "items", "all", "today", "overdue", "ready", "exceptions", "total")
}
func (r record) provisioning() (string, string) {
	if r.stage != "confirmed" {
		return "none", ""
	}
	if r.obsolete {
		return "review", "assignment"
	}
	if r.business != "approved" || r.syncStatus != "synced" {
		return "review", "approval"
	}
	return str(r.provision, "state"), str(r.provision, "issue")
}

func (p Plugin) today(ctx context.Context, tenant string) (string, error) {
	return p.todayWith(ctx, p.Core.Pool, tenant)
}
func (p Plugin) todayWith(ctx context.Context, db dbgen.DBTX, tenant string) (string, error) {
	values, err := p.Core.ValuesWith(ctx, dbgen.New(db), tenant, []string{"workspace:0"})
	if err != nil {
		return "", err
	}
	name, err := governance.String(values["display.timezone"].Raw)
	if err != nil {
		return "", err
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return "", err
	}
	return time.Now().In(zone).Format(time.DateOnly), nil
}
func (p Plugin) list(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, listName)
	if err != nil {
		return c.Output{}, err
	}
	now, err := p.today(ctx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	meta, _ := gateway.CurrentInvocation(ctx)
	origin := meta.AuthorizationOrigin()
	showDetails := origin == c.OriginHumanUI || origin == c.OriginAgent
	var filter struct{ Filters []c.ListFilter }
	if err = c.Bind(in, &filter); err != nil {
		return c.Output{}, err
	}
	rows, err := p.Core.Pool.Query(ctx, `SELECT h.id,h.revision,h.stage,COALESCE(h.profile->>'name',''),COALESCE(d.name,''),
 COALESCE(h.profile->>'job',''),COALESCE(h.profile->>'plannedDate',''),
 COALESCE(h.appointments->-1->>'arrivalDate',h.profile->>'plannedDate',''),
 COALESCE((SELECT full_name FROM account_profile_directory op WHERE op.tenant_id=h.tenant_id AND op.id=h.owner_id),''),
 CASE WHEN h.stage<>'draft' THEN 'none'
      WHEN h.supplement_expires_at>now() THEN 'waiting'
      WHEN h.supplement_expires_at IS NOT NULL THEN 'expired'
      WHEN h.history @> '[{"event":"hr.onboarding.supplemented"}]'::jsonb THEN 'submitted'
      ELSE 'none' END,
 h.updated_at,COALESCE(e.actual_date::text,''),COALESCE(e.employee_no,''),
 COALESCE(e.provision->>'state',''),COALESCE(e.provision->>'issue',''),`+obsoleteAccess+","+outcome+linked+`
 AND ($5::bigint=0 OR h.department_id=$5) AND ($6::bigint=0 OR h.owner_id=$6)
 AND ($7::text='' OR h.id=$7)
 AND ($8::text='' OR position(lower($8) in lower(concat_ws(' ',h.profile->>'name',d.name,h.profile->>'job',CASE WHEN $11::boolean THEN e.employee_no END,h.id)))>0)
 AND ($9::text='' OR COALESCE(h.appointments->-1->>'arrivalDate',h.profile->>'plannedDate','')>=$9)
 AND ($10::text='' OR COALESCE(h.appointments->-1->>'arrivalDate',h.profile->>'plannedDate','') BETWEEN '0001-01-01' AND $10)
 ORDER BY h.updated_at DESC,h.id`, s.tenant, s.all, s.actor, s.org, integer(in, "departmentId"), integer(in, "ownerId"), str(in, "id"), str(in, "search"), str(in, "from"), str(in, "until"), showDetails)
	if err != nil {
		return c.Output{}, err
	}
	defer rows.Close()
	items := []object{}
	counts := map[string]int{"all": 0, "draft": 0, "approval": 0, "ready": 0, "employees": 0, "exceptions": 0, "today": 0, "overdue": 0, "returned": 0, "cancelled": 0}
	view := str(in, "view")
	for rows.Next() {
		var r record
		var name, department, job, planned, arrival, owner, state, issue, supplement string
		var updated time.Time
		if err = rows.Scan(&r.id, &r.revision, &r.stage, &name, &department, &job, &planned, &arrival, &owner, &supplement, &updated, &r.actualDate, &r.employeeNo, &state, &issue, &r.obsolete, &r.instance, &r.submission, &r.syncStatus, &r.business, &r.sequence, &r.external, &r.reason); err != nil {
			return c.Output{}, err
		}
		r.provision = object{"state": state, "issue": issue}
		state, issue = r.provisioning()
		if issue == "" && (state == "pending" || state == "sending") {
			issue = state
		}
		status := r.status()
		if !showDetails {
			r.employeeNo = ""
		}
		if !matchesFilters(filter.Filters, status, arrival, strings.Join([]string{name, department, job, owner, r.employeeNo, r.id}, " ")) {
			continue
		}
		matches := map[string]bool{"all": true, "draft": status == "draft" || status == "preview", "approval": status == "approval" || status == "unknown" || status == "unverified",
			"ready": status == "ready", "employees": status == "confirmed", "cancelled": status == "cancelled", "returned": status == "returned" || status == "failed",
			"today": status == "ready" && arrival == now, "overdue": status == "ready" && arrival != "" && arrival < now,
			"exceptions": status == "confirmed" && state != "complete"}
		for k, matched := range matches {
			if matched {
				counts[k]++
			}
		}
		if view != "" && !matches[view] {
			continue
		}
		item := object{"caseNo": r.id, "name": name, "department": department, "job": job, "plannedDate": planned, "arrivalDate": arrival, "status": status, "provision": state, "issue": issue, "owner": owner, "actualDate": r.actualDate, "employeeNo": r.employeeNo, "updatedAt": updated.Format(time.RFC3339)}
		if showDetails {
			item["supplement"] = supplement
			if meta.Version == listRevisionVersion {
				item["revision"] = r.revision
			}
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return c.Output{}, err
	}
	data := object{"items": items, "total": len(items)}
	if showDetails {
		data["registration"] = registration
	}
	for k, n := range counts {
		data[k] = n
	}
	return c.Output{Data: data}, nil
}
func matchesFilters(filters []c.ListFilter, status, day, search string) bool {
	for _, f := range filters {
		value := f.Value.(string)
		switch f.Key {
		case "keyword":
			if !strings.Contains(strings.ToLower(search), strings.ToLower(value)) {
				return false
			}
		case "status":
			if status != value {
				return false
			}
		case "arrivalDate":
			if day == "" || f.Condition == "eq" && day != value || f.Condition == "gte" && day < value || f.Condition == "lte" && day > value {
				return false
			}
		}
	}
	return true
}
func (r record) publicApproval() object {
	m := object{"businessStatus": r.business, "syncStatus": r.syncStatus, "submissionStatus": r.submission, "instanceId": r.instance, "externalNo": r.external, "sequence": r.sequence, "reason": r.reason}
	for _, k := range []string{"applicantId", "departmentId", "version", "nodes", "values", "previewId", "templateCode", "submittedAt"} {
		if v, ok := r.approval[k]; ok {
			m[k] = v
		}
	}
	return m
}
func (p Plugin) get(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.load(ctx, p.Core.Pool, getName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	docs, err := hrdb.New(p.Core.Pool).DocumentList(ctx, hrdb.DocumentListParams{TenantID: r.tenant, OnboardingID: r.id})
	if err != nil {
		return c.Output{}, err
	}
	materials := []string{}
	attachments := []object{}
	for _, d := range docs {
		if d.Verification != "replace" {
			materials = append(materials, d.Category)
		}
		ref := object{"id": d.FileID, "name": d.Name, "size": d.Size, "category": d.Category, "uploadedAt": d.CreatedAt.Time.Format(time.RFC3339), "verification": d.Verification}
		if d.VerifiedAt.Valid {
			ref["verifier"] = d.Verifier
			ref["verifiedAt"] = d.VerifiedAt.Time.Format(time.RFC3339)
		}
		attachments = append(attachments, ref)
	}
	assignments, err := identityapp.ListApplicantAssignments(ctx, p.Core.Pool)
	if err != nil {
		return c.Output{}, err
	}
	sources := []object{}
	for _, item := range assignments {
		if item.OrganizationID == r.organization {
			sources = append(sources, object{"id": item.DepartmentID, "label": item.Label, "code": item.Code, "main": item.IsMain})
		}
	}
	var duplicate bool
	err = p.Core.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_onboardings WHERE tenant_id=$1 AND id<>$2
 AND ($3::boolean OR owner_id=$4) AND organization_id=$5 AND stage<>'cancelled'
 AND (($6::text<>'' AND profile->>'mobile'=$6) OR ($7::text<>'' AND profile->>'idNumber'=$7) OR ($8::text<>'' AND lower(profile->>'employeeNo')=lower($8)))
 UNION ALL SELECT 1 FROM hr_employees e WHERE e.tenant_id=$1 AND e.organization_id=$5 AND ($3::boolean OR e.owner_id=$4)
 AND e.onboarding_id IS NULL AND $8::text<>'' AND lower(e.employee_no)=lower($8))`,
		r.tenant, r.id, r.all, r.actor, r.organization, str(r.profile, "mobile"), str(r.profile, "idNumber"), str(r.profile, "employeeNo")).Scan(&duplicate)
	if err != nil {
		return c.Output{}, err
	}
	emp := r.employeeSummary()
	if err = p.accessSummary(ctx, r, emp); err != nil {
		return c.Output{}, err
	}
	if err = p.historyNames(ctx, r); err != nil {
		return c.Output{}, err
	}
	day, err := p.today(ctx, r.tenant)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"id": r.id, "revision": r.revision, "stage": r.stage, "status": r.status(), "profile": r.profile, "department": r.departmentLabel, "supervisor": r.supervisorLabel,
		"approval": r.publicApproval(), "history": r.history, "appointments": r.appointments, "registration": registration, "employee": emp, "assignments": sources, "documents": attachments, "duplicate": duplicate, "issues": reviewIssues(r.profile, materials, day)}}, nil
}
func (p Plugin) options(ctx context.Context, in c.Input) (c.Output, error) {
	if _, err := p.authorize(ctx, referenceName); err != nil {
		return c.Output{}, err
	}
	var req struct {
		Source, Search string
		IDs            []int64
	}
	if err := c.Bind(in, &req); err != nil {
		return c.Output{}, err
	}
	if req.Source == "assignments" {
		rows, err := identityapp.ListApplicantAssignments(ctx, p.Core.Pool)
		if err != nil {
			return c.Output{}, err
		}
		items := []object{}
		for _, row := range rows {
			if (len(req.IDs) == 0 || slices.Contains(req.IDs, row.DepartmentID)) && strings.Contains(strings.ToLower(row.Label+" "+row.Code), strings.ToLower(strings.TrimSpace(req.Search))) {
				items = append(items, object{"id": row.DepartmentID, "label": row.Label, "code": row.Code})
			}
		}
		return c.Output{Data: object{"items": items}}, nil
	}
	refs, err := p.Core.Identity.ReferenceOptions(ctx, req.Source, strings.TrimSpace(req.Search), req.IDs...)
	if err != nil {
		return c.Output{}, err
	}
	items := []object{}
	for _, ref := range refs {
		items = append(items, object{"id": ref.ID, "value": ref.ID, "code": ref.Code, "label": ref.Label})
	}
	return c.Output{Data: object{"items": items}}, nil
}

func (p Plugin) historyNames(ctx context.Context, r record) error {
	ids := make([]int64, 0, len(r.history))
	for _, item := range r.history {
		ids = append(ids, integer(item, "actorId"))
	}
	rows, err := p.Core.Pool.Query(ctx, `SELECT id,full_name FROM account_profile_directory WHERE tenant_id=$1 AND id=ANY($2::bigint[])`, r.tenant, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	names := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err = rows.Scan(&id, &name); err != nil {
			return err
		}
		names[id] = name
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, item := range r.history {
		item["actorName"] = names[integer(item, "actorId")]
	}
	return nil
}

func (r record) employeeSummary() object {
	state, issue := r.provisioning()
	return object{"id": r.employeeID, "actualDate": r.actualDate, "employeeNo": r.employeeNo, "accountId": r.accountID, "state": state, "issue": issue, "activation": integer(r.provision, "activation"), "externalDepartment": integer(r.provision, "department")}
}

// Account operators do not need the applicant's private dossier or the approval
// form. Project only the confirmed member fields sent to the directory.
func (p Plugin) getProvision(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.load(ctx, p.Core.Pool, provisionGetName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	if !r.confirmed() {
		return c.Output{}, c.Problem("not_found")
	}
	emp := r.employeeSummary()
	if err = p.accessSummary(ctx, r, emp); err != nil {
		return c.Output{}, err
	}
	member := r.request(integer(emp, "externalDepartment"))
	return c.Output{Data: object{"id": r.id, "revision": r.revision, "department": r.departmentLabel, "profile": object{
		"name": member.Name, "job": member.Position, "employeeNo": member.UserID, "mobile": member.Mobile,
	}, "employee": emp}}, nil
}

// Readiness is informational. Only the subsequent authenticated write can
// claim an attempt. This summary performs no external directory requests.
func (p Plugin) accessSummary(ctx context.Context, r record, emp object) error {
	actor, err := identity.Current(ctx)
	if err != nil {
		return err
	}
	if r.accountID > 0 {
		if !actor.CanPermanent("identity.accounts.read") {
			return nil
		}
		snapshot, err := p.Core.Identity.Snapshot(ctx, &genidentity.SnapshotPayload{})
		if err != nil {
			return err
		}
		for _, account := range snapshot.Accounts {
			if account.ID != r.accountID {
				continue
			}
			emp["username"], emp["accountStatus"] = account.Username, account.Status
			if actor.CanPermanent("identity.roles.read") {
				roles := []string{}
				for _, role := range snapshot.Roles {
					if role.Status == "active" && slices.Contains(account.RoleIds, role.ID) {
						roles = append(roles, role.Name)
					}
				}
				emp["roles"] = roles
			}
		}
		return nil
	}
	if r.obsolete || r.status() != "ready" && r.stage != "confirmed" {
		return nil
	}
	s, err := p.authorize(ctx, provisionName)
	if err != nil || !s.all && s.actor != r.owner {
		emp["preflight"] = "access"
		return nil
	}
	w, err := p.writer(ctx, p.Core.Pool, r)
	if err != nil {
		emp["preflight"] = "configuration"
		return nil
	}
	dept, issue, err := identityapp.NewMemberTarget(ctx, p.Core.Pool, p.Core.Identity, w.CorpKey(), r.department, str(r.profile, "employeeNo"))
	if c.Code(err) == "forbidden" {
		emp["preflight"] = "access"
		return nil
	}
	if err != nil {
		return err
	}
	if integer(emp, "externalDepartment") == 0 {
		emp["externalDepartment"] = dept
	}
	emp["preflight"] = issue
	return nil
}
