package hr

import (
	"context"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/files"
	"horizon/internal/repository/dbgen"
)

// Self service never accepts an employee ID. A departed person may have a
// retained account; staff employment decisions do not administer IAM.
const signedByMe = `e.tenant_id=$1 AND e.account_id=$3 AND ($4::bigint=0 OR e.organization_id=$4)
 AND x.stage='applied' AND x.signed_date IS NOT NULL`

func (p Plugin) employeeAgreements(ctx context.Context, in c.Input) (c.Output, error) {
	e, err := p.staff(ctx, p.Core.Pool, agGet, in, false)
	if err != nil {
		return c.Output{}, err
	}
	return p.agreementVersions(ctx, e.access, e.id, false)
}

func (p Plugin) myAgreements(ctx context.Context, _ c.Input) (c.Output, error) {
	s, err := reviewer(ctx)
	if err != nil {
		return c.Output{}, err
	}
	return p.agreementVersions(ctx, s, 0, true)
}

func (p Plugin) agreementVersions(ctx context.Context, s access, id int64, mine bool) (c.Output, error) {
	today, err := p.today(ctx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	scope := staffScope + " AND e.id=$5"
	args := []any{s.tenant, s.all, s.actor, s.org}
	if mine {
		scope = signedByMe + " AND NOT $2::boolean"
	} else {
		args = append(args, id)
	}
	rows, err := p.Core.Pool.Query(ctx, agreementQuery+scope+" ORDER BY x.created_at DESC,x.id", args...)
	if err != nil {
		return c.Output{}, err
	}
	defer rows.Close()
	items := []object{}
	for rows.Next() {
		var r agreement
		if err = r.scanAgreement(rows); err != nil {
			return c.Output{}, err
		}
		items = append(items, r.view(today, mine))
	}
	if err = rows.Err(); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"items": items, "today": today}}, nil
}

func (r agreement) view(today string, mine bool) object {
	state := r.status()
	if r.stage == "applied" {
		switch {
		case r.historical:
			state = "history"
		case r.terminated != "":
			state = "terminated"
		case r.start > today:
			state = "upcoming"
		case r.end != "" && r.end < today:
			state = "expired"
		default:
			state = "active"
		}
	}
	item := object{"id": r.id, "agreementNo": r.code, "category": r.category, "employer": r.employer, "kind": r.kind, "status": state,
		"startDate": r.start, "endDate": r.end, "signedDate": r.signed, "terminatedOn": r.terminated, "effectiveDate": r.effectiveDate,
		"previousId": r.previous, "documents": r.documents}
	if !mine {
		item["revision"], item["approval"], item["note"] = r.revision, r.publicApproval(), r.note
		item["recoverable"] = r.recoverable
		item["stale"] = r.stage != "applied" && r.stage != "cancelled" && r.outdated()
	}
	return item
}

func (p Plugin) uploadAgreement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.loadAgreement(ctx, tx, agUpload, in, true)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage == "cancelled" {
		return c.Output{}, c.Invalid("hrAgreementState", "id", "")
	}
	id, cleanup, err := p.newHRFile(ctx, tx, in, r.actor, agreementEntity)
	if err != nil {
		return c.Output{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO hr_agreement_documents(tenant_id,agreement_id,file_id) VALUES($1,$2,$3)`, r.tenant, r.id, id)
	var out c.Output
	if err == nil {
		r.log = object{"fileId": id}
		out, err = r.saveAgreement(ctx, tx, "hr.agreement.uploaded")
	}
	if err != nil {
		return c.Output{}, errors.Join(err, cleanup(context.WithoutCancel(ctx)))
	}
	return out, nil
}

func (p Plugin) downloadAgreement(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, agDownload)
	if err != nil {
		return c.Output{}, err
	}
	return p.agreementOriginal(ctx, s, in, staffScope)
}

func (p Plugin) downloadMyAgreement(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := reviewer(ctx)
	if err != nil {
		return c.Output{}, err
	}
	return p.agreementOriginal(ctx, s, in, signedByMe+" AND NOT $2::boolean")
}

func (p Plugin) agreementOriginal(ctx context.Context, s access, in c.Input, scope string) (c.Output, error) {
	store, ok := p.Core.Logos.(*files.Service)
	if !ok {
		return c.Output{}, c.Problem("unavailable")
	}
	id := integer(in, "fileId")
	var owner int64
	err := p.Core.Pool.QueryRow(ctx, `SELECT f.owner_id `+agreementEmployee+`
 JOIN hr_agreement_documents d ON d.tenant_id=x.tenant_id AND d.agreement_id=x.id
 JOIN gov_files f ON f.tenant_id=d.tenant_id AND f.id=d.file_id
 WHERE `+scope+` AND x.id=$5 AND d.file_id=$6 AND f.purpose='hr_agreement' AND f.deleted_at IS NULL`,
		s.tenant, s.all, s.actor, s.org, str(in, "id"), id).Scan(&owner)
	if err != nil {
		return c.Output{}, readError(err)
	}
	row, err := dbgen.New(p.Core.Pool).GovOwnedFileByPurpose(ctx, dbgen.GovOwnedFileByPurposeParams{TenantID: s.tenant, OwnerID: owner, ID: id, Purpose: agreementEntity})
	if err != nil {
		return c.Output{}, readError(err)
	}
	data, err := store.ReadBound(ctx, s.tenant, dbgen.GovFileRow(row))
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"name": row.Name, "mime": row.Mime, "content": base64.StdEncoding.EncodeToString(data)}}, nil
}
