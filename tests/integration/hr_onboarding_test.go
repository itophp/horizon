//go:build integration

package tests

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"horizon/applications/approval"
	"horizon/applications/hr"
	identityapp "horizon/applications/identity"
	"horizon/applications/identity/port"
	wecomapproval "horizon/applications/wecom/approval"
	"horizon/applications/wecom/channel"
	"horizon/deployment"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type hrObj = map[string]any
type hireContacts struct {
	connection     *channel.Connection
	member         port.Member
	creates, reads int
	deleted        []string
	deleteErr      error
	failure        error
	afterCreate    func()
}

func (w *hireContacts) WriterForTenant(_ context.Context, _ dbgen.DBTX, tenant string) (port.MemberWriter, error) {
	if tenant != "tenant-a" {
		return nil, c.Problem("forbidden")
	}
	return w, nil
}
func (w *hireContacts) Key() string     { return w.connection.Key() }
func (w *hireContacts) CorpKey() string { return w.connection.CorpKey() }
func (w *hireContacts) Department(_ context.Context, id int64) (port.Department, error) {
	w.reads++
	if id != 6 {
		return port.Department{}, c.Problem("not_found")
	}
	return port.Department{ID: 6, Name: "Production"}, nil
}
func (w *hireContacts) Lookup(_ context.Context, _ string) (port.Member, bool, error) {
	w.reads++
	return w.member, w.member.UserID != "", nil
}
func (w *hireContacts) CreateMember(_ context.Context, m port.NewMember) error {
	w.creates++
	if m != (port.NewMember{UserID: "EMP-100", Name: "New Hire", DepartmentID: 6, Position: "Operator", Mobile: "13800000000"}) {
		return fmt.Errorf("unexpected projection")
	}
	if w.failure == nil || w.failure == port.ErrMemberUncertain {
		w.member = port.Member{UserID: m.UserID, Name: m.Name, MainDepartment: 6, Departments: []int64{6}, Status: 4}
	}
	if w.afterCreate != nil {
		w.afterCreate()
	}
	return w.failure
}

type hireFixture struct {
	*projectHarness
	hrVersion                              string
	hrDept, production, manager, hrManager int64
	writer                                 *hireContacts
	remote                                 *journeyProvider
	worker                                 approval.Plugin
}

func newHire(t *testing.T, configure ...func(*hr.Plugin)) *hireFixture {
	t.Helper()
	return newHireAtVersion(t, hr.RuntimeApplication().Version, configure...)
}

func newHireAtVersion(t *testing.T, hrVersion string, configure ...func(*hr.Plugin)) *hireFixture {
	t.Helper()
	h := newProjectHarness(t)
	a := createMembershipTestDepartment(t, h, h.root, "HR", "hr")
	b := createMembershipTestDepartment(t, h, h.root, "Production", "production")
	hiring := h.account(t, "head-production")
	manager := h.account(t, "head-hr")
	// The generic harness inserts IAM rows only. Production account creation
	// also records these display names through the identity application.
	for id, display := range map[int64]string{manager.id: "HR Lead", hiring.id: "Production Lead", h.root.id: "HR Operator"} {
		if err := identityapp.StoreAccountProfile(t.Context(), h.pool, "tenant-a", id, display, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, pair := range [][2]int64{{h.root.id, a.ID}, {hiring.id, b.ID}, {manager.id, a.ID}} {
		h.ok(t, h.root, "identity.departmentMembership.add", hrObj{"departmentId": pair[1], "accountId": pair[0]})
	}
	store := syncTestConfig(t, h, nil)
	cfg, err := store.Resolve(t.Context(), h.pool, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	writer := &hireContacts{connection: cfg.Directory()}
	for _, d := range []struct {
		id              int64
		name, code, ext string
		manager         int64
	}{{a.ID, a.Name, a.Code, "5", manager.id}, {b.ID, b.Name, b.Code, "6", hiring.id}} {
		h.ok(t, h.root, "identity.department.update", hrObj{"id": d.id, "organizationId": a.OrganizationID, "name": d.name, "code": d.code, "parentId": 0, "description": "", "status": "active", "managerAccountId": d.manager, "wecomDepartmentId": d.ext})
	}
	remote := &journeyProvider{users: map[int64]string{h.root.id: "applicant", hiring.id: "production", manager.id: "hrlead"}}
	remote.detail = channel.Detail{Number: "00123", Template: "x", Status: 2, Applicant: json.RawMessage(`{"userid":"applicant"}`), Records: json.RawMessage(`[{"sp_status":2,"approverattr":1,"details":[{"approver":{"userid":"production"},"sp_status":2}]},{"sp_status":2,"approverattr":1,"details":[{"approver":{"userid":"hrlead"},"sp_status":2}]}]`)}
	if _, err = h.pool.Exec(t.Context(), `UPDATE identity_departments SET wecom_corp_key=$1 WHERE tenant_id='tenant-a' AND wecom_department_id IS NOT NULL`, writer.CorpKey()); err != nil {
		t.Fatal(err)
	}
	for id, uid := range remote.users {
		dep, ext := a.ID, "[5]"
		if id == hiring.id {
			dep, ext = b.ID, "[6]"
		}
		if _, err = h.pool.Exec(t.Context(), `INSERT INTO identity_wecom_accounts(tenant_id,account_id,corp_key,wecom_userid,department_ids,main_department_id) VALUES('tenant-a',$1,$2,$3,$4,$5)`, id, writer.CorpKey(), uid, ext, dep); err != nil {
			t.Fatal(err)
		}
	}
	var worker approval.Plugin
	seq := h.seq
	h = buildProjectHarness(t, h.pool, h.iam, h.rootAccount, func(core *governance.Core, m *plugin.Manager) *plugin.Manager {
		list := m.Plugins()
		directory := wecomapproval.Directory{Store: store, Provider: func(*channel.Connection) channel.Provider { return remote }}
		for i, item := range list {
			switch p := item.(type) {
			case approval.Plugin:
				p.Config = directory
				worker = p
				if err := p.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				list[i] = p
			case hr.Plugin:
				p.Approvals = directory
				p.Directory = writer
				for _, setup := range configure {
					setup(&p)
				}
				for range 2 {
					if err := p.Start(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				list[i] = p
			}
		}
		result := plugin.New(list...)
		if err := result.Register(t.Context()); err != nil {
			t.Fatal(err)
		}
		return result
	})
	h.seq = seq
	enableWeCom(t, h)
	for _, app := range []struct{ name, version string }{{"approval", "1.7.3"}, {"hr", hrVersion}} {
		h.ok(t, h.root, "application.runtime.installation.install", hrObj{"pluginId": "builtin:" + app.name, "version": app.version})
		h.ok(t, h.root, "application.runtime.installation.enable", hrObj{"pluginId": "builtin:" + app.name, "revision": 1})
	}
	return &hireFixture{h, hrVersion, a.ID, b.ID, hiring.id, manager.id, writer, remote, worker}
}
func (f *hireFixture) run(t *testing.T, name string, input hrObj) hrObj {
	t.Helper()
	result, err := f.call(t, f.root, name, input)
	if err != nil || result == nil || result.Status != c.StatusSucceeded {
		if result != nil && result.Issue != nil {
			t.Fatalf("%s: %v %+v", name, err, *result.Issue)
		}
		t.Fatalf("%s: %v %+v", name, err, result)
	}
	return decodePayload[hrObj](t, result.Data)
}

// Compare complete business projections, including search filters and row counts.
func (f *hireFixture) requireSameRead(t *testing.T, actor projectActor, name string, input hrObj) hrObj {
	t.Helper()
	human := decodePayload[hrObj](t, f.ok(t, actor, name, input).Data)
	res, err := f.callWith(t, actor, name, input, "", c.OriginAgent)
	succeeded(t, res, err)
	agent := decodePayload[hrObj](t, res.Data)
	if !reflect.DeepEqual(human, agent) {
		t.Fatalf("%s returned different rows or fields for the same principal", name)
	}
	return agent
}

func (f *hireFixture) profile() hrObj {
	return hrObj{"name": "New Hire", "employeeNo": "EMP-100", "mobile": "13800000000", "departmentId": f.production, "job": "Operator", "supervisorId": f.manager, "employment": "Full time", "plannedDate": "2026-03-05", "family": []any{hrObj{"name": "Private Family"}}, "idNumber": "private-id"}
}
func (f *hireFixture) approve(t *testing.T) hrObj {
	t.Helper()
	return f.approveProfile(t, f.profile())
}
func (f *hireFixture) approveProfile(t *testing.T, profile hrObj) hrObj {
	t.Helper()
	created := f.run(t, "hr.template.create", hrObj{"hrManagerId": f.hrManager})
	draft := f.run(t, "approval.template.get", hrObj{"templateCode": created["templateCode"]})
	pub, err := f.callWith(t, f.root, "approval.template.publish", hrObj{"design": draft["design"], "expectedRevision": draft["revision"], "requestId": "publish-hr"}, "publish-hr", c.OriginHumanUI)
	if err != nil || f.remote.creates != 1 {
		t.Fatalf("publish %v %+v", err, pub)
	}
	first := f.run(t, "hr.onboarding.create", hrObj{"profile": profile})
	id := first["id"]
	get := func() hrObj { return f.run(t, "hr.onboarding.get", hrObj{"id": id}) }
	if _, err = f.call(t, f.root, "hr.provisioning.run", first); err == nil {
		t.Fatal("premature directory access")
	}
	f.run(t, "hr.onboarding.preview", hrObj{"id": id, "revision": first["revision"], "applicantDepartmentId": f.hrDept})
	preview := get()
	approval := preview["approval"].(hrObj)
	nodes := approval["nodes"].([]any)
	if len(nodes) != 2 || nodes[0].(hrObj)["accountIds"].([]any)[0] != float64(f.manager) || nodes[1].(hrObj)["accountIds"].([]any)[0] != float64(f.hrManager) {
		t.Fatal("incorrect approval routing")
	}
	f.run(t, "hr.onboarding.submit", hrObj{"id": id, "revision": preview["revision"], "previewId": approval["previewId"]})
	sent, _ := json.Marshal(f.remote.sent.Contents)
	for _, private := range []string{"Private Family", "13800000000", "private-id", "EMP-100"} {
		if strings.Contains(string(sent), private) {
			t.Fatal("private personnel data in approval")
		}
	}
	pending := get()
	instance := pending["approval"].(hrObj)["instanceId"]
	if pending["status"] != "approval" || instance == "" || f.remote.submits != 1 {
		t.Fatalf("submission was not linked: %+v", pending["approval"])
	}
	if _, err = f.callWith(t, f.root, "approval.instance.refresh", hrObj{"instanceId": instance, "requestId": "refresh-hr"}, "refresh-hr", c.OriginHumanUI); err != nil {
		t.Fatal(err)
	}
	if err = f.worker.SyncPending(t.Context(), f.gw, "tenant-a"); err != nil {
		t.Fatal(err)
	}
	ready := get()
	if ready["status"] != "ready" || f.writer.creates != 0 || f.writer.reads != 0 {
		t.Fatalf("expected ready, no contact writes: %+v", ready["approval"])
	}
	return ready
}
func (f *hireFixture) confirm(t *testing.T, r hrObj, key string) *c.Result {
	t.Helper()
	return f.confirmWith(t, r, key, c.OriginHumanUI)
}
func (f *hireFixture) confirmWith(t *testing.T, r hrObj, key string, origin c.Origin) *c.Result {
	t.Helper()
	req := gateway.Request{Name: "hr.onboarding.confirm", Version: "1.0.0", Input: c.Input{"id": r["id"], "revision": r["revision"], "actualDate": "2026-03-07"}, Origin: origin, IdempotencyKey: key}
	type acceptance struct {
		result *c.Result
		err    error
	}
	receipts := make(chan acceptance, 2)
	for range 2 {
		go func() {
			start, err := f.gw.Invoke(f.root.ctx, req)
			receipts <- acceptance{start, err}
		}()
	}
	a, b := <-receipts, <-receipts
	for _, start := range []acceptance{a, b} {
		if start.err != nil || start.result.Status != c.StatusExecuting {
			t.Fatalf("confirmation start: %v %+v", start.err, start.result)
		}
	}
	if a.result.InvocationID == "" || a.result.InvocationID != b.result.InvocationID || a.result.Replayed == b.result.Replayed {
		t.Fatal("concurrent clicks did not share one durable arrival")
	}
	if err := f.engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	result, err := f.gw.Invoke(f.root.ctx, req)
	if err != nil || result.Status == c.StatusExecuting || !result.Replayed {
		t.Fatalf("confirmation result: %v %+v", err, result)
	}
	return result
}
func TestHRArrivalGate(t *testing.T) {
	f := newHire(t)
	ready := f.approve(t)
	definitions, err := f.gw.AgentDefinitions(f.root.ctx)
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]bool{}
	for _, d := range definitions {
		if d.Domain == "hr" {
			tools[d.Name] = true
		}
	}
	for _, name := range []string{"hr.onboarding.list", "hr.onboarding.get", "hr.provisioning.get", "hr.employee.list", "hr.reminder.list"} {
		if !tools[name] {
			t.Fatalf("missing authorized HR tool %s", name)
		}
	}
	id := ready["id"]
	operator := f.account(t, "provisioner", "hr.onboarding.list", "hr.provisioning.get", "hr.provisioning.run", "identity.account.create", "identity.departmentMembership.add")
	for _, action := range []string{"hr.onboarding.get", "hr.provisioning.get"} {
		if _, err := f.call(t, operator, action, hrObj{"id": id}); err == nil {
			t.Errorf("account administrator read %s before arrival", action)
		}
	}
	key := hrObj{"id": id, "revision": ready["revision"]}
	if _, err := f.call(t, f.root, "hr.provisioning.run", key); err == nil || f.writer.creates != 0 {
		t.Fatal("approved case created contacts without arrival")
	}
	f.requireSameRead(t, f.root, "hr.onboarding.get", hrObj{"id": id})
	for _, name := range []string{"hr.onboarding.get", "hr.provisioning.get"} {
		if _, err := f.callWith(t, operator, name, hrObj{"id": id}, "", c.OriginAgent); err == nil {
			t.Fatalf("unauthorized source available before arrival: %s", name)
		}
	}
	auto, err := f.gw.Invoke(f.root.ctx, gateway.Request{Name: "hr.onboarding.confirm", Version: "1.0.0", Origin: c.OriginAPI, IdempotencyKey: "unconfirmed-api", Input: c.Input{"id": id, "revision": ready["revision"], "actualDate": "2026-03-07"}})
	if err != nil || auto.Status != c.StatusAwaitingApproval || f.writer.creates != 0 {
		t.Fatalf("external API bypassed its confirmation: %v %+v", err, auto)
	}
	f.remote.detail.Status = 6
	revoked := f.confirmWith(t, ready, "revoked-arrival", c.OriginAgent)
	if revoked.Status != c.StatusFailed || revoked.Issue == nil || revoked.Issue.Reason != "hrApprovalRequired" || f.writer.creates != 0 {
		t.Fatalf("live revocation ignored: %+v, %+v", revoked, revoked.Issue)
	}
	f.remote.detail.Status = 2
	confirmed := f.confirmWith(t, ready, "real-arrival", c.OriginAgent)
	if confirmed.Status != c.StatusSucceeded || f.writer.creates != 0 {
		t.Fatalf("arrival: %+v, %+v", confirmed, confirmed.Issue)
	}
	confirmedKey := decodePayload[hrObj](t, confirmed.Data)
	if _, err := f.call(t, operator, "hr.onboarding.get", hrObj{"id": id}); err == nil {
		t.Fatal("provisioner read full employee dossier")
	}
	summary := decodePayload[hrObj](t, f.ok(t, operator, "hr.provisioning.get", hrObj{"id": id}).Data)
	projection := summary["profile"].(hrObj)
	if len(projection) != 4 || projection["mobile"] != "13800000000" || projection["employeeNo"] != "EMP-100" || summary["documents"] != nil || summary["approval"] != nil || summary["history"] != nil {
		t.Fatal("unexpected account projection")
	}
	f.requireSameRead(t, operator, "hr.provisioning.get", hrObj{"id": id})
	provisioned, err := f.callWith(t, operator, "hr.provisioning.run", confirmedKey, "provision-access", c.OriginAgent)
	succeeded(t, provisioned, err)
	access := decodePayload[hrObj](t, provisioned.Data)
	if access["state"] != "complete" || f.writer.creates != 1 {
		t.Fatalf("access: %+v", access)
	}
	emp := f.run(t, "hr.onboarding.get", hrObj{"id": id})["employee"].(hrObj)
	var n int
	err = f.pool.QueryRow(t.Context(), `SELECT count(*) FROM hr_employees e JOIN identity_wecom_accounts w USING(tenant_id,account_id) JOIN identity_department_memberships m USING(tenant_id,account_id) JOIN iam_accounts a ON a.tenant_id=e.tenant_id AND a.id=e.account_id WHERE e.tenant_id='tenant-a' AND e.onboarding_id=$1 AND m.department_id=$2 AND w.main_department_id=$2 AND w.wecom_userid='EMP-100' AND a.username='emp-100'`, id, f.production).Scan(&n)
	if err != nil || n != 1 || emp["username"] != "emp-100" {
		t.Fatalf("missing confirmed linkage %v %+v", err, emp)
	}
	if _, err = f.call(t, f.root, "hr.provisioning.run", confirmedKey); err == nil || f.writer.creates != 1 {
		t.Fatal("repeated creation")
	}
	for _, input := range []hrObj{{"view": "employees"}, {"search": "EMP-100"}, {"filters": []any{hrObj{"key": "keyword", "condition": "contains", "value": "EMP-100"}}}} {
		output := f.requireSameRead(t, f.root, "hr.onboarding.list", input)
		items := output["items"].([]any)
		if len(items) != 1 || items[0].(hrObj)["caseNo"] != id || items[0].(hrObj)["employeeNo"] != "EMP-100" || items[0].(hrObj)["supplement"] == nil {
			t.Fatal("expected the same employee number, case and supplement status")
		}
		raw, _ := json.Marshal(output)
		for _, key := range []string{"13800000000", "private-id", "Private Family"} {
			if strings.Contains(string(raw), key) {
				t.Fatal("progress query disclosed sensitive employee details")
			}
		}
	}
}

func TestHRBindRecovery(t *testing.T) {
	f := newHire(t)
	ready := f.approve(t)
	confirmed := f.confirm(t, ready, "arrival")
	if confirmed.Status != c.StatusSucceeded {
		t.Fatal(confirmed.Issue)
	}
	key := decodePayload[hrObj](t, confirmed.Data)
	// Simulate a mapping change in the short gap between the remote POST
	// and the account transaction. A new POST is never a valid recovery.
	mapping := func(external int64) {
		if _, err := f.pool.Exec(t.Context(), `UPDATE identity_departments SET wecom_department_id=$1::bigint WHERE tenant_id='tenant-a' AND id=$2`, external, f.production); err != nil {
			t.Fatal(err)
		}
	}
	f.writer.afterCreate = func() { mapping(7) }
	if _, err := f.call(t, f.root, "hr.provisioning.run", key); err == nil {
		t.Fatal("bound a stale department")
	}
	current := f.run(t, "hr.provisioning.get", hrObj{"id": ready["id"]})
	if emp := current["employee"].(hrObj); emp["state"] != "memberReady" || emp["accountId"] != float64(0) || f.writer.creates != 1 {
		t.Fatalf("missing receipt: %+v", emp)
	}
	mapping(6)
	recovered := f.run(t, "hr.provisioning.run", hrObj{"id": ready["id"], "revision": current["revision"]})
	if recovered["state"] != "complete" || f.writer.creates != 1 {
		t.Fatalf("duplicate contact during local recovery: %+v", recovered)
	}
}

func TestHRProvisionRecovery(t *testing.T) {
	f := newHire(t)
	r := f.approve(t)
	delayed := f.run(t, "hr.onboarding.reschedule", hrObj{"id": r["id"], "revision": r["revision"], "arrivalDate": "2026-03-07", "reason": "Schedule change"})
	if f.writer.creates != 0 {
		t.Fatal("reschedule provisioned an account")
	}
	confirmed := f.confirm(t, delayed, "delayed-arrival")
	if confirmed.Status != c.StatusSucceeded {
		t.Fatalf("confirm %+v", confirmed)
	}
	original := decodePayload[hrObj](t, confirmed.Data)
	attempt := func(prev hrObj, attest bool) hrObj {
		t.Helper()
		return f.run(t, "hr.provisioning.run", hrObj{"id": r["id"], "revision": prev["revision"], "verifiedOwnership": attest})
	}
	f.writer.member = port.Member{UserID: "EMP-100", Name: "A Different Person"}
	collision := attempt(original, false)
	if collision["issue"] != "memberConflict" || f.writer.creates != 0 {
		t.Fatalf("adopted existing member %+v", collision)
	}
	f.writer.member = port.Member{}
	f.writer.failure = port.ErrMemberUncertain
	unknown := attempt(collision, false)
	if unknown["state"] != "unknown" || f.writer.creates != 1 {
		t.Fatalf("lost create result %+v", unknown)
	}
	if _, err := f.call(t, f.root, "hr.provisioning.run", hrObj{"id": r["id"], "revision": unknown["revision"], "verifiedOwnership": true}); err == nil {
		t.Fatal("skipped ownership check")
	}
	verify := attempt(unknown, false)
	if verify["issue"] != "verifyOwner" || f.writer.creates != 1 {
		t.Fatalf("blind retry or automatic adoption %+v", verify)
	}
	f.writer.member.Name = "Not the employee"
	mismatch := attempt(verify, true)
	if mismatch["issue"] != "mismatch" || f.writer.creates != 1 {
		t.Fatal("mismatched member accepted")
	}
	f.writer.member.Name = "New Hire"
	verify = attempt(mismatch, false)
	complete := attempt(verify, true)
	if complete["state"] != "complete" || f.writer.creates != 1 {
		t.Fatalf("failed recovery %+v", complete)
	}
}

func TestHRApprovalInvalidation(t *testing.T) {
	f := newHire(t)
	r := f.approve(t)
	profile := f.profile()
	profile["contacts"] = []any{hrObj{"name": "Emergency"}}
	supplement := f.run(t, "hr.onboarding.save", hrObj{"id": r["id"], "revision": r["revision"], "profile": profile})
	if f.run(t, "hr.onboarding.get", hrObj{"id": r["id"]})["status"] != "ready" {
		t.Fatal("a non-approval field invalidated the approval")
	}
	profile["job"] = "Planner"
	modified := f.run(t, "hr.onboarding.save", hrObj{"id": r["id"], "revision": supplement["revision"], "profile": profile})
	if f.run(t, "hr.onboarding.get", hrObj{"id": r["id"]})["status"] != "draft" {
		t.Fatal("changed job inherited the old approval")
	}
	if f.confirm(t, modified, "stale-job").Status != c.StatusFailed {
		t.Fatal("confirmed stale approval")
	}
	closed := f.run(t, "hr.onboarding.cancel", hrObj{"id": r["id"], "revision": modified["revision"], "reason": "Declined"})
	if f.confirm(t, closed, "closed-case").Status != c.StatusFailed || f.writer.creates != 0 {
		t.Fatal("confirmed closed case")
	}
}

func TestHRPrivateResume(t *testing.T) {
	f := newHire(t)
	draft := f.run(t, "hr.onboarding.create", hrObj{"profile": hrObj{}})
	other := f.run(t, "hr.onboarding.create", hrObj{"profile": hrObj{}})
	var buffer bytes.Buffer
	z := zip.NewWriter(&buffer)
	header, err := z.Create("[Content_Types].xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = header.Write([]byte(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`)); err != nil {
		t.Fatal(err)
	}
	part, err := z.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Example Candidate</w:t></w:r></w:p><w:p><w:r><w:t>13800000000</w:t></w:r></w:p><w:p><w:r><w:t>学校 Example College</w:t></w:r></w:p></w:body></w:document>`)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(buffer.Bytes())
	uploaded := f.run(t, "hr.document.upload", hrObj{"id": draft["id"], "revision": draft["revision"], "category": "resume", "name": "test.docx", "content": encoded})
	fileID := uploaded["fileId"]
	key := hrObj{"id": draft["id"], "fileId": fileID}
	f.verifyTenantIsolation(t, draft["id"], uploaded)
	if f.run(t, "hr.document.download", key)["content"] != encoded {
		t.Fatal("incorrect private file")
	}
	outsider := f.account(t, "hr-list-only", "hr.onboarding.list")
	for _, test := range []struct {
		user  projectActor
		name  string
		input hrObj
	}{
		{f.root, "hr.document.download", hrObj{"id": other["id"], "fileId": fileID}},
		{f.root, "file.content.read", hrObj{"id": fileID}},
		{outsider, "hr.onboarding.get", hrObj{"id": draft["id"]}},
		{outsider, "hr.document.download", key},
		{outsider, "hr.onboarding.save", hrObj{"id": draft["id"], "revision": uploaded["revision"], "profile": hrObj{}}},
	} {
		if _, err = f.call(t, test.user, test.name, test.input); err == nil {
			t.Fatalf("unauthorized %s", test.name)
		}
	}
	preview := f.run(t, "hr.resume.prepare", uploaded)
	if strings.Contains(fmt.Sprint(preview["lines"]), "13800000000") || preview["contacts"].(hrObj)["mobile"] != "13800000000" {
		t.Fatal("local contact crossed the model boundary")
	}
	f.verifyResumeModel(t, uploaded, preview, encoded)
	f.run(t, "hr.document.verify", hrObj{"id": draft["id"], "fileId": fileID, "revision": uploaded["revision"], "verification": "verified"})
	if _, err = f.call(t, f.root, "hr.resume.prepare", uploaded); err == nil {
		t.Fatal("stale resume preview")
	}
}

func (f *hireFixture) foreignHR(t *testing.T) projectActor {
	t.Helper()
	foreignAccount, err := identity.BootstrapWithTenantProvisioning(t.Context(), f.pool, "tenant-b", "other-hire-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := f.iam.PrincipalForTask(t.Context(), "tenant-b", foreignAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := projectActor{id: foreignAccount.ID, ctx: identity.WithPrincipal(t.Context(), principal)}
	f.ok(t, foreign, "application.runtime.installation.install", hrObj{"pluginId": "builtin:hr", "version": f.hrVersion})
	f.ok(t, foreign, "application.runtime.installation.enable", hrObj{"pluginId": "builtin:hr", "revision": 1})
	return foreign
}

func (f *hireFixture) verifyTenantIsolation(t *testing.T, id any, file hrObj) {
	t.Helper()
	foreign := f.foreignHR(t)
	result := f.ok(t, foreign, "hr.onboarding.list", hrObj{"id": id})
	if decodePayload[hrObj](t, result.Data)["total"] != float64(0) {
		t.Fatal("other tenant discovered onboarding case")
	}
	for name, input := range map[string]hrObj{
		"hr.onboarding.get":    {"id": id},
		"hr.onboarding.save":   {"id": id, "revision": file["revision"], "profile": hrObj{}},
		"hr.resume.prepare":    file,
		"hr.document.download": {"id": id, "fileId": file["fileId"]},
		"hr.document.verify":   {"id": id, "fileId": file["fileId"], "revision": file["revision"], "verification": "verified"},
		"hr.provisioning.get":  {"id": id},
		"hr.provisioning.run":  {"id": id, "revision": file["revision"]},
	} {
		result, err := f.call(t, foreign, name, input)
		rejected(t, result, err, "not_found")
	}
}

func (f *hireFixture) verifyResumeModel(t *testing.T, file, preview hrObj, encoded string) {
	t.Helper()
	chats := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
			Tools []any
		}
		if json.NewDecoder(r.Body).Decode(&call) != nil || len(call.Messages) != 2 || call.Messages[1].Role != "user" || len(call.Tools) != 0 {
			t.Error("unexpected model request")
			http.Error(w, "request", 400)
			return
		}
		var body string
		reply := `{"items":[{"group":"education","values":{"school":"Example College"},"lines":[1]}]}`
		if json.Unmarshal(call.Messages[1].Content, &body) != nil {
			body = string(call.Messages[1].Content)
			reply = pdfResumeReply(body)
		} else if strings.Contains(body, "Example Candidate") {
			reply = `{"items":[{"group":"personal","values":{"name":"Example Candidate"},"lines":[1]},{"group":"education","values":{"school":"Example College"},"lines":[2]}]}`
		} else if strings.Contains(body, "educationCount") {
			reply = `{"summary":"Check planned assignment","reminders":["Review optional items"]}`
		}
		chats <- body
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(hrObj{"id": "test", "choices": []hrObj{{"index": 0, "finish_reason": "stop", "message": hrObj{"role": "assistant", "content": reply}}}}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	changes := aiConfigChanges(t, hrObj{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.type": "multimodal", "aiModels.deepseek.baseUrl": server.URL + "/v1", "aiModels.deepseek.token": "synthetic-local-model"})
	f.run(t, "ai.config.save", decodePayload[hrObj](t, hrObj{"baseRevision": 0, "changes": changes}))
	published := f.run(t, "application.runtime.resolve", hrObj{"applicationId": "hr"})
	ref := &c.RuntimeReference{ApplicationID: "hr", PageID: "hr.dossier", ApplicationVersion: published["applicationVersion"].(string), DefinitionDigest: published["definitionDigest"].(string), MetadataVersion: published["metadataVersion"].(string), InstallationRevision: int64(published["installationRevision"].(float64)), CatalogRevision: int64(published["catalogRevision"].(float64))}
	invoke := func(t *testing.T, name string, input hrObj) hrObj {
		t.Helper()
		result, err := f.gw.Invoke(f.root.ctx, gateway.Request{Name: name, Version: "1.0.0", Origin: c.OriginHumanUI, Runtime: ref, Input: input})
		if err != nil || result.Status != c.StatusSucceeded {
			t.Fatalf("%s: %v %+v", name, err, result)
		}
		return decodePayload[hrObj](t, result.Data)
	}
	lines := preview["lines"].([]any)
	if len(lines) < 2 {
		t.Fatal("missing resume paragraphs")
	}
	input := hrObj{"id": file["id"], "revision": file["revision"], "fileId": file["fileId"], "lines": []any{len(lines)}}
	extracted := invoke(t, "hr.resume.extract", input)
	if len(extracted["items"].([]any)) != 1 || len(chats) != 1 {
		t.Fatal("missing suggestions")
	}
	body := <-chats
	if strings.Contains(body, "Example Candidate") || strings.Contains(body, "13800000000") || !strings.Contains(body, "Example College") {
		t.Fatal("request did not use the selected, masked excerpt")
	}
	direct := f.requireSameRead(t, f.root, "hr.resume.extract", input)
	if len(chats) != 2 || !reflect.DeepEqual(direct, extracted) {
		t.Fatal("the same authorized excerpt yielded a different suggestion")
	}
	for range 2 {
		if directBody := <-chats; directBody != body {
			t.Fatal("direct extraction did not respect the selected, masked excerpt")
		}
	}
	summary := invoke(t, "hr.onboarding.review", hrObj{"id": file["id"], "revision": file["revision"], "locale": "en"})
	if summary["summary"] != "Check planned assignment" || len(chats) != 1 {
		t.Fatal("no review")
	}
	body = <-chats
	if strings.Contains(body, "Example") || strings.Contains(body, "13800000000") {
		t.Fatal("document text in summary request")
	}
	current := f.run(t, "hr.onboarding.get", hrObj{"id": file["id"]})
	if current["revision"] != file["revision"] || len(current["profile"].(hrObj)) != 0 {
		t.Fatal("automatic save without review")
	}

	// A new hire has no dossier or file ID. DOCX contacts stay local.
	const recognize = "hr.resume.recognize"
	upload := hrObj{"name": "private.docx", "content": encoded}
	req := gateway.Request{Name: recognize, Version: "1.0.0", Origin: c.OriginHumanUI, Runtime: ref, Input: upload}
	result, err := f.gw.Invoke(f.root.ctx, req)
	rejected(t, result, err, "conflict")
	ref.PageID = "hr.workspace"
	template := f.run(t, "hr.onboarding.list", hrObj{"view": "all"})["registration"].(hrObj)
	if len(template["groups"].([]any)) == 0 {
		t.Fatal("missing intake form before dossier creation")
	}
	agentList, err := f.callWith(t, f.root, "hr.onboarding.list", hrObj{"view": "all"}, "", c.OriginAgent)
	if err != nil || !reflect.DeepEqual(decodePayload[hrObj](t, agentList.Data)["registration"], template) {
		t.Fatalf("unexpected registration template in the agent progress projection: %v", err)
	}
	withoutAssistant := f.account(t, "resume-no-assistant", "hr.onboarding.list", recognize, "hr.onboarding.create", "hr.document.upload", "file.upload")
	result, err = f.gw.Invoke(withoutAssistant.ctx, req)
	rejected(t, result, err, "forbidden")
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		result, err = f.callWith(t, withoutAssistant, recognize, upload, "", origin)
		rejected(t, result, err, "forbidden")
	}
	if len(chats) != 0 {
		t.Fatal("unauthorized recognition contacted the model")
	}
	counts := func(t *testing.T) [3]int {
		t.Helper()
		var n [3]int
		if err := f.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM hr_onboardings), (SELECT count(*) FROM hr_documents), (SELECT count(*) FROM gov_files)`).Scan(&n[0], &n[1], &n[2]); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := counts(t)
	suggestions := invoke(t, recognize, upload)
	if len(chats) != 1 || len(suggestions["items"].([]any)) != 2 || suggestions["contacts"].(hrObj)["mobile"] != "13800000000" {
		t.Fatal("missing automatic suggestions or local contact")
	}
	body = <-chats
	if strings.Contains(body, "13800000000") || strings.Contains(body, "private.docx") || !strings.Contains(body, "Example Candidate") || !strings.Contains(body, "Example College") {
		t.Fatal("unexpected automatic recognition evidence")
	}
	if got := f.requireSameRead(t, f.root, recognize, upload); !reflect.DeepEqual(got, suggestions) || len(chats) != 2 {
		t.Fatal("direct recognition differs from the authorized page")
	}
	for range 2 {
		if directBody := <-chats; directBody != body {
			t.Fatal("recognition evidence depends on the channel")
		}
	}
	if counts(t) != before {
		t.Fatal("recognition created a dossier or file before HR submitted the form")
	}
	profile := hrObj{"name": "Reviewed name", "mobile": suggestions["contacts"].(hrObj)["mobile"], "departmentId": f.production}
	f.root.ctx = identity.WithInteractiveTenant(f.root.ctx, "tenant-a")
	token := newSupplementToken()
	create := hrObj{"profile": profile, "resume": upload, "supplementToken": token}
	limited := f.account(t, "intake-no-upload", "hr.onboarding.create", "file.upload")
	result, err = f.call(t, limited, "hr.onboarding.create", create)
	rejected(t, result, err, "forbidden")
	for _, bad := range []hrObj{
		{"profile": hrObj{"name": "No department"}, "resume": upload},
		{"profile": profile, "resume": hrObj{"name": "invalid.docx", "content": "bad-base64"}, "supplementToken": token},
	} {
		if _, err := f.call(t, f.root, "hr.onboarding.create", bad); err == nil || counts(t) != before {
			t.Fatal("incomplete or invalid upload left a record")
		}
	}
	for range 2 {
		result, err = f.callWith(t, f.root, "hr.onboarding.create", create, "intake-with-resume", c.OriginHumanUI)
		if err != nil || result.Status != c.StatusSucceeded {
			t.Fatalf("create with resume: %v %+v", err, result)
		}
	}
	if after := counts(t); after != [3]int{before[0] + 1, before[1] + 1, before[2] + 1} || f.writer.creates != 0 {
		t.Fatalf("unexpected intake side effects: %v -> %v", before, after)
	}
	receipt := decodePayload[hrObj](t, result.Data)
	if receipt["supplementExpiresAt"] == nil || receipt["supplementToken"] != nil {
		t.Fatal("expected a replayable expiry without the private token")
	}
	item := f.run(t, "hr.onboarding.get", hrObj{"id": receipt["id"]})
	if item["profile"].(hrObj)["name"] != "Reviewed name" || item["department"] != "Production" || item["documents"].([]any)[0].(hrObj)["category"] != "resume" {
		t.Fatal("reviewed profile or resume not saved")
	}
	checkStatus := func(want string) {
		t.Helper()
		list := f.run(t, "hr.onboarding.list", hrObj{"id": receipt["id"]})
		if list["items"].([]any)[0].(hrObj)["supplement"] != want {
			t.Fatalf("missing %s progress", want)
		}
	}
	checkStatus("waiting")
	public := identity.WithInteractiveTenant(t.Context(), "tenant-a")
	result, err = f.gw.InvokeAnonymous(public, hrSupplementSave, "1.0.0", c.Input{"token": token, "profile": hrObj{"address": "Example address"}}, "73ac4c9f-0cfb-42b9-9113-000000000001", "")
	succeeded(t, result, err)
	checkStatus("submitted")
	item = f.run(t, "hr.onboarding.get", hrObj{"id": receipt["id"]})
	if item["profile"].(hrObj)["address"] != "Example address" || f.writer.creates != 0 {
		t.Fatal("supplement was not visible to HR or created an account prematurely")
	}
	ref.PageID = "hr.dossier"
	invoke(t, "hr.onboarding.review", hrObj{"id": receipt["id"], "revision": item["revision"], "locale": "zh-CN"})
	body = <-chats
	if !strings.Contains(body, "missing") || strings.Contains(body, "Example address") || strings.Contains(body, "Reviewed name") || strings.Contains(body, "13800000000") {
		t.Fatal("review must report omissions without sending employee details")
	}
	t.Run("PDF", func(t *testing.T) {
		f.verifyPDFResume(t, ref, chats, invoke, counts)
	})
}
