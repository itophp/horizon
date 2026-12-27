//go:build integration

package tests

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestHRSalary(t *testing.T) {
	f := newHire(t)
	checker := f.account(t, "checker", "hr.payPlan.review", "hr.salary.get", "hr.salary.review")
	viewer := f.account(t, "salary-viewer", "hr.salary.list", "hr.salary.get")
	listOnly := f.account(t, "salary-list", "hr.salary.list")
	fail := func(a projectActor, action string, in hrObj) {
		t.Helper()
		if _, err := f.call(t, a, "hr."+action, in); err == nil {
			t.Fatalf("unexpected success %s", action)
		}
	}
	date := "2026-03-07"
	employee := insertHRStaff(t, f)
	payer, err := strconv.ParseInt(f.run(t, "hr.payer.create", hrObj{"code": "PAY", "name": "Payroll"})["id"].(string), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.run(t, "hr.payer.list", hrObj{})["unassigned"].([]any)) != 1 {
		t.Fatal("employee was silently assigned")
	}
	assign := hrObj{"payerId": payer, "day": date, "employeeNos": []any{"EMP-100", "UNKNOWN"}}
	fail(f.root, "payer.assign", assign)
	assign["employeeNos"] = []any{"emp-100"}
	link := f.run(t, "hr.payer.assign", assign)["id"]
	fail(f.root, "payer.assign", assign)
	get := hrObj{"id": link}
	fail(f.root, "salary.get", get)
	grant := func(a projectActor, allow bool) {
		t.Helper()
		f.run(t, "hr.payer.authorize", hrObj{"payerId": payer, "accountId": a.id, "granted": allow})
	}
	for _, a := range []projectActor{f.root, checker, listOnly} {
		grant(a, true)
	}
	detail := func() hrObj { t.Helper(); return f.run(t, "hr.salary.get", get) }
	if len(f.run(t, "hr.payer.get", hrObj{"id": strconv.FormatInt(payer, 10)})["assignments"].([]any)) != 1 {
		t.Fatal("missing assignment")
	}
	if len(detail()["tasks"].([]any)) != 1 {
		t.Fatal("missing initial check")
	}
	position := hrObj{"id": link, "day": date}
	if f.run(t, "hr.salary.context", position)["payType"] != "pending" {
		t.Fatal("unknown pay basis")
	}
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, employee, date), "monthly"))
	plan := createEffectivePlan(t, f, checker, payer, date, "monthly")
	fail(viewer, "salary.get", get)
	fail(listOnly, "salary.get", get)
	if _, err = f.callWith(t, f.root, "hr.salary.get", get, "agent-read", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatal("model access", err)
	}
	row := hrObj{"employeeNo": "EMP-100", "planCode": "monthly", "version": 1, "standard": "7432.10", "fixed": []any{}, "day": date, "reason": "import"}
	bad := hrObj{"employeeNo": "ZZZ", "planCode": "monthly", "version": 1, "standard": "0", "fixed": []any{}, "day": date, "reason": "import"}
	batch := hrObj{"payerId": payer, "rows": []any{row, bad}}
	fail(f.root, "salary.import", batch)
	if len(detail()["history"].([]any)) != 0 {
		t.Fatal("batch partially saved")
	}
	batch["rows"] = []any{row}
	f.run(t, "hr.salary.import", batch)
	fail(f.root, "salary.import", batch)
	list := decodePayload[hrObj](t, f.ok(t, listOnly, "hr.salary.list", hrObj{}).Data)
	raw, _ := json.Marshal(list)
	if list["pending"] != float64(1) || strings.Contains(string(raw), "7432") {
		t.Fatal("unsafe salary summary", list)
	}
	record := func() hrObj { t.Helper(); return detail()["history"].([]any)[0].(hrObj) }
	id := record()["id"]
	decision := hrObj{"id": id, "revision": 1, "approve": true, "note": "checked"}
	fail(f.root, "salary.review", decision)
	grant(checker, false)
	fail(checker, "salary.review", decision)
	grant(checker, true)
	f.ok(t, checker, "hr.salary.review", decision)
	fail(checker, "salary.review", decision)
	f.run(t, "hr.salary.apply", hrObj{"id": id, "revision": 2})
	if len(detail()["tasks"].([]any)) != 0 {
		t.Fatal("arrival still open")
	}
	current := f.run(t, "hr.salary.context", position)
	if current["previous"].(hrObj)["standard"] != "7432.10" {
		t.Fatal(current)
	}
	req := hrObj{"id": link, "day": date, "payTypeId": current["payTypeId"], "previousId": current["previousId"], "source": "", "reason": "preserve", "keep": true}
	hold := f.run(t, "hr.salary.request", hrObj{"request": req})
	if record()["snapshot"].(hrObj)["delta"] != "0.00" {
		t.Fatal("preservation changed rate")
	}
	decision["id"] = hold["id"]
	f.ok(t, checker, "hr.salary.review", decision)
	f.run(t, "hr.salary.apply", hrObj{"id": hold["id"], "revision": 2})
	req["day"], req["previousId"], req["keep"], req["planId"], req["standard"] = "2099-01-01", f.run(t, "hr.salary.context", position)["previousId"], false, plan, "8100"
	draft := f.run(t, "hr.salary.request", hrObj{"request": req})
	decision["id"] = draft["id"]
	f.ok(t, checker, "hr.salary.review", decision)
	fail(f.root, "salary.apply", hrObj{"id": draft["id"], "revision": 2})
	decision["revision"], decision["approve"], decision["note"] = 2, false, "resubmit"
	f.ok(t, checker, "hr.salary.review", decision)
	if record()["stage"] != "rejected" || record()["priorReview"].(hrObj)["note"] != "checked" {
		t.Fatal("cannot correct future version")
	}
	// A new payroll entity sees its own empty history, never the old amounts.
	if _, err = f.pool.Exec(t.Context(), `INSERT INTO hr_changes(tenant_id,employee_id,employee_revision,owner_id,kind,effective_date,stage,previous_assignment,proposed_assignment,details)
 SELECT tenant_id,id,assignment_revision,owner_id,'regularization','2026-04-01','applied',assignment,assignment,'{}'
 FROM hr_employees WHERE tenant_id='tenant-a' AND id::text=$1`, employee); err != nil {
		t.Fatal(err)
	}
	if tasks := detail()["tasks"].([]any); len(tasks) != 1 || tasks[0].(hrObj)["kind"] != "regularization" {
		t.Fatal("missing regularization")
	}
	other, err := strconv.ParseInt(f.run(t, "hr.payer.create", hrObj{"code": "NEXT", "name": "New payer"})["id"].(string), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	f.run(t, "hr.payer.authorize", hrObj{"payerId": other, "accountId": viewer.id, "granted": true})
	second := f.run(t, "hr.payer.assign", hrObj{"payerId": other, "day": "2026-04-15", "employeeNos": []any{"EMP-100"}})
	newLink := hrObj{"id": second["id"]}
	fail(viewer, "salary.get", get)
	fail(f.root, "salary.get", newLink)
	fail(f.root, "salary.context", hrObj{"id": link, "day": "2026-04-15"})
	if detail()["until"] != "2026-04-15" || len(detail()["history"].([]any)) != 3 {
		t.Fatal("original history lost")
	}
	moved := decodePayload[hrObj](t, f.ok(t, viewer, "hr.salary.get", newLink).Data)
	if len(moved["history"].([]any)) != 0 || len(moved["tasks"].([]any)) != 1 {
		t.Fatal("inherited another payer's history")
	}
	req["day"] = "2026-03-31"
	if _, err = f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, f.root.id, employee); err != nil {
		t.Fatal(err)
	}
	fail(f.root, "salary.request", hrObj{"request": req})
	fail(f.root, "salary.get", get)
}
