//go:build integration

package tests

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestHRDepartureSettlement(t *testing.T) {
	f := newAttendanceV2(t)
	employee := insertHRStaff(t, f)
	const since = "2026-03-07"
	reviewer := f.account(t, "separation-review", "hr.payPlan.review", "hr.salary.get", "hr.salary.review", "hr.settlement.get", "hr.settlement.review")
	payer, err := strconv.ParseInt(f.run(t, "hr.payer.create", hrObj{"code": "SET", "name": "Staff payroll"})["id"].(string), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	grant := func(actor projectActor, allow bool) {
		t.Helper()
		f.run(t, "hr.payer.authorize", hrObj{"payerId": payer, "accountId": actor.id, "granted": allow})
	}
	grant(f.root, true)
	grant(reviewer, true)
	link := f.run(t, "hr.payer.assign", hrObj{"payerId": payer, "day": since, "employeeNos": []any{"EMP-100"}})["id"]
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, employee, since), "monthly"))
	createEffectivePlan(t, f, reviewer, payer, since, "monthly")
	f.run(t, "hr.salary.import", hrObj{"payerId": payer, "rows": []any{hrObj{"employeeNo": "EMP-100", "planCode": "monthly", "version": 1, "standard": "6200.00", "fixed": []any{}, "day": since, "reason": "initial"}}})
	version := f.run(t, "hr.salary.get", hrObj{"id": link})["history"].([]any)[0].(hrObj)["id"]
	f.ok(t, reviewer, "hr.salary.review", hrObj{"id": version, "revision": 1, "approve": true, "note": "checked"})
	f.run(t, "hr.salary.apply", hrObj{"id": version, "revision": 2})
	change := approvedDeparture(t, f, employee)
	get := hrObj{"id": change}
	detail := func() hrObj { t.Helper(); return f.run(t, "hr.settlement.get", get) }
	fail := func(actor projectActor, action string, in hrObj) {
		t.Helper()
		if _, err := f.call(t, actor, "hr."+action, in); err == nil {
			t.Fatalf("unexpected success %s", action)
		}
	}
	if _, err := f.callWith(t, f.root, "hr.settlement.get", get, "agent-settlement", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatalf("agent reached private salary data: %v", err)
	}
	draft := detail()
	if draft["revision"] != float64(0) || draft["stage"] != "draft" || draft["cutoff"] != "2026-04-14" || len(draft["salaries"].([]any)) != 1 {
		t.Fatal("approved departure did not expose one draft")
	}
	line := func(kind, amount string) hrObj {
		return hrObj{"kind": kind, "name": kind, "amount": amount, "quantity": "", "unitPrice": "", "period": "2026-04", "source": "reviewed statement"}
	}
	submit := hrObj{"id": change, "revision": 0, "basis": draft["basis"], "submit": true, "start": "2026-04-01", "cutoff": "2026-04-14", "differenceReason": "", "attendance": "signed attendance", "days": "10", "fullDays": "20", "minutes": "", "note": "private settlement", "lines": []any{line("earning", "3100.00"), line("deduction", "100.01"), line("expense", "123.45"), line("loan", "543.21")}}
	submitted := f.run(t, "hr.settlement.save", submit)
	fail(f.root, "settlement.save", submit)
	pending := detail()
	if pending["trial"] != "3100.00" || pending["gross"] != "3100.00" || pending["net"] != "2999.99" || pending["stage"] != "pending" {
		t.Fatal("trial or separation of reimbursements and loans is incorrect")
	}
	decision := hrObj{"id": change, "revision": submitted["revision"], "approve": true, "note": "confirmed"}
	fail(f.root, "settlement.review", decision)
	grant(reviewer, false)
	fail(reviewer, "settlement.get", get)
	fail(reviewer, "settlement.review", decision)
	grant(reviewer, true)
	f.ok(t, reviewer, "hr.settlement.review", decision)
	if detail()["stage"] != "approved" {
		t.Fatal("review did not approve settlement")
	}
	before := employeeChange(t, f, employee, change)
	raw, err := json.Marshal(before)
	if err != nil || strings.Contains(string(raw), "private settlement") || strings.Contains(string(raw), "2999.99") {
		t.Fatal("HR change exposed settlement notes or amount")
	}

	// A subsequent accepted recognition changes the basis independently of
	// the personnel record, invalidating even a previously approved bill.
	_, err = f.pool.Exec(t.Context(), `INSERT INTO attendance_recognitions
      (tenant_id,organization_id,employee_id,day,revision,basis,pay_type,attendance,holiday_work,minutes,holiday_minutes,reason,created_by)
      SELECT tenant_id,organization_id,id,'2026-04-07',1,'updated','monthly','full','none',0,0,'late correction',$2
      FROM hr_employees WHERE tenant_id='tenant-a' AND id::text=$1`, employee, f.root.id)
	if err != nil {
		t.Fatal(err)
	}
	amended := detail()
	if amended["stage"] != "stale" || employeeChange(t, f, employee, change)["settlementStage"] != "stale" {
		t.Fatal("attendance correction did not invalidate prior review")
	}
	fail(f.root, "lifecycle.apply", hrObj{"id": change, "revision": before["revision"]})
	submit["revision"], submit["basis"], submit["attendance"] = amended["revision"], amended["basis"], "corrected attendance checked"
	decision["revision"] = f.run(t, "hr.settlement.save", submit)["revision"]
	f.ok(t, reviewer, "hr.settlement.review", decision)
	ready := employeeChange(t, f, employee, change)
	// Zero and partial payments must not affect the authorized HR decision.
	payment := hrObj{"id": change, "revision": detail()["revision"], "day": "2026-04-15", "amount": "1000.10", "reference": "BANK1"}
	f.run(t, "hr.settlement.pay", payment)
	partial := detail()
	if partial["due"] != "1999.89" || partial["stage"] != "approved" || employeeChange(t, f, employee, change)["revision"] != ready["revision"] {
		t.Fatal("payment changed confirmation eligibility or amount")
	}
	payment["revision"] = partial["revision"]
	fail(f.root, "settlement.pay", payment)
	// Reopening a partly paid bill never erases the receipt. Pending and
	// returned versions can neither release a departure nor add receipts.
	submit["revision"], submit["basis"] = partial["revision"], partial["basis"]
	decision["revision"] = f.run(t, "hr.settlement.save", submit)["revision"]
	payment["revision"], payment["reference"] = decision["revision"], "BANK2"
	fail(f.root, "settlement.pay", payment)
	fail(f.root, "lifecycle.apply", hrObj{"id": change, "revision": ready["revision"]})
	decision["approve"], decision["note"] = false, "attach payroll reference"
	f.ok(t, reviewer, "hr.settlement.review", decision)
	returned := detail()
	if returned["stage"] != "returned" || returned["canPay"] != false || returned["canEdit"] != true || returned["paid"] != "1000.10" {
		t.Fatal("receipt lost or returned bill still payable")
	}
	submit["revision"], submit["basis"], submit["note"] = returned["revision"], returned["basis"], "payroll reference"
	decision["revision"] = f.run(t, "hr.settlement.save", submit)["revision"]
	decision["approve"], decision["note"] = true, "validated"
	f.ok(t, reviewer, "hr.settlement.review", decision)
	ready = employeeChange(t, f, employee, change)
	adjustment := hrObj{"id": change, "revision": detail()["revision"], "kind": "supplement", "amount": "125.01", "day": "2026-04-16", "reference": "ADJ1", "note": "late commission"}
	fail(f.root, "settlement.adjust", adjustment)
	f.run(t, "hr.lifecycle.apply", hrObj{"id": change, "revision": ready["revision"]})

	// A voucher can be recorded while the original bill is still partly due.
	// Both kinds of voucher and actual receipts share the same reference space.
	applied := detail()
	if len(applied["adjustments"].([]any)) != 0 {
		t.Fatal("premature adjustment was retained")
	}
	adjustment["revision"] = applied["revision"]
	fail(reviewer, "settlement.adjust", adjustment)
	adjustment["reference"] = "BANK1"
	fail(f.root, "settlement.adjust", adjustment)
	adjustment["reference"], adjustment["note"] = "ADJ1", ""
	fail(f.root, "settlement.adjust", adjustment)
	adjustment["note"] = "late commission"
	f.run(t, "hr.settlement.adjust", adjustment)
	supplemented := detail()
	if supplemented["net"] != applied["net"] || supplemented["due"] != "1999.89" || supplemented["paid"] != "1000.10" ||
		!reflect.DeepEqual(supplemented["payments"], applied["payments"]) || len(supplemented["adjustments"].([]any)) != 1 {
		t.Fatal("supplement changed the original partially paid bill")
	}
	payment["revision"], payment["reference"] = supplemented["revision"], "ADJ1"
	fail(f.root, "settlement.pay", payment)
	payment["amount"], payment["reference"] = "1999.89", "BANK2"
	f.run(t, "hr.settlement.pay", payment)
	closed := detail()
	if closed["due"] != "0.00" || closed["paid"] != "2999.99" || len(closed["payments"].([]any)) != 2 {
		t.Fatal("post-departure payment not retained separately")
	}
	adjustment["revision"], adjustment["kind"] = closed["revision"], "reversal"
	adjustment["amount"], adjustment["note"] = "25.01", "commission correction"
	fail(f.root, "settlement.adjust", adjustment) // ADJ1 already identifies the supplement.
	adjustment["reference"] = "ADJ2"
	f.run(t, "hr.settlement.adjust", adjustment)
	corrected := detail()
	for _, key := range []string{"stage", "basis", "lines", "gross", "deduction", "net", "due", "paid", "payments"} {
		if !reflect.DeepEqual(corrected[key], closed[key]) {
			t.Fatalf("reversal changed the original %s", key)
		}
	}
	vouchers := map[string]hrObj{}
	for _, item := range corrected["adjustments"].([]any) {
		voucher := item.(hrObj)
		vouchers[voucher["reference"].(string)] = voucher
	}
	if len(vouchers) != 2 || vouchers["ADJ1"]["kind"] != "supplement" || vouchers["ADJ1"]["amount"] != "125.01" ||
		vouchers["ADJ1"]["note"] != "late commission" || vouchers["ADJ2"]["kind"] != "reversal" ||
		vouchers["ADJ2"]["amount"] != "25.01" || vouchers["ADJ2"]["note"] != "commission correction" {
		t.Fatal("supplement and reversal were not retained as separate vouchers")
	}
	submit["revision"], submit["basis"] = corrected["revision"], corrected["basis"]
	fail(f.root, "settlement.save", submit)
}
