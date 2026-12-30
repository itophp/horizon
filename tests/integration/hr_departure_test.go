//go:build integration

package tests

import (
	"context"
	"testing"

	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func (w *hireContacts) RemovalForTenant(_ context.Context, _ dbgen.DBTX, tenant string) (port.MemberRemover, error) {
	if tenant != "tenant-a" {
		return nil, c.Problem("forbidden")
	}
	return w, nil
}

func (w *hireContacts) DeleteMember(_ context.Context, userID string) error {
	w.deleted = append(w.deleted, userID)
	return w.deleteErr
}

func approvedDeparture(t *testing.T, f *hireFixture, id string) string {
	t.Helper()
	publishChangeTemplate(t, f, "departure")
	current := f.run(t, "hr.employee.get", hrObj{"id": id})
	req := f.run(t, "hr.lifecycle.request", hrObj{"id": id, "revision": current["revision"], "kind": "departure", "effectiveDate": "2026-04-15", "lastWorkingDay": "2026-04-14", "type": "主动离职"})
	changeID := req["id"].(string)
	f.run(t, "hr.lifecycle.preview", hrObj{"id": changeID, "revision": req["revision"], "applicantDepartmentId": f.hrDept})
	preview := employeeChange(t, f, id, changeID)
	f.run(t, "hr.lifecycle.submit", hrObj{"id": changeID, "revision": preview["revision"], "previewId": preview["approval"].(hrObj)["previewId"]})
	syncChangeApproval(t, f, employeeChange(t, f, id, changeID))
	return changeID
}

func reviewNoPayable(t *testing.T, f *hireFixture, change string) {
	t.Helper()
	get := f.run(t, "hr.settlement.get", hrObj{"id": change})
	saved := f.run(t, "hr.settlement.save", hrObj{
		"id": change, "revision": 0, "basis": get["basis"], "submit": true, "start": "2026-04-01", "cutoff": "2026-04-14",
		"differenceReason": "", "attendance": "Signed no hours to settle", "days": "0", "minutes": "", "fullDays": "", "note": "Confirmed no payable items", "lines": []any{},
	})
	checker := f.account(t, "settlechecker", "hr.settlement.review")
	decision := hrObj{"id": change, "revision": saved["revision"], "approve": true, "note": ""}
	if _, err := f.call(t, f.root, "hr.settlement.review", decision); err == nil {
		t.Fatal("preparer reviewed their own settlement")
	}
	f.ok(t, checker, "hr.settlement.review", decision)
}

func TestHRDepartureRoster(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	if _, err := f.call(t, f.root, "hr.lifecycle.request", hrObj{"id": id, "revision": 1, "kind": "departure", "effectiveDate": "2026-04-15", "lastWorkingDay": "2026-04-15"}); err == nil {
		t.Fatal("accepted final working day after employment cutoff")
	}
	change := approvedDeparture(t, f, id)
	read := func() hrObj {
		t.Helper()
		detail := f.run(t, "hr.employee.get", hrObj{"id": id, "changeId": change})
		if detail["focusedChangeId"] != change || len(detail["changes"].([]any)) != 1 {
			t.Fatal("unexpected case detail")
		}
		return detail["changes"].([]any)[0].(hrObj)
	}
	expect := func(view string, count int) {
		t.Helper()
		out := f.run(t, "hr.employee.list", hrObj{"view": view})
		rows := out["items"].([]any)
		if len(rows) != count || int(out["total"].(float64)) != count {
			t.Fatalf("view %s has %d entries, expected %d", view, len(rows), count)
		}
		if count != 0 {
			row := rows[0].(hrObj)
			if row["employeeId"] != id || row["id"] != change || row["changeId"] != change || row["lastWorkingDay"] != "2026-04-14" || row["net"] != nil {
				t.Fatalf("unexpected departure row %v", row)
			}
		}
	}
	expect("departure", 1)
	expect("departureSettlement", 1)
	expect("departureWaiting", 1)
	expect("departureDue", 1)
	expect("departureConfirm", 0)
	expect("departureExceptions", 0)
	f.run(t, "hr.lifecycle.task", hrObj{"id": change, "revision": read()["revision"], "key": "handover", "ownerId": f.manager, "successorId": f.root.id, "dueDate": "2026-04-13"})
	task := read()["tasks"].(hrObj)["handover"].(hrObj)
	if task["dueDate"] != "2026-04-13" || task["ownerName"] == "" || task["successorName"] == "" || task["result"] != nil {
		t.Fatalf("incorrect plan %v", task)
	}
	reviewNoPayable(t, f, change)
	expect("departureWaiting", 0)
	expect("departureConfirm", 1)
	f.run(t, "hr.lifecycle.apply", hrObj{"id": change, "revision": read()["revision"]})
	expect("departureDue", 0)
	expect("departureExceptions", 1)
	expect("departureSettlement", 1)
	current := read()
	if current["wecom"].(hrObj)["issue"] != "unlinked" || len(f.writer.deleted) != 0 {
		t.Fatal("unlinked employee was not flagged for manual verification")
	}
	f.run(t, "hr.departure.reconcile", hrObj{"id": change, "revision": current["revision"], "decision": "notApplicable", "note": "Verified no directory account"})
	expect("departureExceptions", 0)
	if read()["wecom"].(hrObj)["state"] != "notApplicable" || len(f.writer.deleted) != 0 {
		t.Fatal("unexpected removal for unlinked member")
	}
}

func TestHRDepartureWeCom(t *testing.T) {
	for _, test := range []struct {
		name, state string
		err         error
	}{
		{"confirmed", "removed", nil},
		{"uncertain", "unknown", port.ErrRemovalUncertain},
		{"creator", "failed", &port.MemberDeleteError{Code: 301005}},
		{"reassigned", "failed", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newHire(t)
			id := insertHRStaff(t, f)
			account := f.account(t, "departing")
			if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, account.id, id); err != nil {
				t.Fatal(err)
			}
			if _, err := f.pool.Exec(t.Context(), `INSERT INTO identity_wecom_accounts(tenant_id,account_id,corp_key,wecom_userid,department_ids,main_department_id)
 VALUES('tenant-a',$1,$2,'wecom-linked-99','[6]',$3)`, account.id, f.writer.CorpKey(), f.production); err != nil {
				t.Fatal(err)
			}
			f.writer.member = port.Member{UserID: "wecom-linked-99", Name: "New Hire", MainDepartment: 6, Departments: []int64{6}, Status: 1}
			f.writer.deleteErr = test.err
			change := approvedDeparture(t, f, id)
			read := func() hrObj { return employeeChange(t, f, id, change) }
			reviewNoPayable(t, f, change)
			ready := read()
			if len(f.writer.deleted) != 0 || ready["settlementStage"] != "approved" {
				t.Fatal("review stage sent a deletion or did not permit confirmation")
			}
			target := ready["wecom"].(hrObj)["target"]
			if target == "" || target == nil {
				t.Fatal("expected bound member preview")
			}
			in := hrObj{"id": change, "revision": ready["revision"], "wecomTarget": target, "mailboxChecked": true}
			if test.name == "reassigned" {
				if _, err := f.pool.Exec(t.Context(), `UPDATE identity_wecom_accounts SET wecom_userid='other-member' WHERE tenant_id='tenant-a' AND account_id=$1`, account.id); err != nil {
					t.Fatal(err)
				}
				f.writer.member.UserID = "other-member"
			}
			f.run(t, "hr.lifecycle.apply", in)
			result := read()
			if test.name == "reassigned" {
				receipt := result["wecom"].(hrObj)
				if len(f.writer.deleted) != 0 || result["status"] != "applied" || receipt["state"] != "failed" || receipt["issue"] != "changed" {
					t.Fatalf("directory change was not blocked: %v", receipt)
				}
				return
			}
			if len(f.writer.deleted) != 1 || f.writer.deleted[0] != "wecom-linked-99" || result["status"] != "applied" || result["wecom"].(hrObj)["state"] != test.state {
				t.Fatalf("bad contact delivery: %v, status %v, receipt %v", f.writer.deleted, result["status"], result["wecom"])
			}
			in["revision"] = result["revision"]
			if _, err := f.call(t, f.root, "hr.lifecycle.task", hrObj{"id": change, "revision": in["revision"], "key": "wecom", "result": "fake"}); err == nil {
				t.Fatal("forged a member receipt")
			}
			f.writer.deleteErr = nil
			switch test.state {
			case "failed":
				if _, err := f.callWith(t, f.root, "hr.departure.remove", in, "external-retry", c.OriginAPI); err == nil || len(f.writer.deleted) != 1 {
					t.Fatal("non-interactive caller removed the member")
				}
				f.run(t, "hr.departure.remove", in)
				if len(f.writer.deleted) != 2 || read()["wecom"].(hrObj)["state"] != "removed" {
					t.Fatal("rejected deletion could not be retried")
				}
			case "removed", "unknown":
				if _, err := f.call(t, f.root, "hr.departure.remove", in); err == nil || len(f.writer.deleted) != 1 {
					t.Fatal("duplicate deletion")
				}
				if test.state == "unknown" {
					f.run(t, "hr.departure.reconcile", hrObj{"id": change, "revision": in["revision"], "decision": "verified", "note": "Directory administrator verified removal"})
					if read()["wecom"].(hrObj)["state"] != "verified" || len(f.writer.deleted) != 1 {
						t.Fatal("manual reconciliation sent another deletion")
					}
				}
			}
		})
	}
}
