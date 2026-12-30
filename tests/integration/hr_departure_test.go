//go:build integration

package tests

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"horizon/applications/identity/port"
	genidentity "horizon/foundation/gen/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/identity"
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

func linkedDepartureEmployee(t *testing.T, f *hireFixture) (string, int64) {
	t.Helper()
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
	return id, account.id
}

func TestHRDepartureWeComAccess(t *testing.T) {
	f := newHire(t)
	id, _ := linkedDepartureEmployee(t, f)
	change := approvedDeparture(t, f, id)
	origins := []c.Origin{c.OriginHumanUI, c.OriginAgent}
	get := hrObj{"id": id, "changeId": change}
	read := func(actor projectActor) hrObj {
		t.Helper()
		detail := f.requireSameRead(t, actor, "hr.employee.get", get)
		return detail["changes"].([]any)[0].(hrObj)
	}
	before := read(f.root)
	for _, origin := range origins {
		if _, err := f.callWith(t, f.root, "hr.lifecycle.apply", hrObj{"id": change, "revision": before["revision"]}, "unsettled-"+string(origin), origin); err == nil {
			t.Fatal("unreviewed departure settlement was bypassed")
		}
	}
	reviewNoPayable(t, f, change)
	ready := read(f.root)
	binding := ready["wecom"].(hrObj)
	if binding["member"] != "we***99" || binding["company"] == "" || binding["target"] == "" {
		t.Fatal("authorized caller did not receive the masked member and verified binding")
	}
	const remove = "hr.departure.remove"
	input := hrObj{"id": change, "revision": ready["revision"], "wecomTarget": binding["target"], "mailboxChecked": true}
	// Applying the HR decision alone never confers directory write access.
	limited := f.account(t, "departure-operator", "hr.employee.get", "hr.lifecycle.apply")
	result, err := f.callWith(t, limited, "hr.lifecycle.apply", input, "personnel-only", c.OriginAgent)
	succeeded(t, result, err)
	current := read(f.root)
	input["revision"] = current["revision"]
	if len(f.writer.deleted) != 0 || current["wecom"].(hrObj)["state"] != "pending" {
		t.Fatal("HR permission alone caused an external removal")
	}
	own := f.account(t, "own-departures", "hr.employee.get")
	seedTenantRole(t, f.pool, "tenant-a", "own-removal", f.root.id, own.id, []*genidentity.PermissionGrant{
		{Permission: remove, Effect: "allow", Scope: "OWN"},
	})
	p, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", own.id)
	if err != nil {
		t.Fatal(err)
	}
	own.ctx = identity.WithPrincipal(t.Context(), p)
	for _, actor := range []projectActor{limited, own} {
		public := read(actor)["wecom"].(hrObj)
		if public["member"] != "" || public["company"] != "" || public["target"] != "" {
			t.Fatal("removal binding exposed outside the action's permanent scope")
		}
		for _, origin := range origins {
			if _, err := f.callWith(t, actor, remove, input, actor.name+string(origin), origin); err == nil {
				t.Fatal("an out-of-scope operator could remove a member")
			}
		}
	}
	otherOrg := f.account(t, "other-org", "hr.employee.get", remove)
	if read(otherOrg)["wecom"].(hrObj)["target"] != binding["target"] {
		t.Fatal("tenant role cannot see its permitted target")
	}
	// A task principal is refreshed from its binding on every invocation.
	// Model an external organization through the trusted binding provider.
	const provider = "com.horizon.test.organization"
	f.iam.AttachBindingProviders([]plugin.IdentityType{{Code: provider, Version: "1.0.0", OrganizationContext: true}}, nil)
	f.iam.ConfigureOrganizationContexts(map[string]identity.OrganizationContextResolver{
		provider + "@1.0.0": func(_ context.Context, _ dbgen.DBTX, _, _ string, entityID int64) (identity.OrganizationContext, error) {
			return identity.OrganizationContext{OrganizationID: entityID, Name: "Other organization", Portal: "external"}, nil
		},
	})
	var bindingID pgtype.UUID
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO iam_identity_bindings
		(tenant_id, principal_id, identity_type, identity_version, revocation_event, entity_id)
		SELECT s.tenant_id, s.principal_id, $1, '1.0.0', 'test.organization.revoked', e.organization_id + 1
		FROM iam_active_account_subjects s JOIN hr_employees e ON e.tenant_id=s.tenant_id
		WHERE s.tenant_id='tenant-a' AND s.account_id=$2 AND e.id::text=$3 RETURNING id`, provider, otherOrg.id, id).Scan(&bindingID); err != nil {
		t.Fatal(err)
	}
	seedRoleForBinding(t, f.pool, "tenant-a", "other-org-removal", f.root.id, otherOrg.id, bindingID, []*genidentity.PermissionGrant{
		{Permission: "hr.employee.get", Effect: "allow", Scope: "ALL"},
		{Permission: remove, Effect: "allow", Scope: "ALL"},
	})
	bound, err := f.iam.PrincipalForBoundTask(t.Context(), "tenant-a", otherOrg.id, bindingID.String())
	if err != nil {
		t.Fatal(err)
	}
	if bound.ActingOrganization.OrganizationID == 0 || !bound.CanPermanent("hr.employee.get") || !bound.CanPermanent(remove) {
		t.Fatal("missing organization or bound role")
	}
	otherOrg.ctx = identity.WithPrincipal(t.Context(), bound)
	for _, origin := range origins {
		result, err := f.callWith(t, otherOrg, "hr.employee.get", get, "", origin)
		rejected(t, result, err, "forbidden")
		result, err = f.callWith(t, otherOrg, remove, input, "org-"+string(origin), origin)
		rejected(t, result, err, "forbidden")
		input["mailboxChecked"] = false
		if _, err := f.callWith(t, f.root, remove, input, "unchecked-"+string(origin), origin); err == nil {
			t.Fatal("mailbox handover was not checked")
		}
		input["mailboxChecked"] = true
	}
	if len(f.writer.deleted) != 0 {
		t.Fatal("blocked action contacted the directory")
	}
	result, err = f.callWith(t, f.root, remove, input, "permitted-removal", c.OriginAgent)
	succeeded(t, result, err)
	if len(f.writer.deleted) != 1 || read(f.root)["wecom"].(hrObj)["state"] != "removed" {
		t.Fatal("approved removal was not delivered exactly once")
	}
}

func TestHRDepartureWeCom(t *testing.T) {
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		t.Run(string(origin), func(t *testing.T) {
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
					id, account := linkedDepartureEmployee(t, f)
					invoke := func(action string, in hrObj) {
						t.Helper()
						result, err := f.callWith(t, f.root, action, in, "departure-"+action, origin)
						succeeded(t, result, err)
					}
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
						if _, err := f.pool.Exec(t.Context(), `UPDATE identity_wecom_accounts SET wecom_userid='other-member' WHERE tenant_id='tenant-a' AND account_id=$1`, account); err != nil {
							t.Fatal(err)
						}
						f.writer.member.UserID = "other-member"
					}
					invoke("hr.lifecycle.apply", in)
					invoke("hr.lifecycle.apply", in)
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
						pending, err := f.gw.Invoke(f.root.ctx, gateway.Request{
							Name: "hr.departure.remove", Version: "1.0.0", Input: in, Origin: c.OriginAPI, IdempotencyKey: "external-retry",
						})
						if err != nil || pending == nil || pending.Status != c.StatusAwaitingApproval || pending.ApprovalID == 0 || len(f.writer.deleted) != 1 {
							t.Fatalf("expected pending approval before external retry, err=%v", err)
						}
						decision, err := f.gw.Decide(f.root.ctx, pending.ApprovalID, true, "Reviewed external retry")
						rejected(t, decision, err, "forbidden")
						if len(f.writer.deleted) != 1 {
							t.Fatal("approval gave an external request permission to remove the member")
						}
						invoke("hr.departure.remove", in)
						if len(f.writer.deleted) != 2 || read()["wecom"].(hrObj)["state"] != "removed" {
							t.Fatal("rejected deletion could not be retried")
						}
					case "removed", "unknown":
						if _, err := f.callWith(t, f.root, "hr.departure.remove", in, "duplicate-removal", origin); err == nil || len(f.writer.deleted) != 1 {
							t.Fatal("duplicate deletion")
						}
						if test.state == "unknown" {
							invoke("hr.departure.reconcile", hrObj{"id": change, "revision": in["revision"], "decision": "verified", "note": "Directory administrator verified removal"})
							if read()["wecom"].(hrObj)["state"] != "verified" || len(f.writer.deleted) != 1 {
								t.Fatal("manual reconciliation sent another deletion")
							}
						}
					}
				})
			}
		})
	}
}
