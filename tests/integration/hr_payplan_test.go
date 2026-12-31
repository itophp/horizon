//go:build integration

package tests

import (
	"strconv"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func planPayload(payerID int64, day, payType string) hrObj {
	sample := hrObj{"rate": "30", "quantity": "450", "lines": []any{}}
	if payType == "monthly" {
		sample = hrObj{"rate": "7200", "quantity": "23", "fullDays": "23", "lines": []any{}}
	}
	return hrObj{"payerId": payerID, "code": payType, "name": "Standard " + payType, "effectiveDate": day, "basis": payType, "incentive": "none",
		"rounding": "halfUp", "cost": "Department", "items": []any{}, "sample": sample, "baseVersion": 0}
}

func requestPlan(t *testing.T, f *hireFixture, reviewer projectActor, definition hrObj, approve bool) string {
	t.Helper()
	trial := f.run(t, "hr.payPlan.preview", hrObj{"definition": definition})
	draft := f.run(t, "hr.payPlan.request", hrObj{"definition": definition, "token": trial["token"]})
	id := draft["id"].(string)
	f.ok(t, reviewer, "hr.payPlan.review", hrObj{"id": id, "revision": 1, "approve": approve, "note": "Checked sample"})
	return id
}

func createEffectivePlan(t *testing.T, f *hireFixture, reviewer projectActor, payerID int64, day, payType string) int64 {
	t.Helper()
	id := requestPlan(t, f, reviewer, planPayload(payerID, day, payType), true)
	f.run(t, "hr.payPlan.apply", hrObj{"id": id, "revision": 2})
	result, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestHRPayPlan(t *testing.T) {
	f := newHire(t)
	reviewer := f.account(t, "payroll-checker", "hr.payPlan.review")
	reader := f.account(t, "payroll-viewer", "hr.payPlan.list", "hr.payPlan.get", "hr.payPlan.options")
	parseID := func(item hrObj) int64 {
		t.Helper()
		n, err := strconv.ParseInt(item["id"].(string), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	payer := parseID(f.run(t, "hr.payer.create", hrObj{"code": "CS", "name": "Customer services"}))
	for _, u := range []projectActor{f.root, reviewer} {
		f.run(t, "hr.payer.authorize", hrObj{"payerId": payer, "accountId": u.id, "granted": true})
	}
	fail := func(actor projectActor, action string, in hrObj, code string) {
		t.Helper()
		if _, err := f.call(t, actor, "hr.payPlan."+action, in); err == nil || code != "" && c.Code(err) != code {
			t.Fatalf("%s: want %q error, got %v", action, code, err)
		}
	}
	v1 := createEffectivePlan(t, f, reviewer, payer, "2025-01-01", "monthly")
	q := hrObj{"payerId": payer, "departmentId": f.hrDept, "day": "2025-01-15", "payType": "monthly"}
	options := func(expected int) {
		t.Helper()
		got := f.run(t, "hr.payPlan.options", q)["items"].([]any)
		if len(got) != expected {
			t.Fatalf("options got %d want %d", len(got), expected)
		}
	}
	options(1)
	fail(reader, "options", q, "forbidden")
	fail(reader, "get", hrObj{"id": strconv.FormatInt(v1, 10)}, "")
	others := decodePayload[hrObj](t, f.ok(t, reader, "hr.payPlan.list", hrObj{}).Data)
	if others["total"] != float64(0) {
		t.Fatalf("unauthorized plan count %v", others["total"])
	}
	f.requireSameRead(t, f.root, "hr.payPlan.options", q)
	job := parseID(f.run(t, "hr.job.create", hrObj{"code": "OP", "name": "Operator"}))
	d := planPayload(payer, "2025-02-01", "monthly")
	d["baseVersion"], d["departmentId"], d["jobId"] = 1, f.production, job
	d["items"] = []any{hrObj{"code": "meal", "name": "Meals", "unit": "day", "kind": "allowance", "source": "attendance", "visible": true}}
	d["sample"].(hrObj)["lines"] = []any{hrObj{"rate": "2.15", "quantity": "22.5"}}
	trial := f.run(t, "hr.payPlan.preview", hrObj{"definition": d})
	if trial["gross"] != "7248.38" {
		t.Fatalf("wrong sample %v", trial["gross"])
	}
	d["cost"] = "New department"
	proposal := hrObj{"definition": d, "token": trial["token"]}
	fail(f.root, "request", proposal, "invalid")
	proposal["token"] = f.requireSameRead(t, f.root, "hr.payPlan.preview", hrObj{"definition": d})["token"]
	requested, err := f.callWith(t, f.root, "hr.payPlan.request", proposal, "pay-plan-request", c.OriginAgent)
	succeeded(t, requested, err)
	id := decodePayload[hrObj](t, requested.Data)["id"]
	fail(f.root, "request", proposal, "invalid")
	review := hrObj{"id": id, "revision": 1, "approve": true, "note": "Reviewed"}
	fail(f.root, "review", review, "forbidden")
	fail(f.root, "apply", hrObj{"id": id, "revision": 1}, "conflict")
	f.ok(t, reviewer, "hr.payPlan.review", review)
	fail(reviewer, "review", review, "conflict")
	fail(reviewer, "apply", hrObj{"id": id, "revision": 2}, "forbidden")
	q["day"] = "2025-02-01"
	options(1)
	f.run(t, "hr.payPlan.apply", hrObj{"id": id, "revision": 2})
	options(0)
	q["departmentId"] = f.production
	options(0)
	q["jobId"] = job
	options(1)
	q["ids"] = []any{v1}
	options(0)
	q["day"] = "2025-01-31"
	options(1)
	q["payType"] = "hourly"
	options(0)
	detail := f.run(t, "hr.payPlan.get", hrObj{"id": id})
	if detail["stage"] != "effective" || detail["version"] != float64(2) || detail["trial"].(hrObj)["gross"] != "7248.38" {
		t.Fatal("invalid plan detail")
	}
	future := planPayload(payer, "2099-02-01", "hourly")
	rejected := requestPlan(t, f, reviewer, future, false)
	fail(f.root, "apply", hrObj{"id": rejected, "revision": 2}, "conflict")
	future["baseVersion"] = 1
	pending := requestPlan(t, f, reviewer, future, true)
	fail(f.root, "apply", hrObj{"id": pending, "revision": 2}, "invalid")
	listed := f.run(t, "hr.payPlan.list", hrObj{"page": 1, "pageSize": 2})
	if listed["total"] != float64(4) || listed["effective"] != float64(2) || len(listed["items"].([]any)) != 2 {
		t.Fatal("incorrect version counts")
	}
	f.run(t, "hr.payer.authorize", hrObj{"payerId": payer, "accountId": f.root.id, "granted": false})
	fail(f.root, "get", hrObj{"id": id}, "")
	fail(f.root, "options", q, "forbidden")
}
