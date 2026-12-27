//go:build integration

package tests

import (
	"strconv"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestHRCatalog(t *testing.T) {
	f := newHire(t)
	create := func(kind, code, label string) int64 {
		t.Helper()
		result := f.run(t, "hr."+kind+".create", hrObj{"code": code, "name": label})
		id, err := strconv.ParseInt(result["id"].(string), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	job := create("job", "OP", "Operator")
	grade := create("grade", "OP", "G1")
	jobKey := strconv.FormatInt(job, 10)
	gradeKey := strconv.FormatInt(grade, 10)
	invalid := func(name string, in hrObj) {
		t.Helper()
		if _, err := f.call(t, f.root, name, in); c.Code(err) != "invalid" {
			t.Fatalf("%s: expected invalid, got %v", name, err)
		}
	}
	invalid("hr.job.create", hrObj{"code": " OP ", "name": "Other"})
	invalid("hr.grade.create", hrObj{"code": "  ", "name": "Level"})
	reader := f.account(t, "job-reviewer", "hr.job.list", "hr.job.get", "hr.job.options")
	f.ok(t, reader, "hr.job.get", hrObj{"id": jobKey})
	for name, in := range map[string]hrObj{
		"hr.job.create":    {"code": "X", "name": "Manager"},
		"hr.job.update":    {"id": jobKey, "revision": 1, "code": "X", "name": "Manager"},
		"hr.job.setActive": {"id": jobKey, "revision": 1, "active": false},
		"hr.grade.get":     {"id": gradeKey}, "hr.grade.list": {}, "hr.grade.options": {},
	} {
		if _, err := f.call(t, reader, name, in); c.Code(err) != "forbidden" {
			t.Fatalf("job reader reached %s: %v", name, err)
		}
	}
	if _, err := f.call(t, reader, "hr.job.get", hrObj{"id": gradeKey}); err == nil {
		t.Fatal("read grade by job ID")
	}
	if _, err := f.call(t, f.root, "hr.job.setActive", hrObj{"id": gradeKey, "revision": 1, "active": false}); c.Code(err) != "conflict" {
		t.Fatalf("wrote a grade via job action: %v", err)
	}
	if _, err := f.callWith(t, f.root, "hr.job.options", hrObj{}, "agent-options", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatalf("model reached HR catalog: %v", err)
	}
	foreign := f.foreignHR(t)
	if _, err := f.call(t, foreign, "hr.job.get", hrObj{"id": jobKey}); err == nil {
		t.Fatal("foreign job visible")
	}
	if rows := decodePayload[hrObj](t, f.ok(t, foreign, "hr.job.options", hrObj{"ids": []any{job}}).Data)["items"].([]any); len(rows) != 0 {
		t.Fatal("cross-tenant job lookup")
	}

	profile := f.profile()
	profile["jobId"] = grade
	invalid("hr.onboarding.create", hrObj{"profile": profile})
	profile["jobId"], profile["gradeId"], profile["grade"] = job, grade, "Wrong"
	invalid("hr.onboarding.create", hrObj{"profile": profile})
	profile["grade"] = "G1"
	limited := f.account(t, "job-only", "hr.onboarding.create", "hr.job.options", "identity.departments.read", "identity.accounts.read")
	if _, err := f.call(t, limited, "hr.onboarding.create", hrObj{"profile": profile}); c.Code(err) != "forbidden" {
		t.Fatalf("missing grade permission: %v", err)
	}
	ready := f.approveProfile(t, profile)
	f.run(t, "hr.job.update", hrObj{"id": jobKey, "revision": 1, "code": "OP2", "name": "Operator II"})
	if _, err := f.call(t, f.root, "hr.job.setActive", hrObj{"id": jobKey, "revision": 1, "active": false}); c.Code(err) != "conflict" {
		t.Fatalf("accepted stale revision: %v", err)
	}
	f.run(t, "hr.job.setActive", hrObj{"id": jobKey, "revision": 2, "active": false})
	if opts := f.run(t, "hr.job.options", hrObj{"search": "OP"})["items"].([]any); len(opts) != 0 {
		t.Fatal("disabled job offered")
	}
	hist := f.run(t, "hr.job.options", hrObj{"ids": []any{job, grade}})["items"].([]any)
	if len(hist) != 1 || hist[0].(hrObj)["active"] != false || hist[0].(hrObj)["label"] != "Operator II" {
		t.Fatalf("historic options: %+v", hist)
	}
	list := f.run(t, "hr.job.list", hrObj{"filters": []any{hrObj{"key": "keyword", "condition": "contains", "value": "op2"}, hrObj{"key": "status", "condition": "eq", "value": "disabled"}}})
	if list["disabled"] != float64(1) || list["total"] != float64(1) || list["active"] != float64(0) || list["items"].([]any)[0].(hrObj)["id"] != jobKey {
		t.Fatal("filtered jobs", list)
	}
	invalid("hr.onboarding.create", hrObj{"profile": hrObj{"job": "Operator II", "jobId": job}})
	// An already approved appointment retains the original labels and references.
	receipt := f.confirm(t, ready, "catalog-arrival")
	if receipt.Status != c.StatusSucceeded {
		t.Fatalf("arrival failed: %v", receipt.ErrorCode)
	}
	var id string
	if err := f.pool.QueryRow(t.Context(), "SELECT id::text FROM hr_employees WHERE tenant_id='tenant-a' AND onboarding_id=$1", ready["id"]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	employee := f.run(t, "hr.employee.get", hrObj{"id": id})
	before := employee["assignment"].(hrObj)
	if before["jobId"] != float64(job) || before["job"] != "Operator" || before["gradeId"] != float64(grade) || before["grade"] != "G1" {
		t.Fatal("arrival snapshot", before)
	}
	next := create("job", "OPS", "Operator")
	change := hrObj{"id": id, "revision": employee["revision"], "kind": "transfer", "effectiveDate": "2026-04-01"}
	change["assignment"] = hrObj{"jobId": grade, "job": "G1"}
	invalid("hr.lifecycle.request", change)
	change["assignment"] = hrObj{"jobId": next, "job": "Operator", "grade": "G2"}
	draft := f.run(t, "hr.lifecycle.request", change)
	after := employeeChange(t, f, id, draft["id"].(string))["after"].(hrObj)
	if after["jobId"] != float64(next) || after["job"] != "Operator" || after["gradeId"] != nil || after["grade"] != "G2" {
		t.Fatal("mixed reference and manual change", after)
	}
	f.run(t, "hr.job.setActive", hrObj{"id": jobKey, "revision": 3, "active": true})
	if opts := f.run(t, "hr.job.options", hrObj{"search": "Operator"})["items"].([]any); len(opts) != 2 {
		t.Fatal("reactivated option missing")
	}

	// Simulate an effective change to a different job with the same label.
	// Retrying the old approval must not open a new account for this job.
	if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET assignment=jsonb_set(assignment,'{jobId}',to_jsonb($1::bigint))
 WHERE tenant_id='tenant-a' AND id::text=$2`, next, id); err != nil {
		t.Fatal(err)
	}
	if state := f.run(t, "hr.provisioning.get", hrObj{"id": ready["id"]})["employee"].(hrObj); state["state"] != "review" || state["issue"] != "assignment" {
		t.Fatal("same-name change reopened obsolete account setup")
	}
	if _, err := f.call(t, f.root, "hr.provisioning.run", decodePayload[hrObj](t, receipt.Data)); err == nil || f.writer.creates != 0 || f.writer.reads != 0 {
		t.Fatal("obsolete provisioning reached directory")
	}
}
