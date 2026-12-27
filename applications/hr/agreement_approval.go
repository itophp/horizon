package hr

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
)

var agreementRoute = approvalRoute{"HR_AGREEMENT", "supervisor"}

func (p Plugin) agreementTemplate(ctx context.Context, in c.Input) (c.Output, error) {
	d, err := p.approvalDesign(ctx, agTemplate, integer(in, "hrManagerId"), lifecycleDesign)
	if err != nil {
		return c.Output{}, err
	}
	d["templateCode"], d["title"] = agreementRoute.code, "合同审批"
	return p.createApprovalTemplate(ctx, d, "hr.agreement.templatePrepared")
}

// Only the personnel and contract terms displayed in the approval preview
// are shared. Private remarks, original files and employee numbers stay in HR.
func (r agreement) terms() object {
	title := map[string]string{"sign": "合同新签", "renew": "合同续签", "amend": "合同变更", "terminate": "合同解除"}[r.kind]
	end := r.end
	if end == "" {
		end = "无固定到期日"
	}
	lines := []string{title, r.category, "签约主体　" + r.employer, "合同期限　" + r.start + " → " + end}
	return object{"caseNo": r.id, "employee": str(r.before, "name"), "department": str(r.before, "department"),
		"supervisor": str(r.before, "supervisor"), "job": str(r.before, "job"), "effectiveDate": r.effectiveDate, "changeSummary": strings.Join(lines, "\n")}
}

func (r agreement) previewable() error {
	if r.outdated() {
		return c.Invalid("hrLifeEmployeeChanged", "id", "")
	}
	return r.canPreview()
}

func (p Plugin) previewAgreement(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, p.Core.Pool, agPreview, in, false)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.previewable(); err != nil {
		return c.Output{}, err
	}
	binding, err := p.previewApproval(ctx, r.record, integer(in, "applicantDepartmentId"), integer(r.before, "supervisorId"), r.terms(), agreementRoute)
	if err != nil {
		return c.Output{}, err
	}
	data, err := p.child(ctx, agStore, c.Input{"id": r.id, "revision": r.revision, "binding": binding})
	if err != nil {
		return c.Output{}, err
	}
	return agreementAck(r.id, integer(data, "revision"), "hr.agreement.previewed"), nil
}

func (p Plugin) storeAgreementPreview(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, tx, agPreview, in, true)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.previewable(); err != nil {
		return c.Output{}, err
	}
	if r.stage == "submitted" {
		r.log = object{"previousApproval": r.publicApproval()}
	}
	r.stage, r.approval = "preview", in["binding"].(object)
	return r.saveAgreement(ctx, tx, "hr.agreement.previewBound")
}

func (p Plugin) submitAgreement(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, p.Core.Pool, agSubmit, in, false)
	if err != nil {
		return c.Output{}, err
	}
	rev, err := p.submitApproval(ctx, in, r.record, agReserve, agRelease)
	if err != nil {
		return c.Output{}, err
	}
	return agreementAck(r.id, rev, "hr.agreement.submissionChecked"), nil
}

func (p Plugin) reserveAgreement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, tx, agSubmit, in, true)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage != "preview" || integer(r.approval, "applicantId") != r.actor || str(r.approval, "previewId") != str(in, "previewId") {
		return c.Output{}, c.Problem("conflict")
	}
	if r.outdated() {
		return c.Output{}, c.Invalid("hrLifeEmployeeChanged", "id", "")
	}
	if err = agreementRoute.verify(r.approval, integer(r.before, "supervisorId")); err != nil {
		return c.Output{}, err
	}
	if !r.matchesApproval(r.terms()) {
		return c.Output{}, c.Invalid("hrLifeRouteChanged", "previewId", "")
	}
	r.approval["submissionKey"] = str(in, "submissionKey")
	r.approval["submittedAt"] = time.Now().UTC().Format(time.RFC3339)
	r.stage = "submitted"
	return r.saveAgreement(ctx, tx, "hr.agreement.reserved")
}

func (p Plugin) releaseAgreement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, tx, agSubmit, in, true)
	if err != nil {
		return c.Output{}, err
	}
	if err = r.checkUnclaimed(ctx, tx, in); err != nil {
		return c.Output{}, err
	}
	r.log = object{"previousApproval": r.publicApproval()}
	r.stage, r.approval = "draft", object{}
	return r.saveAgreement(ctx, tx, "hr.agreement.released")
}

func (r agreement) confirmable(today, signed string) error {
	if r.status() != "ready" {
		return c.Invalid("hrApprovalRequired", "id", "")
	}
	if r.outdated() {
		return c.Invalid("hrLifeEmployeeChanged", "id", "")
	}
	if r.effectiveDate > today {
		return c.Invalid("hrEffectiveDate", "effectiveDate", "")
	}
	if signed > today {
		return c.Invalid("hrAgreementDates", "signedDate", "")
	}
	return agreementRoute.verify(r.approval, integer(r.before, "supervisorId"))
}

func (p Plugin) applyAgreement(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, p.Core.Pool, agApply, in, false)
	if err != nil {
		return c.Output{}, err
	}
	today, err := p.today(ctx, r.tenant)
	if err != nil {
		return c.Output{}, err
	}
	signed := str(in, "signedDate")
	if err = r.confirmable(today, signed); err != nil {
		return c.Output{}, err
	}
	if err = p.verifyLiveApproval(ctx, r.record, r.terms()); err != nil {
		return c.Output{}, err
	}
	data, err := p.child(ctx, agRecord, c.Input{"id": r.id, "revision": r.revision, "instance": r.instance, "sequence": r.sequence, "signedDate": signed})
	if err != nil {
		return c.Output{}, err
	}
	return agreementAck(r.id, integer(data, "revision"), "hr.agreement.confirmed"), nil
}

func (p Plugin) recordAgreement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, tx, agApply, in, true)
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
	r.signed = str(in, "signedDate")
	if err = r.confirmable(today, r.signed); err != nil {
		return c.Output{}, err
	}
	if err = r.lockApproval(ctx, tx, r.terms()); err != nil {
		return c.Output{}, err
	}
	if r.previous != "" {
		// Re-read after the employee lock: a competing successor might have
		// committed while this transaction waited.
		var current bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_agreements a WHERE a.tenant_id=$1 AND a.employee_id=$2 AND a.id=$3 AND `+agreementCurrent+`)`, r.tenant, r.employeeID, r.previous).Scan(&current)
		if err != nil {
			return c.Output{}, err
		}
		if !current {
			return c.Output{}, c.Problem("conflict")
		}
	}
	if r.kind == "terminate" {
		r.terminated = r.effectiveDate
	}
	r.stage = "applied"
	r.log = object{"instance": r.instance, "sequence": r.sequence, "signedDate": r.signed}
	return r.saveAgreement(ctx, tx, "hr.agreement.applied")
}
