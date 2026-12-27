//go:build integration

package tests

import (
	"strconv"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func payTypeJob(t *testing.T, f *hireFixture, kind string) int64 {
	t.Helper()
	created := f.run(t, "hr.job.create", hrObj{"code": "OP", "name": "Operator"})
	job, err := strconv.ParseInt(created["id"].(string), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	f.run(t, "hr.payType.setDefault", hrObj{"jobId": job, "payType": kind, "effectiveDate": "2026-03-01", "baseId": 0})
	return job
}

func payTypePerson(t *testing.T, f *hireFixture, id, day string) hrObj {
	t.Helper()
	return f.run(t, "hr.payType.get", hrObj{"id": id, "day": day})["person"].(hrObj)
}

func payTypeInput(person hrObj, choice string) hrObj {
	return hrObj{"id": person["id"], "day": person["day"], "choice": choice,
		"postingRevision": person["postingRevision"], "baseId": person["baseId"], "defaultId": person["defaultId"]}
}

func TestHRPayTypeArrivalAndHistory(t *testing.T) {
	f := newHire(t)
	job := payTypeJob(t, f, "monthly")
	versions := f.run(t, "hr.payType.defaults", hrObj{})["items"].([]any)
	defaultID := versions[0].(hrObj)["id"]
	f.run(t, "hr.payType.setDefault", hrObj{"jobId": job, "payType": "hourly", "effectiveDate": "2026-04-01", "baseId": defaultID})
	profile := f.profile()
	profile["jobId"] = job
	ready := f.approveProfile(t, profile)
	if receipt := f.confirm(t, ready, "pay-type-arrival"); receipt.Status != c.StatusSucceeded {
		t.Fatalf("arrival: %v", receipt.ErrorCode)
	}
	list := f.run(t, "hr.payType.list", hrObj{"day": "2026-04-10"})
	if list["monthly"] != float64(1) {
		t.Fatal("current default rewrote prior job", list)
	}
	person := list["items"].([]any)[0].(hrObj)
	if person["payType"] != "monthly" || person["jobDefault"] != "hourly" || person["effectiveDate"] != "2026-03-07" || person["source"] != "default" {
		t.Fatal(person)
	}
	id := person["id"].(string)
	in := payTypeInput(person, "hourly")
	f.run(t, "hr.payType.assign", in)
	if _, err := f.call(t, f.root, "hr.payType.assign", in); c.Code(err) != "conflict" {
		t.Fatalf("stale employee pay version: %v", err)
	}
	if got := payTypePerson(t, f, id, "2026-04-09"); got["payType"] != "monthly" {
		t.Fatal(got)
	}
	if got := payTypePerson(t, f, id, "2026-04-10"); got["payType"] != "hourly" || got["source"] != "personal" {
		t.Fatal(got)
	}
	// An earlier correction cannot overwrite the next effective boundary.
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, "2026-03-11"), "monthly"))
	if got := payTypePerson(t, f, id, "2026-04-11"); got["payType"] != "hourly" {
		t.Fatal(got)
	}
	if _, err := f.call(t, f.root, "hr.payType.assign", hrObj{"id": id, "day": "2026-03-01", "postingRevision": 0, "baseId": 0, "defaultId": 0, "choice": "hourly"}); c.Code(err) != "not_found" {
		t.Fatalf("before arrival %v", err)
	}
	if _, err := f.call(t, f.foreignHR(t), "hr.payType.get", hrObj{"id": id, "day": "2026-04-10"}); err == nil {
		t.Fatal("cross-tenant pay type disclosed")
	}
	reader := f.account(t, "type-reader", "hr.payType.list", "hr.payType.get")
	if _, err := f.call(t, reader, "hr.payType.assign", in); c.Code(err) != "forbidden" {
		t.Fatalf("read-only assignment: %v", err)
	}
	if _, err := f.callWith(t, f.root, "hr.payType.list", hrObj{}, "pay-type-agent", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatalf("agent read: %v", err)
	}
}

func TestHRPayTypeTransfer(t *testing.T) {
	for _, choice := range []string{"retain", "default", ""} {
		t.Run("choice-"+choice, func(t *testing.T) {
			f := newHire(t)
			id := insertHRStaff(t, f)
			job := payTypeJob(t, f, "monthly")
			arrival := payTypePerson(t, f, id, "2026-03-07")
			if arrival["source"] != "unknown" || arrival["payType"] != "pending" || arrival["jobDefault"] != "" {
				t.Fatal("inferred from text-only job", arrival)
			}
			f.run(t, "hr.payType.assign", payTypeInput(arrival, "hourly"))
			req := f.run(t, "hr.lifecycle.request", hrObj{"id": id, "revision": 1, "kind": "transfer", "effectiveDate": "2026-04-15",
				"assignment": hrObj{"job": "Operator", "jobId": job}})
			change := req["id"].(string)
			before := f.run(t, "hr.payType.get", hrObj{"id": id, "day": "2026-04-20"})
			moves := before["moves"].([]any)
			if len(moves) != 1 {
				t.Fatal("transfer missing", before)
			}
			m := moves[0].(hrObj)
			if m["choice"] != "" || m["previousType"] != "hourly" || m["jobDefault"] != "monthly" {
				t.Fatal("unexpected choice", m)
			}
			if choice != "" {
				f.run(t, "hr.payType.decide", hrObj{"id": id, "changeId": change, "choice": choice,
					"priorId": m["priorId"], "defaultId": m["defaultId"], "baseId": m["baseId"]})
			}
			if got := payTypePerson(t, f, id, "2026-04-16"); got["source"] != "personal" {
				t.Fatal("premature transfer", got)
			}
			publishChangeTemplate(t, f, "transfer")
			f.run(t, "hr.lifecycle.preview", hrObj{"id": change, "revision": req["revision"], "applicantDepartmentId": f.hrDept})
			record := employeeChange(t, f, id, change)
			f.run(t, "hr.lifecycle.submit", hrObj{"id": change, "revision": record["revision"], "previewId": record["approval"].(hrObj)["previewId"]})
			pending := employeeChange(t, f, id, change)
			syncChangeApproval(t, f, pending)
			f.run(t, "hr.lifecycle.apply", hrObj{"id": change, "revision": pending["revision"]})
			after := payTypePerson(t, f, id, "2026-04-20")
			if after["effectiveDate"] != "2026-04-15" {
				t.Fatal("transfer date", after)
			}
			switch choice {
			case "default":
				if after["source"] != "default" || after["payType"] != "monthly" {
					t.Fatal(after)
				}
			case "retain":
				if after["source"] != "retained" || after["payType"] != "hourly" {
					t.Fatal(after)
				}
			default:
				if after["source"] != "decision" || after["payType"] != "pending" {
					t.Fatal(after)
				}
				if _, err := f.call(t, f.root, "hr.payType.assign", payTypeInput(after, "monthly")); c.Code(err) != "invalid" {
					t.Fatalf("bypassed decision: %v", err)
				}
				f.run(t, "hr.payType.assign", payTypeInput(after, "retain"))
				if got := payTypePerson(t, f, id, "2026-04-15"); got["source"] != "retained" {
					t.Fatal("unresolved transfer date", got)
				}
			}
			if got := payTypePerson(t, f, id, "2026-04-14"); got["source"] != "personal" || got["payType"] != "hourly" {
				t.Fatal("lost prior posting", got)
			}
		})
	}
}
