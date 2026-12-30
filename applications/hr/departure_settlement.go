package hr

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type departureSettlement struct {
	staffChange
	version, preparer int64
	state, basis      string
	sheet             settlementSheet
	payments          []object
	logEntries        []object
	source            settlementSource
}

func (s departureSettlement) canEdit() bool {
	return s.stage != "applied" && s.state != "pending"
}

func (p Plugin) settlement(ctx context.Context, db dbgen.DBTX, action string, in c.Input) (departureSettlement, error) {
	tx, writing := db.(pgx.Tx)
	r, err := p.loadChange(ctx, db, action, str(in, "id"), writing)
	s := departureSettlement{staffChange: r, state: "draft", payments: []object{}, logEntries: []object{}}
	if err != nil {
		return s, err
	}
	if r.kind != "departure" || (r.stage != "applied" && (r.status() != "ready" || r.employeeRevision != r.currentRevision || r.employeeStatus == "departed")) {
		return s, c.Invalid("hrSettlementState", "id", "")
	}
	if writing && r.stage != "applied" {
		if err = r.lockChangeDecision(ctx, tx); err != nil {
			return s, err
		}
	}
	err = db.QueryRow(ctx, `SELECT revision,prepared_by,stage,basis,sheet,payments,history
        FROM hr_departure_settlements WHERE tenant_id=$1 AND change_id=$2`, r.tenant, r.id).Scan(&s.version, &s.preparer, &s.state, &s.basis, &s.sheet, &s.payments, &s.logEntries)
	if errors.Is(err, pgx.ErrNoRows) && r.stage != "applied" {
		s.sheet.Form = settlementForm{Cutoff: r.settlementCutoff(), Lines: []settlementLine{}}
	} else if err != nil {
		return s, readError(err)
	}
	if writing && s.version != integer(in, "revision") {
		return s, c.Problem("conflict")
	}
	if r.stage == "applied" {
		// Payment receipts after departure refer to the approved snapshot,
		// even when subsequent payroll corrections have superseded its basis.
		s.source = settlementSource{Stamp: s.basis, Rates: s.sheet.Rates}
		err = db.QueryRow(ctx, `SELECT coalesce(e.account_id,0) FROM hr_employees e WHERE `+staffScope+` AND e.id=$5`, r.tenant, r.all, r.actor, r.org, r.employeeID).Scan(&s.source.Account)
	} else {
		s.source, err = settlementSourceFor(ctx, db, r, s.sheet.Form)
	}
	if err != nil {
		return s, err
	}
	if err = s.authorizeRates(ctx, db); err != nil {
		return s, err
	}
	if s.state != "draft" && s.state != "returned" && s.source.Stamp != s.basis {
		s.state = "stale"
	}
	return s, nil
}

func (p Plugin) getSettlement(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.settlement(ctx, p.Core.Pool, settlementGetName, in)
	if err != nil {
		return c.Output{}, err
	}
	f := s.sheet.Form
	gross, deduction, err := f.totals(false)
	if err != nil {
		return c.Output{}, err
	}
	paid, err := paidTotal(s.payments)
	if err != nil {
		return c.Output{}, err
	}
	net := gross - deduction
	if net < paid-math.MaxInt64 {
		return c.Output{}, c.Invalid("hrSettlementAmount", "amount", "")
	}
	salaries := []object{}
	for _, v := range s.source.Rates {
		if v.SalaryID != 0 {
			salaries = append(salaries, object{"payer": v.Payer, "day": v.Day, "basis": v.Basis, "standard": v.Standard, "plan": v.Plan})
		}
	}
	display := settlementSheet{Form: f, Rates: s.source.Rates}
	trial, err := display.trial()
	if err != nil {
		return c.Output{}, err
	}
	history, adjustments := []object{}, []object{}
	for _, v := range s.logEntries {
		if v["action"] == "adjust" {
			adjustments = append(adjustments, v["voucher"].(object))
		}
		history = append(history, object{"actor": v["actor"], "at": v["at"], "action": v["action"], "note": v["note"]})
	}
	return c.Output{Data: object{"id": s.id, "revision": s.version, "stage": s.state, "own": s.actor == s.preparer,
		"canEdit": s.canEdit(), "canPay": s.state == "approved" && net > paid,
		"basis": s.source.Stamp, "start": f.Start, "cutoff": f.Cutoff, "differenceReason": f.DifferenceReason,
		"attendance": f.Attendance, "days": f.Days, "minutes": f.Minutes, "fullDays": f.FullDays, "note": f.Note,
		"lines": f.Lines, "salaries": salaries, "trial": trial, "history": history, "reviewNote": s.sheet.ReviewNote,
		"gross": payAmount(gross), "deduction": payAmount(deduction), "net": payAmount(net), "paid": payAmount(paid),
		"due": payAmount(net - paid), "payments": s.payments, "adjustments": adjustments}}, nil
}

func (p Plugin) saveSettlement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.settlement(ctx, tx, settlementSaveName, in)
	if err != nil {
		return c.Output{}, err
	}
	if !s.canEdit() {
		return c.Output{}, c.Invalid("hrSettlementState", "id", "")
	}
	if str(in, "basis") != s.source.Stamp {
		return c.Output{}, c.Invalid("hrSettlementBasis", "basis", "")
	}
	submit := in["submit"] == true
	var f settlementForm
	if err = c.Bind(in, &f); err != nil {
		return c.Output{}, err
	}
	if err = f.period(s.settlementCutoff(), submit); err != nil {
		return c.Output{}, err
	}
	if f.Start != s.sheet.Form.Start || f.Cutoff != s.sheet.Form.Cutoff {
		s.source, err = settlementSourceFor(ctx, tx, s.staffChange, f)
		if err != nil {
			return c.Output{}, err
		}
		if err = s.authorizeRates(ctx, tx); err != nil {
			return c.Output{}, err
		}
	}
	if err = f.evidence(s.source.Rates, submit); err != nil {
		return c.Output{}, err
	}
	if _, _, err = f.totals(submit); err != nil {
		return c.Output{}, err
	}
	s.sheet = settlementSheet{Form: f, Rates: s.source.Rates, PayerIDs: s.sheet.PayerIDs}
	if _, err = s.sheet.trial(); err != nil {
		return c.Output{}, err
	}
	s.preparer, s.basis, s.state = s.actor, s.source.Stamp, "draft"
	action := "draft"
	if submit {
		s.state, action = "pending", "submit"
	}
	return s.write(ctx, tx, "hr.settlement.saved", action, f.Note, nil)
}

func (p Plugin) reviewSettlement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.settlement(ctx, tx, settlementReviewName, in)
	if err != nil {
		return c.Output{}, err
	}
	if s.state == "stale" {
		return c.Output{}, c.Invalid("hrSettlementBasis", "id", "")
	}
	if s.stage == "applied" || s.state != "pending" {
		return c.Output{}, c.Invalid("hrSettlementState", "id", "")
	}
	if s.preparer == s.actor {
		return c.Output{}, c.Invalid("hrSettlementReview", "id", "")
	}
	s.sheet.ReviewNote = str(in, "note")
	action := "approve"
	s.state = "approved"
	if in["approve"] != true {
		if s.sheet.ReviewNote == "" {
			return c.Output{}, c.Invalid("required", "note", "")
		}
		action, s.state = "return", "returned"
	}
	return s.write(ctx, tx, "hr.settlement.reviewed", action, s.sheet.ReviewNote, nil)
}

func (p Plugin) paySettlement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.recordVoucher(ctx, tx, settlementPayName, in)
}

func (p Plugin) adjustSettlement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	return p.recordVoucher(ctx, tx, settlementAdjustName, in)
}

func (p Plugin) recordVoucher(ctx context.Context, tx pgx.Tx, action string, in c.Input) (c.Output, error) {
	s, err := p.settlement(ctx, tx, action, in)
	if err != nil {
		return c.Output{}, err
	}
	if s.state != "approved" || action == settlementAdjustName && s.stage != "applied" {
		return c.Output{}, c.Invalid("hrSettlementState", "id", "")
	}
	ref := strings.TrimSpace(str(in, "reference"))
	if ref == "" {
		return c.Output{}, c.Invalid("required", "reference", "")
	}
	for _, item := range s.payments {
		if str(item, "reference") == ref {
			return c.Output{}, c.Invalid("hrSettlementReceipt", "reference", "")
		}
	}
	for _, item := range s.logEntries {
		if item["action"] == "adjust" && item["note"] == ref {
			return c.Output{}, c.Invalid("hrSettlementReceipt", "reference", "")
		}
	}
	amount, ok := payCents(str(in, "amount"))
	if !ok || amount == 0 {
		return c.Output{}, c.Invalid("hrSettlementAmount", "amount", "")
	}
	receipt := object{"day": str(in, "day"), "amount": payAmount(amount), "reference": ref}
	if action == settlementAdjustName {
		note := strings.TrimSpace(str(in, "note"))
		if note == "" {
			return c.Output{}, c.Invalid("required", "note", "")
		}
		receipt["kind"], receipt["note"] = str(in, "kind"), note
		return s.write(ctx, tx, "hr.settlement.adjusted", "adjust", ref, receipt)
	}
	gross, deduction, err := s.sheet.Form.totals(true)
	if err != nil {
		return c.Output{}, err
	}
	paid, err := paidTotal(s.payments)
	if err != nil {
		return c.Output{}, err
	}
	if paid > gross-deduction || amount > gross-deduction-paid {
		return c.Output{}, c.Invalid("hrSettlementAmount", "amount", "")
	}
	return s.write(ctx, tx, "hr.settlement.paid", "pay", ref, receipt)
}

func (s departureSettlement) write(ctx context.Context, tx pgx.Tx, event, action, note string, receipt object) (c.Output, error) {
	principal, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	item := object{"action": action, "at": now, "actor": principal.Account.FullName, "actorId": s.actor, "revision": s.version + 1, "note": note}
	if receipt != nil {
		receipt["actor"], receipt["at"] = principal.Account.FullName, now
		if action == "adjust" {
			// Separate vouchers are immutable history. Never change the reviewed
			// sheet, balance or employment state to reflect a later correction.
			item["voucher"] = receipt
		} else {
			s.payments = append(s.payments, receipt)
		}
	} else {
		// Preserve the old submitted version in history. Changing a settlement
		// invalidates any already-open confirmation, recording a payment does not.
		item["sheet"], item["basis"] = s.sheet, s.basis
		tag, err := tx.Exec(ctx, `UPDATE hr_changes x SET revision=x.revision+1,updated_at=now()
             FROM hr_employees e WHERE `+staffScope+` AND x.tenant_id=e.tenant_id AND x.employee_id=e.id
             AND x.id=$5 AND x.revision=$6 AND x.kind='departure' AND x.stage='submitted'`, s.tenant, s.all, s.actor, s.org, s.id, s.revision)
		if err != nil {
			return c.Output{}, err
		}
		if tag.RowsAffected() != 1 {
			return c.Output{}, c.Problem("conflict")
		}
	}
	var revised int64
	err = tx.QueryRow(ctx, `INSERT INTO hr_departure_settlements AS ds
        (tenant_id,change_id,stage,revision,prepared_by,basis,sheet,payments,history)
        SELECT e.tenant_id,x.id,$6,1,$7,$8,$9,$10,jsonb_build_array($11::jsonb)
        FROM hr_changes x JOIN hr_employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id
        WHERE `+staffScope+` AND x.id=$5 AND x.kind='departure'
        ON CONFLICT(change_id) DO UPDATE SET stage=excluded.stage,revision=ds.revision+1,prepared_by=excluded.prepared_by,
          basis=excluded.basis,sheet=excluded.sheet,payments=excluded.payments,history=ds.history||excluded.history,updated_at=now()
        WHERE ds.tenant_id=excluded.tenant_id AND ds.revision=$12 RETURNING revision`,
		s.tenant, s.all, s.actor, s.org, s.id, s.state, s.preparer, s.basis, s.sheet, s.payments, item, s.version).Scan(&revised)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	out := changed(s.id, revised, event)
	out.Events[0].AggregateType = settlementEntity
	return out, nil
}
