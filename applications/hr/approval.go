package hr

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	identityapp "horizon/applications/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

//go:embed templates/onboarding.json
var designJSON []byte

const templateCode = "HR_ONBOARDING"

func (p Plugin) approvalEntries() []registry.Entry {
	return []registry.Entry{
		composite(entry(templateName, "Create the onboarding approval template draft", "template", c.Object(fields{"hrManagerId": number()}, "hrManagerId"), c.Object(fields{"templateCode": c.Text(), "revision": number()}, "templateCode", "revision"), c.Handler{Execute: p.template}, "hr.template.prepared")),
		composite(entry(previewName, "Preview the hiring department and HR approval route", "write", changeInput(fields{"applicantDepartmentId": number()}, "applicantDepartmentId"), ack(), c.Handler{Execute: p.preview}, "hr.onboarding.previewed")),
		private(entry(storePreviewName, "Bind a verified approval preview", "write", changeInput(fields{"binding": c.ConfidentialField(c.FreeObject())}, "binding"), ack(), c.Handler{ExecuteTx: p.storePreview}, "hr.onboarding.previewBound"), previewName),
		humanDecision(composite(entry(submitName, "Submit the current onboarding approval round", "write", changeInput(fields{"previewId": caseKey()}, "previewId"), ack(), c.Handler{Execute: p.submit}, "hr.onboarding.submissionChecked"))),
		private(entry(reserveName, "Reserve one approval submission", "write", changeInput(fields{"previewId": caseKey(), "submissionKey": c.Text()}, "previewId", "submissionKey"), ack(), c.Handler{ExecuteTx: p.reserve}, "hr.onboarding.reserved"), submitName),
		private(entry(releaseName, "Release an unclaimed approval submission", "write", changeInput(fields{"submissionKey": c.Text()}, "submissionKey"), ack(), c.Handler{ExecuteTx: p.release}, "hr.onboarding.released"), submitName),
	}
}

func (p Plugin) template(ctx context.Context, in c.Input) (c.Output, error) {
	d, err := p.approvalDesign(ctx, templateName, integer(in, "hrManagerId"), designJSON)
	if err != nil {
		return c.Output{}, err
	}
	return p.createApprovalTemplate(ctx, d, "hr.template.prepared")
}

func (p Plugin) approvalDesign(ctx context.Context, action string, manager int64, source []byte) (object, error) {
	a, err := p.authorize(ctx, action)
	if err != nil {
		return nil, err
	}
	var org int64
	err = p.Core.Pool.QueryRow(ctx, `SELECT id FROM identity_organizations WHERE tenant_id=$1 AND status='active' AND ($2::bigint=0 OR id=$2)`, a.tenant, a.org).Scan(&org)
	if err != nil {
		return nil, readError(err)
	}
	refs, err := p.Core.Identity.ReferenceOptions(ctx, "accounts", "", manager)
	if err != nil {
		return nil, err
	}
	if len(refs) != 1 {
		return nil, c.Invalid("hrReference", "hrManagerId", "")
	}
	var d object
	if err = json.Unmarshal(source, &d); err != nil {
		return nil, err
	}
	d["organizationIds"] = []any{org}
	branch := array(d, "branches")[0].(object)
	branch["when"].(object)["organizationId"] = org
	array(branch, "nodes")[1].(object)["accountId"] = manager
	return d, nil
}

func (p Plugin) createApprovalTemplate(ctx context.Context, d object, event string) (c.Output, error) {
	data, err := p.child(ctx, "approval.template.create", c.Input{"design": d})
	if err != nil {
		return c.Output{}, err
	}
	code := str(d, "templateCode")
	return c.Output{Data: data, Events: []c.Event{{Type: event, AggregateType: "approval_template", AggregateID: code, Payload: object{"templateCode": code}}}}, nil
}

func (r record) values() object {
	v := object{"caseNo": r.id, "candidate": str(r.profile, "name"), "department": r.departmentLabel, "supervisor": r.supervisorLabel}
	for _, k := range []string{"job", "employment", "plannedDate", "probation", "contract", "note", "employer", "category"} {
		if value := str(r.profile, k); value != "" {
			v[k] = value
		}
	}
	if location := str(r.profile, "workplace"); location != "" {
		v["location"] = location
	}
	return v
}
func (r record) manager(ctx context.Context, db dbgen.DBTX) (int64, error) {
	ids, err := (identityapp.ParticipantDirectory{DB: db}).Responsible(ctx, r.organization, r.department, "department_manager")
	if err != nil {
		return 0, err
	}
	if len(ids) != 1 {
		return 0, c.Invalid("hrManagerMissing", "departmentId", "")
	}
	return ids[0], nil
}
func (p Plugin) preview(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.load(ctx, p.Core.Pool, previewName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	if (r.stage != "draft" && r.stage != "preview") || r.revision != integer(in, "revision") {
		return c.Output{}, c.Problem("conflict")
	}
	if err = required(r.profile, registration.ApprovalFields); err != nil {
		return c.Output{}, err
	}
	if r.departmentLabel == "" {
		return c.Output{}, c.Invalid("hrReference", "departmentId", "")
	}
	if r.supervisorLabel == "" {
		return c.Output{}, c.Invalid("hrReference", "supervisorId", "")
	}
	applicant := integer(in, "applicantDepartmentId")
	manager, err := r.manager(ctx, p.Core.Pool)
	if err != nil {
		return c.Output{}, err
	}
	binding, err := p.previewApproval(ctx, r, applicant, manager, r.values(), hiringRoute)
	if err != nil {
		return c.Output{}, err
	}
	data, err := p.child(ctx, storePreviewName, c.Input{"id": r.id, "revision": r.revision, "binding": binding})
	if err != nil {
		return c.Output{}, err
	}
	return changed(r.id, integer(data, "revision"), "hr.onboarding.previewed"), nil
}

type approvalRoute struct {
	code, firstNode string
}

var hiringRoute = approvalRoute{templateCode, "hiringManager"}

func (p Plugin) previewApproval(ctx context.Context, r record, applicant, manager int64, values object, route approvalRoute) (object, error) {
	catalog, err := p.invoke(ctx, "approval.template.available", c.Input{}, "")
	if err != nil {
		return nil, err
	}
	var selected object
	for _, raw := range array(catalog, "items") {
		item := raw.(object)
		if str(item, "templateCode") != route.code {
			continue
		}
		for _, opt := range array(item, "departments") {
			if integer(opt.(object), "id") == applicant {
				selected = item
			}
		}
	}
	if selected == nil {
		if route == hiringRoute {
			return nil, c.Invalid("hrTemplateUnavailable", "applicantDepartmentId", "")
		}
		return nil, c.Invalid("hrLifeTemplateUnavailable", "applicantDepartmentId", "")
	}
	if selected["needsAccountLink"] == true {
		return nil, c.Invalid("approvalIdentityPending", "applicantDepartmentId", "")
	}
	choice := object{"nodeId": route.firstNode, "accountIds": []any{manager}}
	draft, err := p.child(ctx, "approval.draft.save", c.Input{"templateCode": route.code, "version": selected["version"], "values": values, "departmentId": applicant, "approverChoices": []any{choice}})
	if err != nil {
		return nil, err
	}
	binding, err := p.child(ctx, "approval.instance.preview", c.Input{"draftId": draft["draftId"], "expectedRevision": draft["revision"], "departmentId": applicant})
	if err != nil {
		return nil, err
	}
	binding["applicantId"] = r.actor
	binding["values"] = values
	return binding, route.verify(binding, manager)
}

func (route approvalRoute) verify(binding object, manager int64) error {
	invalid := c.Invalid("hrLifeRouteChanged", "previewId", "")
	if route == hiringRoute {
		invalid = c.Invalid("hrRouteChanged", "previewId", "")
	}
	nodes := array(binding, "nodes")
	if str(binding, "templateCode") != route.code || len(nodes) != 2 || len(array(binding, "ccAccountIds")) != 0 {
		return invalid
	}
	for i, key := range []string{route.firstNode, "hrManager"} {
		node, ok := nodes[i].(object)
		if !ok || str(node, "nodeId") != key {
			return invalid
		}
		ids := array(node, "accountIds")
		if len(ids) != 1 || (i == 0 && integer(object{"id": ids[0]}, "id") != manager) {
			return invalid
		}
	}
	return nil
}
func (p Plugin) storePreview(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, previewName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage != "draft" && r.stage != "preview" {
		return c.Output{}, c.Problem("conflict")
	}
	if err = revokeSupplement(ctx, tx, r); err != nil {
		return c.Output{}, err
	}
	r.approval = in["binding"].(object)
	r.stage = "preview"
	return r.store(ctx, tx, "hr.onboarding.previewBound", object{"previewId": r.approval["previewId"]})
}
func (p Plugin) reserve(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, submitName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage != "preview" || integer(r.approval, "applicantId") != r.actor || str(in, "previewId") != str(r.approval, "previewId") {
		return c.Output{}, c.Problem("conflict")
	}
	manager, err := r.manager(ctx, tx)
	if err != nil {
		return c.Output{}, err
	}
	if err = hiringRoute.verify(r.approval, manager); err != nil {
		return c.Output{}, err
	}
	if err = p.checkReferences(ctx, tx, r.profile); err != nil {
		return c.Output{}, err
	}
	if !r.sameValues() {
		return c.Output{}, c.Invalid("hrRouteChanged", "previewId", "")
	}
	r.approval["submissionKey"] = str(in, "submissionKey")
	r.approval["submittedAt"] = time.Now().UTC().Format(time.RFC3339)
	r.stage = "submitted"
	return r.store(ctx, tx, "hr.onboarding.reserved", object{"previewId": r.approval["previewId"]})
}
func (r record) sameValues() bool {
	return r.matchesApproval(r.values())
}
func (r record) matchesApproval(values object) bool {
	v, ok := r.approval["values"].(object)
	return ok && c.Digest(v) == c.Digest(values)
}

func (p Plugin) submit(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.load(ctx, p.Core.Pool, submitName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	rev, err := p.submitApproval(ctx, in, r, reserveName, releaseName)
	if err != nil {
		return c.Output{}, err
	}
	return changed(r.id, rev, "hr.onboarding.submissionChecked"), nil
}

func (p Plugin) submitApproval(ctx context.Context, in c.Input, r record, reserveAction, releaseAction string) (int64, error) {
	key := gateway.ChildKey(ctx, "approval.instance.submit")
	reserved, err := p.child(ctx, reserveAction, c.Input{"id": r.id, "revision": in["revision"], "previewId": in["previewId"], "submissionKey": key})
	if err != nil {
		return 0, err
	}
	rev := integer(reserved, "revision")
	_, err = p.child(ctx, "approval.instance.submit", c.Input{"draftId": r.approval["draftId"], "expectedRevision": r.approval["expectedRevision"], "previewId": in["previewId"]})
	if err != nil {
		// A durable claim can already exist even if the caller timed out.
		// Only the absence of a claim permits editing, never a blind resubmission.
		_, releaseErr := p.child(context.WithoutCancel(ctx), releaseAction, c.Input{"id": r.id, "revision": rev, "submissionKey": key})
		if releaseErr != nil {
			return 0, errors.Join(err, releaseErr)
		}
		return 0, err
	}
	return rev, nil
}

func (p Plugin) release(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, submitName, in)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.checkUnclaimed(ctx, tx, in); err != nil {
		return c.Output{}, err
	}
	detail := object{"previousApproval": r.publicApproval()}
	r.stage = "draft"
	r.approval = object{}
	return r.store(ctx, tx, "hr.onboarding.released", detail)
}

func (r record) checkUnclaimed(ctx context.Context, tx pgx.Tx, in c.Input) error {
	if r.stage != "submitted" || r.actor != integer(r.approval, "applicantId") || r.approval["submissionKey"] != in["submissionKey"] {
		return c.Problem("conflict")
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM approval_submissions WHERE tenant_id=$1 AND request_id=$2)`, r.tenant, in["submissionKey"]).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return c.Invalid("hrCheckReceipt", "id", "")
	}
	return nil
}
