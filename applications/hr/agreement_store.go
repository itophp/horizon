package hr

import (
	"context"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

type agreement struct {
	staffChange
	previous, code, category, employer, start, end, signed, terminated, note string
	historical, replaced                                                     bool
	documents                                                                []object
}

const agreementCurrent = `a.stage='applied' AND NOT EXISTS
 (SELECT 1 FROM hr_agreements n WHERE n.tenant_id=a.tenant_id AND n.previous_id=a.id AND n.stage='applied')`
const agreementEmployee = ` FROM hr_agreements x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id `
const agreementHistory = `EXISTS (SELECT 1 FROM hr_agreements n WHERE n.tenant_id=x.tenant_id AND n.previous_id=x.id AND n.stage='applied')`
const agreementQuery = `SELECT x.id,x.employee_id,x.revision,x.stage,x.kind,x.assignment_revision,e.assignment_revision,
 e.status,e.organization_id,x.effective_date::text,COALESCE(x.previous_id,''),x.agreement_no,x.category,x.employer,
 x.start_date::text,COALESCE(x.end_date::text,''),COALESCE(x.signed_date::text,''),COALESCE(x.terminated_on::text,''),
 x.note,x.assignment,x.approval,` + outcome + `,` + agreementHistory + `,
 EXISTS (SELECT 1 FROM hr_agreements n WHERE n.tenant_id=x.tenant_id AND n.previous_id=x.previous_id
  AND n.stage='applied' AND n.id<>x.id),
 x.stage='submitted' AND s.request_id IS NULL AND EXISTS (
  SELECT 1 FROM approval_drafts d WHERE d.tenant_id=x.tenant_id AND d.owner_id=$3 AND d.id=x.approval->>'draftId'
  AND d.owner_id=(x.approval->>'applicantId')::bigint AND d.revision>(x.approval->>'expectedRevision')::bigint),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',f.id,'name',f.name) ORDER BY d.id)
  FROM hr_agreement_documents d JOIN gov_files f ON f.tenant_id=d.tenant_id AND f.id=d.file_id
  WHERE d.tenant_id=x.tenant_id AND d.agreement_id=x.id AND f.purpose='hr_agreement' AND f.deleted_at IS NULL),'[]'::jsonb)
 ` + agreementEmployee + changeApprovalJoin + " WHERE "

func (r *agreement) scanAgreement(row pgx.Row) error {
	return readError(row.Scan(&r.id, &r.employeeID, &r.revision, &r.stage, &r.kind, &r.employeeRevision,
		&r.currentRevision, &r.employeeStatus, &r.organization, &r.effectiveDate, &r.previous, &r.code, &r.category, &r.employer,
		&r.start, &r.end, &r.signed, &r.terminated, &r.note, &r.before, &r.approval,
		&r.instance, &r.submission, &r.syncStatus, &r.business, &r.sequence, &r.external, &r.reason,
		&r.historical, &r.replaced, &r.recoverable, &r.documents))
}

func (p Plugin) loadAgreement(ctx context.Context, db dbgen.DBTX, action string, in c.Input, lock bool) (agreement, error) {
	var r agreement
	scope, err := p.authorize(ctx, action)
	if err != nil {
		return r, err
	}
	r.access = scope
	q := agreementQuery + staffScope + " AND x.id=$5"
	if lock {
		q += " FOR UPDATE OF e,x"
	}
	err = r.scanAgreement(db.QueryRow(ctx, q, r.tenant, r.all, r.actor, r.org, str(in, "id")))
	if err == nil && r.revision != integer(in, "revision") {
		return r, c.Problem("conflict")
	}
	return r, err
}

func (r agreement) outdated() bool {
	return r.employeeRevision != r.currentRevision || r.replaced || (r.employeeStatus == "departed" && r.kind != "terminate")
}

func agreementAck(id string, rev int64, event string) c.Output {
	out := changed(id, rev, event)
	out.Events[0].AggregateType = agreementEntity
	return out
}

func (r agreement) saveAgreement(ctx context.Context, tx pgx.Tx, event string) (c.Output, error) {
	log := object{"event": event, "actorId": r.actor, "at": time.Now().UTC().Format(time.RFC3339), "revision": r.revision + 1}
	if r.log != nil {
		log["detail"] = r.log
	}
	var rev int64
	err := tx.QueryRow(ctx, `UPDATE hr_agreements x SET revision=x.revision+1,stage=$7,approval=$8,
 signed_date=NULLIF($9,'')::date,terminated_on=NULLIF($10,'')::date,history=x.history||jsonb_build_array($11::jsonb)
 FROM hr_employees e WHERE `+staffScope+` AND x.tenant_id=e.tenant_id AND x.employee_id=e.id AND x.id=$5 AND x.revision=$6
 RETURNING x.revision`, r.tenant, r.all, r.actor, r.org, r.id, r.revision, r.stage, r.approval, r.signed, r.terminated, log).Scan(&rev)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return agreementAck(r.id, rev, event), nil
}

func (p Plugin) requestAgreement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	e, err := p.staff(ctx, tx, agRequest, in, true)
	if err != nil {
		return c.Output{}, err
	}
	r := agreement{previous: str(in, "previousId"), code: str(in, "agreementNo"), category: str(in, "category"),
		employer: str(in, "employer"), start: str(in, "startDate"), end: str(in, "endDate"), note: str(in, "note")}
	r.kind, r.effectiveDate = str(in, "kind"), str(in, "effectiveDate")
	if (r.kind == "sign") != (r.previous == "") || (e.status == "departed" && r.kind != "terminate") {
		return c.Output{}, c.Invalid("hrAgreementState", "kind", "")
	}
	if r.previous != "" {
		var code, category, employer, start, end string
		err = tx.QueryRow(ctx, `SELECT a.agreement_no,a.category,a.employer,a.start_date::text,COALESCE(a.end_date::text,'')
 FROM hr_agreements a WHERE a.tenant_id=$1 AND a.employee_id=$2 AND a.id=$3 AND a.terminated_on IS NULL AND `+agreementCurrent,
			e.tenant, e.id, r.previous).Scan(&code, &category, &employer, &start, &end)
		if err != nil {
			return c.Output{}, readError(err)
		}
		if r.kind == "terminate" {
			r.code, r.category, r.employer, r.start, r.end = code, category, employer, start, end
		}
	}
	if err = r.checkDates(); err != nil {
		return c.Output{}, err
	}
	r.before = maps.Clone(e.assignment)
	r.before["department"], r.before["supervisor"] = e.department, e.supervisor
	err = tx.QueryRow(ctx, `INSERT INTO hr_agreements (tenant_id,employee_id,previous_id,owner_id,assignment_revision,
 kind,agreement_no,category,employer,start_date,end_date,effective_date,note,assignment)
 SELECT e.tenant_id,e.id,NULLIF($6,''),$3,e.assignment_revision,$7,$8,$9,$10,$11::text::date,
 NULLIF($12,'')::date,$13::text::date,$14,$15 FROM hr_employees e WHERE `+staffScope+` AND e.id=$5 RETURNING id,revision`,
		e.tenant, e.all, e.actor, e.org, e.id, r.previous, r.kind, r.code, r.category, r.employer, r.start, r.end, r.effectiveDate, r.note, r.before).Scan(&r.id, &r.revision)
	if err != nil {
		return c.Output{}, readError(err)
	}
	return agreementAck(r.id, r.revision, "hr.agreement.requested"), nil
}

func (r agreement) checkDates() error {
	for _, v := range []struct{ key, value string }{{"agreementNo", r.code}, {"category", r.category}, {"employer", r.employer}, {"startDate", r.start}} {
		if v.value == "" {
			return c.Invalid("required", v.key, "")
		}
	}
	if r.end != "" && r.end < r.start {
		return c.Invalid("hrAgreementDates", "endDate", "")
	}
	if r.kind == "terminate" && r.effectiveDate < r.start {
		return c.Invalid("hrAgreementDates", "effectiveDate", "")
	}
	return nil
}

func (p Plugin) cancelAgreement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, tx, agCancel, in, true)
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
		if !r.outdated() {
			return c.Output{}, c.Problem("conflict")
		}
	default:
		return c.Output{}, c.Problem("conflict")
	}
	r.stage = "cancelled"
	return r.saveAgreement(ctx, tx, "hr.agreement.cancelled")
}
