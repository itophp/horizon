package hr

import (
	"context"
	_ "embed"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

//go:embed templates/lifecycle.json
var lifecycleDesign []byte

const (
	lifeTemplateName     = "hr.lifecycle.template"
	lifePreviewName      = "hr.lifecycle.preview"
	lifeStorePreviewName = "hr.lifecycle.storePreview"
	lifeSubmitName       = "hr.lifecycle.submit"
	lifeReserveName      = "hr.lifecycle.reserve"
	lifeReleaseName      = "hr.lifecycle.release"
)

var changeTemplates = map[string]struct{ code, title string }{
	"regularization": {"HR_REGULARIZATION", "转正审批"},
	"transfer":       {"HR_TRANSFER", "人事异动审批"},
	"departure":      {"HR_DEPARTURE", "离职审批"},
}

func (p Plugin) lifecycleApprovalEntries() []registry.Entry {
	templateIn := c.Object(fields{"kind": c.Enum("regularization", "transfer", "departure"), "hrManagerId": number()}, "kind", "hrManagerId")
	templateOut := c.Object(fields{"templateCode": c.Text(), "revision": number()}, "templateCode", "revision")
	return []registry.Entry{
		composite(entry(lifeTemplateName, "Prepare a personnel change approval template", "template", templateIn, templateOut, c.Handler{Execute: p.lifeTemplate}, "hr.lifecycle.templatePrepared")),
		composite(entry(lifePreviewName, "Preview the current supervisor and HR approval route", "write", changeInput(fields{"applicantDepartmentId": number()}, "applicantDepartmentId"), ack(), c.Handler{Execute: p.lifePreview}, "hr.lifecycle.previewed")),
		private(entry(lifeStorePreviewName, "Bind the personnel change preview", "write", changeInput(fields{"binding": c.ConfidentialField(c.FreeObject())}, "binding"), ack(), c.Handler{ExecuteTx: p.lifeStorePreview}, "hr.lifecycle.previewBound"), lifePreviewName),
		humanDecision(composite(entry(lifeSubmitName, "Submit the previewed personnel change for approval", "write", changeInput(fields{"previewId": caseKey()}, "previewId"), ack(), c.Handler{Execute: p.lifeSubmit}, "hr.lifecycle.submissionChecked"))),
		private(entry(lifeReserveName, "Reserve one personnel change submission", "write", changeInput(fields{"previewId": caseKey(), "submissionKey": c.Text()}, "previewId", "submissionKey"), ack(), c.Handler{ExecuteTx: p.lifeReserve}, "hr.lifecycle.reserved"), lifeSubmitName),
		private(entry(lifeReleaseName, "Release an unclaimed personnel change submission", "write", changeInput(fields{"submissionKey": c.Text()}, "submissionKey"), ack(), c.Handler{ExecuteTx: p.lifeRelease}, "hr.lifecycle.released"), lifeSubmitName),
	}
}

func (p Plugin) lifeTemplate(ctx context.Context, in c.Input) (c.Output, error) {
	d, err := p.approvalDesign(ctx, lifeTemplateName, integer(in, "hrManagerId"), lifecycleDesign)
	if err != nil {
		return c.Output{}, err
	}
	spec := changeTemplates[str(in, "kind")]
	d["templateCode"], d["title"] = spec.code, spec.title
	return p.createApprovalTemplate(ctx, d, "hr.lifecycle.templatePrepared")
}

// Only business fields explicitly shown in the preview leave HR. Reviews, reasons,
// handover notes, identifiers used by IAM and the employee number stay local.
func (r staffChange) approvalValues() object {
	lines := []string{changeTemplates[r.kind].title}
	if typ := str(r.details, "type"); typ != "" {
		lines = append(lines, typ)
	}
	if r.kind == "transfer" {
		for _, field := range []struct{ key, label string }{
			{"department", "部门"}, {"job", "岗位"}, {"supervisor", "直属主管"}, {"grade", "职级"},
			{"workplace", "工作地点"}, {"employment", "用工形式"}, {"category", "人员类别"}, {"employer", "用工主体"},
		} {
			from, to := str(r.before, field.key), str(r.after, field.key)
			if from != to {
				lines = append(lines, field.label+"　"+from+" → "+to)
			} else if (field.key == "department" || field.key == "supervisor" || field.key == "job" || field.key == "grade") &&
				integer(r.before, field.key+"Id") != integer(r.after, field.key+"Id") {
				// A namesake is still a transfer. Keep directory identifiers private.
				lines = append(lines, field.label+"变更（同名）　"+from)
			}
		}
	}
	return object{
		"caseNo": r.id, "employee": str(r.before, "name"), "department": str(r.before, "department"),
		"job": str(r.before, "job"), "supervisor": str(r.before, "supervisor"),
		"effectiveDate": r.effectiveDate, "changeSummary": strings.Join(lines, "\n"),
	}
}

func (r staffChange) approvalRoute() approvalRoute {
	return approvalRoute{changeTemplates[r.kind].code, "supervisor"}
}

func (r staffChange) canPreview() error {
	switch r.status() {
	case "draft", "preview", "failed", "returned":
	default:
		return c.Problem("conflict")
	}
	if r.employeeRevision != r.currentRevision {
		return c.Invalid("hrLifeEmployeeChanged", "id", "")
	}
	if integer(r.before, "supervisorId") == 0 || str(r.before, "supervisor") == "" {
		return c.Invalid("hrReference", "supervisorId", "")
	}
	return nil
}

func lifeApprovalAck(id string, revision int64, event string) c.Output {
	out := changed(id, revision, event)
	out.Events[0].AggregateType = changeEntity
	return out
}

func (p Plugin) lifePreview(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.loadChange(ctx, p.Core.Pool, lifePreviewName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	if r.revision != integer(in, "revision") {
		return c.Output{}, c.Problem("conflict")
	}
	if err = r.canPreview(); err != nil {
		return c.Output{}, err
	}
	binding, err := p.previewApproval(ctx, r.record, integer(in, "applicantDepartmentId"), integer(r.before, "supervisorId"), r.approvalValues(), r.approvalRoute())
	if err != nil {
		return c.Output{}, err
	}
	data, err := p.child(ctx, lifeStorePreviewName, c.Input{"id": r.id, "revision": r.revision, "binding": binding})
	if err != nil {
		return c.Output{}, err
	}
	return lifeApprovalAck(r.id, integer(data, "revision"), "hr.lifecycle.previewed"), nil
}

func (p Plugin) lifeStorePreview(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.currentChange(ctx, tx, lifePreviewName, in)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.canPreview(); err != nil {
		return c.Output{}, err
	}
	if r.stage == "submitted" {
		r.log = object{"previousApproval": r.publicApproval()}
	}
	r.approval = in["binding"].(object)
	r.stage = "preview"
	return r.saveChange(ctx, tx, "hr.lifecycle.previewBound")
}

func (p Plugin) lifeSubmit(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.loadChange(ctx, p.Core.Pool, lifeSubmitName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	rev, err := p.submitApproval(ctx, in, r.record, lifeReserveName, lifeReleaseName)
	if err != nil {
		return c.Output{}, err
	}
	return lifeApprovalAck(r.id, rev, "hr.lifecycle.submissionChecked"), nil
}

func (p Plugin) lifeReserve(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.currentChange(ctx, tx, lifeSubmitName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage != "preview" || integer(r.approval, "applicantId") != r.actor || str(in, "previewId") != str(r.approval, "previewId") {
		return c.Output{}, c.Problem("conflict")
	}
	if r.employeeRevision != r.currentRevision {
		return c.Output{}, c.Invalid("hrLifeEmployeeChanged", "id", "")
	}
	if err = r.approvalRoute().verify(r.approval, integer(r.before, "supervisorId")); err != nil {
		return c.Output{}, err
	}
	if !r.matchesApproval(r.approvalValues()) {
		return c.Output{}, c.Invalid("hrLifeRouteChanged", "previewId", "")
	}
	r.approval["submissionKey"] = str(in, "submissionKey")
	r.approval["submittedAt"] = time.Now().UTC().Format(time.RFC3339)
	r.stage = "submitted"
	return r.saveChange(ctx, tx, "hr.lifecycle.reserved")
}

func (p Plugin) lifeRelease(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.currentChange(ctx, tx, lifeSubmitName, in)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.checkUnclaimed(ctx, tx, in); err != nil {
		return c.Output{}, err
	}
	r.log = object{"previousApproval": r.publicApproval()}
	r.stage = "draft"
	r.approval = object{}
	return r.saveChange(ctx, tx, "hr.lifecycle.released")
}

func (p Plugin) liveChangeApproved(ctx context.Context, r staffChange) error {
	if err := r.approvalRoute().verify(r.approval, integer(r.before, "supervisorId")); err != nil {
		return err
	}
	return p.verifyLiveApproval(ctx, r.record, r.approvalValues())
}

func (r staffChange) lockChangeDecision(ctx context.Context, tx pgx.Tx) error {
	return r.lockApproval(ctx, tx, r.approvalValues())
}
