//go:build integration

package tests

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func publishAgreementTemplate(t *testing.T, f *hireFixture) {
	t.Helper()
	created := f.run(t, "hr.agreement.template", hrObj{"hrManagerId": f.hrManager})
	draft := f.run(t, "approval.template.get", hrObj{"templateCode": created["templateCode"]})
	const key = "publish-agreement"
	if _, err := f.callWith(t, f.root, "approval.template.publish", hrObj{"design": draft["design"], "expectedRevision": draft["revision"], "requestId": key}, key, c.OriginHumanUI); err != nil {
		t.Fatal(err)
	}
}

func TestHRAgreementVersions(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	subject, other := f.account(t, "signed-employee"), f.account(t, "other-agreement", "hr.agreement.list")
	if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, subject.id, id); err != nil {
		t.Fatal(err)
	}
	mine := func(actor projectActor) []any {
		t.Helper()
		return decodePayload[hrObj](t, f.ok(t, actor, "hr.agreement.mine", hrObj{}).Data)["items"].([]any)
	}
	all := func() []any {
		t.Helper()
		return f.run(t, "hr.agreement.get", hrObj{"id": id})["items"].([]any)
	}
	latest := func() hrObj { return all()[0].(hrObj) }
	terms := hrObj{"id": id, "revision": 1, "kind": "sign", "agreementNo": "Internal-123", "category": "Employment",
		"employer": "Factory", "startDate": "2026-04-01", "endDate": "2026-03-01", "effectiveDate": "2026-04-01", "note": "HR confidential"}
	if _, err := f.call(t, f.root, "hr.agreement.request", terms); err == nil {
		t.Fatal("invalid dates accepted")
	}
	terms["endDate"] = "2099-03-31"
	for _, actor := range []projectActor{subject, other} {
		if _, err := f.call(t, actor, "hr.agreement.request", terms); err == nil {
			t.Fatal("unauthorized contract proposal")
		}
	}
	publishAgreementTemplate(t, f)
	request := f.run(t, "hr.agreement.request", terms)
	key := request["id"]
	encoded := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 controlled original"))
	upload := f.run(t, "hr.agreement.upload", hrObj{"id": key, "revision": request["revision"], "name": "signed.pdf", "content": encoded})
	fileID := latest()["documents"].([]any)[0].(hrObj)["id"]
	file := hrObj{"id": key, "fileId": fileID}
	if len(mine(subject)) != 0 {
		t.Fatal("unsigned draft visible to self service")
	}
	if _, err := f.call(t, subject, "hr.agreement.downloadMine", file); err == nil {
		t.Fatal("draft original exposed to employee")
	}
	f.run(t, "hr.agreement.preview", hrObj{"id": key, "revision": upload["revision"], "applicantDepartmentId": f.hrDept})
	preview := latest()
	binding := preview["approval"].(hrObj)
	if binding["templateCode"] != "HR_AGREEMENT" || binding["nodes"].([]any)[0].(hrObj)["accountIds"].([]any)[0] != float64(f.manager) {
		t.Fatal("incorrect supervisor or template")
	}
	submit := hrObj{"id": key, "revision": preview["revision"], "previewId": binding["previewId"]}
	pending := f.run(t, "hr.agreement.submit", submit)
	sent, err := json.Marshal(f.remote.sent.Contents)
	if err != nil || !strings.Contains(string(sent), "Factory") || strings.Contains(string(sent), "HR confidential") || strings.Contains(string(sent), "Internal-123") || strings.Contains(string(sent), "signed.pdf") {
		t.Fatal("wrong approval projection")
	}
	apply := hrObj{"id": key, "revision": pending["revision"], "signedDate": "2026-04-01"}
	if _, err = f.call(t, f.root, "hr.agreement.apply", apply); err == nil {
		t.Fatal("submission was treated as approval")
	}
	syncChangeApproval(t, f, latest())
	f.remote.detail.Status = 6
	if _, err = f.call(t, f.root, "hr.agreement.apply", apply); err == nil {
		t.Fatal("revoked agreement took effect")
	}
	f.remote.detail.Status = 2
	f.run(t, "hr.agreement.apply", apply)
	if _, err = f.call(t, f.root, "hr.agreement.apply", apply); err == nil || f.remote.submits != 1 {
		t.Fatal("agreement applied twice")
	}
	versions := mine(subject)
	if len(versions) != 1 || len(mine(other)) != 0 || versions[0].(hrObj)["note"] != nil || versions[0].(hrObj)["approval"] != nil || versions[0].(hrObj)["status"] != "active" {
		t.Fatal("personal contract projection exposed unrelated information")
	}
	if f.run(t, "hr.agreement.download", file)["content"] != encoded || decodePayload[hrObj](t, f.ok(t, subject, "hr.agreement.downloadMine", file).Data)["content"] != encoded {
		t.Fatal("signed original missing")
	}
	for _, v := range []struct {
		actor projectActor
		name  string
		input hrObj
	}{
		{other, "hr.agreement.get", hrObj{"id": id}}, {other, "hr.agreement.download", file}, {other, "hr.agreement.downloadMine", file},
		{subject, "hr.agreement.download", file}, {f.root, "file.content.read", hrObj{"id": fileID}},
	} {
		if _, err = f.call(t, v.actor, v.name, v.input); err == nil {
			t.Fatalf("unauthorized access via %s", v.name)
		}
	}
	terms["kind"], terms["previousId"], terms["agreementNo"] = "renew", key, "Internal-456"
	renew := f.run(t, "hr.agreement.request", terms)
	ledger := f.run(t, "hr.agreement.list", hrObj{"pageSize": 1})
	if ledger["active"] != float64(1) || ledger["pending"] != float64(1) || ledger["total"] != float64(2) || len(ledger["items"].([]any)) != 1 || len(mine(subject)) != 1 {
		t.Fatal("pending renewal replaced effective contract or corrupted totals")
	}
	if _, err = f.call(t, f.root, "hr.agreement.download", hrObj{"id": renew["id"], "fileId": fileID}); err == nil {
		t.Fatal("file attached to wrong version")
	}
	f.run(t, "hr.agreement.cancel", renew)
	if _, err = f.call(t, f.root, "hr.agreement.cancel", renew); err == nil {
		t.Fatal("cancelled a stale revision")
	}
	terms["kind"] = "amend"
	amendment := f.run(t, "hr.agreement.request", terms)
	f.run(t, "hr.agreement.cancel", amendment)
	if _, err = f.pool.Exec(t.Context(), `UPDATE hr_employees SET status='departed',assignment_revision=assignment_revision+1,revision=revision+1 WHERE id::text=$1`, id); err != nil {
		t.Fatal(err)
	}
	terms["revision"] = 2
	if _, err = f.call(t, f.root, "hr.agreement.request", terms); err == nil {
		t.Fatal("amended a departed employee's contract")
	}
	f.run(t, "hr.agreement.request", hrObj{"id": id, "revision": 2, "kind": "terminate", "previousId": key, "effectiveDate": "2026-06-30"})
	if latest()["agreementNo"] != "Internal-123" || latest()["employer"] != "Factory" {
		t.Fatal("termination lost original contract terms")
	}
}

func TestHRAgreementHistoryAndIsolation(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	member := f.account(t, "history-member")
	if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE id::text=$2`, member.id, id); err != nil {
		t.Fatal(err)
	}
	var prior string
	err := f.pool.QueryRow(t.Context(), `INSERT INTO hr_agreements
 (tenant_id,employee_id,owner_id,assignment_revision,kind,stage,agreement_no,category,employer,start_date,end_date,effective_date,signed_date,note,assignment)
 SELECT tenant_id,id,owner_id,assignment_revision,'sign','applied','PRIOR','Employment','Factory','2025-01-01','2025-12-31','2025-01-01','2025-01-01','',assignment
 FROM hr_employees WHERE id::text=$1 RETURNING id`, id).Scan(&prior)
	if err != nil {
		t.Fatal(err)
	}
	publishAgreementTemplate(t, f)
	terms := hrObj{"id": id, "revision": 1, "kind": "renew", "previousId": prior, "agreementNo": "CURRENT", "category": "Employment",
		"employer": "Factory", "startDate": "2026-04-01", "effectiveDate": "2026-04-01"}
	req := f.run(t, "hr.agreement.request", terms)
	f.run(t, "hr.agreement.preview", hrObj{"id": req["id"], "revision": req["revision"], "applicantDepartmentId": f.hrDept})
	get := func() hrObj { return f.run(t, "hr.agreement.get", hrObj{"id": id})["items"].([]any)[0].(hrObj) }
	row := get()
	pending := f.run(t, "hr.agreement.submit", hrObj{"id": row["id"], "revision": row["revision"], "previewId": row["approval"].(hrObj)["previewId"]})
	syncChangeApproval(t, f, get())
	pending["signedDate"] = "2026-03-31"
	f.run(t, "hr.agreement.apply", pending)
	versions := f.requireSameRead(t, member, "hr.agreement.mine", hrObj{})["items"].([]any)
	f.requireSameRead(t, f.root, "hr.agreement.get", hrObj{"id": id})
	if len(versions) != 2 || versions[0].(hrObj)["status"] != "active" || versions[1].(hrObj)["status"] != "history" || versions[1].(hrObj)["agreementNo"] != "PRIOR" {
		t.Fatal("renewal did not preserve prior signed version")
	}
	if _, err = f.call(t, f.root, "hr.agreement.request", terms); err == nil {
		t.Fatal("renewal from a historical version")
	}
	foreign := f.foreignHR(t)
	if decodePayload[hrObj](t, f.ok(t, foreign, "hr.agreement.list", hrObj{}).Data)["total"] != float64(0) {
		t.Fatal("foreign ledger visible")
	}
	for name, input := range map[string]hrObj{"hr.agreement.get": {"id": id}, "hr.agreement.request": terms, "hr.agreement.cancel": req, "hr.agreement.download": {"id": prior, "fileId": 1}} {
		res, err := f.call(t, foreign, name, input)
		rejected(t, res, err, "not_found")
		res, err = f.callWith(t, foreign, name, input, "other-tenant-"+name, c.OriginAgent)
		rejected(t, res, err, "not_found")
	}
}

func TestHRAgreementAmendAndTerminate(t *testing.T) {
	for _, kind := range []string{"amend", "terminate"} {
		t.Run(kind, func(t *testing.T) {
			f := newHire(t)
			id := insertHRStaff(t, f)
			account := f.account(t, "contract-member")
			if _, err := f.pool.Exec(t.Context(), "UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2", account.id, id); err != nil {
				t.Fatal(err)
			}
			var prior string
			err := f.pool.QueryRow(t.Context(), `INSERT INTO hr_agreements
 (tenant_id,employee_id,owner_id,assignment_revision,kind,stage,agreement_no,category,employer,start_date,end_date,effective_date,signed_date,note,assignment)
 SELECT tenant_id,id,owner_id,assignment_revision,'sign','applied','SIGNED-42','Employment','Factory','2026-03-07','2026-06-30','2026-03-07','2026-03-07','',assignment
 FROM hr_employees WHERE tenant_id='tenant-a' AND id::text=$1 RETURNING id`, id).Scan(&prior)
			if err != nil {
				t.Fatal(err)
			}
			ledger := func(status string) hrObj {
				t.Helper()
				return f.run(t, "hr.agreement.list", hrObj{"filters": []any{
					hrObj{"key": "status", "condition": "eq", "value": status},
					hrObj{"key": "keyword", "condition": "contains", "value": "signed-42"},
					hrObj{"key": "endDate", "condition": "lte", "value": "2026-06-30"},
				}})
			}
			if before := ledger("expired"); before["total"] != float64(1) || before["expired"] != float64(1) {
				t.Fatal("expiry filter disagrees with the counter", before)
			}
			terms := hrObj{"id": id, "revision": 1, "kind": kind, "previousId": prior, "effectiveDate": "2026-05-01"}
			status, termination := "active", ""
			if kind == "terminate" {
				if _, err = f.pool.Exec(t.Context(), `UPDATE hr_employees SET status='departed',assignment_revision=assignment_revision+1,revision=revision+1
 WHERE tenant_id='tenant-a' AND id::text=$1`, id); err != nil {
					t.Fatal(err)
				}
				terms["revision"] = 2
				status, termination = "terminated", "2026-05-01"
			} else {
				terms["agreementNo"], terms["category"], terms["employer"] = "UPDATED-42", "Employment", "Factory"
				terms["startDate"], terms["endDate"] = "2026-03-07", "2099-12-31"
			}
			publishAgreementTemplate(t, f)
			request := f.run(t, "hr.agreement.request", terms)
			f.run(t, "hr.agreement.preview", hrObj{"id": request["id"], "revision": request["revision"], "applicantDepartmentId": f.hrDept})
			latest := func() hrObj { return f.run(t, "hr.agreement.get", hrObj{"id": id})["items"].([]any)[0].(hrObj) }
			row := latest()
			apply := f.run(t, "hr.agreement.submit", hrObj{"id": row["id"], "revision": row["revision"], "previewId": row["approval"].(hrObj)["previewId"]})
			syncChangeApproval(t, f, latest())
			apply["signedDate"] = "2099-01-01"
			if _, err = f.call(t, f.root, "hr.agreement.apply", apply); err == nil {
				t.Fatal("future signing date accepted")
			}
			apply["signedDate"] = "2026-04-30"
			f.run(t, "hr.agreement.apply", apply)
			versions := decodePayload[hrObj](t, f.ok(t, account, "hr.agreement.mine", hrObj{}).Data)["items"].([]any)
			if len(versions) != 2 || versions[0].(hrObj)["status"] != status || versions[0].(hrObj)["terminatedOn"] != termination || versions[1].(hrObj)["status"] != "history" {
				t.Fatal("wrong signed versions", versions)
			}
			if ledger("expired")["total"] != float64(0) || ledger("history")["total"] != float64(1) {
				t.Fatal("superseded contract still counted as expired")
			}
		})
	}
}
