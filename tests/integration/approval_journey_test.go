//go:build integration

package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"horizon/applications/approval"
	identityapp "horizon/applications/identity"
	wecomapproval "horizon/applications/wecom/approval"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

type journeyProvider struct {
	syncProvider
	users                     map[int64]string
	loseReceipt               bool
	form                      channel.Template
	creates, uploads, submits int
	sent                      channel.Submission
}

func (p *journeyProvider) CreateTemplate(_ context.Context, v channel.Template) (string, error) {
	p.form = v
	for i, ctrl := range v.Content.Controls {
		if ctrl.Property.Type == "Vacation" {
			p.form.Content.Controls[i].Config = json.RawMessage(`{"vacation_list":{"item":[{"id":9,"name":[{"text":"Annual","lang":"zh_CN"}]}]}}`)
		}
	}
	p.creates++
	return "x", nil
}
func (p *journeyProvider) GetTemplate(context.Context, string) (channel.Template, error) {
	return p.form, nil
}
func (p *journeyProvider) Upload(_ context.Context, _ string, v []byte) (string, error) {
	if string(v) != "%PDF-1.4 quote" {
		return "", fmt.Errorf("unexpected quote")
	}
	p.uploads++
	return "media", nil
}
func (p *journeyProvider) Submit(_ context.Context, s channel.Submission) (string, error) {
	p.sent = s
	p.submits++
	if p.loseReceipt {
		return "", context.DeadlineExceeded
	}
	if len(s.Summaries) == 1 && len(s.Summaries[0]) == 1 && s.Summaries[0][0].Text == "Mapped fields" {
		return "00892", nil
	}
	if len(s.Nodes) == 1 && s.Nodes[0].Mode == "all" && len(s.Nodes[0].AccountIDs) == 3 {
		return "00972", nil
	}
	if len(s.Contents) > 0 && s.Contents[0].Control == "Vacation" {
		return "00891", nil
	}
	if len(s.Contents) > 0 && s.Contents[0].Control == "Contact" {
		return "00890", nil
	}
	if len(s.Contents) == 1 && len(s.Nodes) == 2 {
		return "00789", nil
	}
	if len(s.Contents) > 0 && s.Contents[0].ID == "Number-1" {
		return "00456", nil
	}
	return "00123", nil
}

func TestApprovalJourney(t *testing.T) {
	h := newProjectHarness(t)
	a := createMembershipTestDepartment(t, h, h.root, "Engineering", "engineering")
	b := createMembershipTestDepartment(t, h, h.root, "Production", "production")
	h.ok(t, h.root, "identity.department.update", map[string]any{"id": b.ID, "organizationId": b.OrganizationID, "name": b.Name, "code": b.Code, "parentId": a.ID, "description": "", "status": "active", "manager": ""})
	first := approvalMember(t, h, "purchase-one")
	third := approvalMember(t, h, "purchase-three")
	second := h.account(t, "purchase-two", "approval.template.references")
	for _, pair := range [][2]int64{{h.root.id, a.ID}, {h.root.id, b.ID}, {first.id, a.ID}, {second.id, b.ID}, {third.id, a.ID}} {
		h.ok(t, h.root, "identity.departmentMembership.add", map[string]any{"departmentId": pair[1], "accountId": pair[0]})
	}
	assignments, assignmentErr := identityapp.ListApplicantAssignments(second.ctx, h.pool)
	if assignmentErr != nil || len(assignments) != 1 || assignments[0].DepartmentID != b.ID || assignments[0].ParentID != 0 {
		t.Fatalf("unexpected applicant hierarchy %+v: %v", assignments, assignmentErr)
	}
	set := func(dept, id int64) {
		h.ok(t, h.root, "identity.departmentMembership.setSupervisor", map[string]any{"departmentId": dept, "accountId": h.root.id, "supervisorAccountId": id})
	}
	set(a.ID, first.id)
	set(b.ID, second.id)
	store := syncTestConfig(t, h, nil)
	cfg, err := store.Resolve(t.Context(), h.pool, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	corp := cfg.Directory().CorpKey()
	for _, d := range []struct {
		id, org, parent      int64
		name, code, external string
	}{
		{a.ID, a.OrganizationID, 0, a.Name, a.Code, "5"},
		{b.ID, b.OrganizationID, a.ID, b.Name, b.Code, "6"},
	} {
		h.ok(t, h.root, "identity.department.update", map[string]any{"id": d.id, "organizationId": d.org, "name": d.name, "code": d.code, "parentId": d.parent, "description": "", "status": "active", "wecomDepartmentId": d.external})
	}
	remote := &journeyProvider{users: map[int64]string{h.root.id: "applicant", first.id: "first", second.id: "second", third.id: "third"}}
	remote.detail = channel.Detail{Number: "00123", Template: "x", Status: 2, Applicant: json.RawMessage(`{"userid":"applicant"}`), Records: json.RawMessage(`[{"sp_status":2,"approverattr":1,"details":[{"approver":{"userid":"second"},"sp_status":2}]}]`)}
	var worker approval.Plugin
	// Both harnesses share the same tenant and idempotency records.
	seq := h.seq
	h = buildProjectHarness(t, h.pool, h.iam, h.rootAccount, func(core *governance.Core, m *plugin.Manager) *plugin.Manager {
		instances := m.Plugins()
		for i, item := range instances {
			if p, ok := item.(approval.Plugin); ok {
				directory := p.Config.(wecomapproval.Directory)
				directory.Provider = func(*channel.Connection) channel.Provider { return remote }
				p.Config = directory
				if err := p.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				worker = p
				instances[i] = p
			}
		}
		configured := plugin.New(instances...)
		if err := configured.Register(t.Context()); err != nil {
			t.Fatal(err)
		}
		return configured
	})
	h.seq = seq
	type obj = map[string]any
	h.ok(t, h.root, "application.runtime.installation.install", obj{"pluginId": "builtin:approval", "version": "1.7.3"})
	h.ok(t, h.root, "application.runtime.installation.enable", obj{"pluginId": "builtin:approval", "revision": 1})
	enableWeCom(t, h)
	if _, err := h.call(t, second, "wecom.configuration.check", obj{}); c.Code(err) != "forbidden" {
		t.Fatal("configuration check not protected", err)
	}
	writeAs := func(actor projectActor, action, key string, in obj) obj {
		t.Helper()
		in["requestId"] = key
		r, err := h.callWith(t, actor, "approval."+action, in, key, c.OriginHumanUI)
		if err != nil {
			t.Fatalf("%s: %v %+v", action, err, r)
		}
		return decodePayload[obj](t, r.Data)
	}
	write := func(action, key string, in obj) obj {
		t.Helper()
		return writeAs(h.root, action, key, in)
	}
	read := func(action string, in obj) obj {
		t.Helper()
		return decodePayload[obj](t, h.ok(t, h.root, "approval."+action, in).Data)
	}
	assertHierarchy := func(rows []any) {
		t.Helper()
		for _, r := range rows {
			d := r.(obj)
			if d["id"] == float64(b.ID) && d["parentId"] == float64(a.ID) && d["code"] == b.Code {
				return
			}
		}
		t.Fatalf("missing eligible parent: %v", rows)
	}
	treeQuery := obj{"source": "departments", "search": "", "ids": []any{}}
	assertHierarchy(read("template.references", treeQuery)["items"].([]any))
	if _, denied := h.call(t, second, "approval.template.references", treeQuery); c.Code(denied) != "forbidden" {
		t.Fatalf("tree without department permission: %v", denied)
	}
	raw, err := os.ReadFile("../../docs/approval-center-a01/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample struct{ PublishInput struct{ Design obj } }
	if err = json.Unmarshal(raw, &sample); err != nil {
		t.Fatal(err)
	}
	design := sample.PublishInput.Design
	design["icon"] = "lucide:shopping-basket"
	design["organizationIds"] = []any{a.OrganizationID}
	for i, branch := range design["branches"].([]any) {
		v := branch.(obj)
		v["when"] = obj{"organizationId": a.OrganizationID, "departmentId": []int64{a.ID, b.ID}[i]}
		v["nodes"] = []any{obj{"selector": "direct_supervisor", "mode": "single"}}
		v["cc"] = []any{obj{"selector": "account", "accountId": []int64{second.id, first.id}[i]}}
	}
	for range 2 {
		result := write("template.publish", "publish-first", obj{"design": design})
		if result["targets"].([]any)[0].(obj)["status"] != "active" {
			t.Fatalf("publication: %+v", result)
		}
	}
	options := read("template.available", obj{})["items"].([]any)
	if len(options) != 1 || options[0].(obj)["needsAccountLink"] != true || len(options[0].(obj)["departments"].([]any)) != 2 || remote.creates != 1 {
		t.Fatalf("options: %v", options)
	}
	if options[0].(obj)["icon"] != "lucide:shopping-basket" {
		t.Fatal("published template lost its library icon")
	}
	if options[0].(obj)["defaultDepartmentId"] != nil {
		t.Fatal("ambiguous assignments must not default to the first department")
	}
	noDept := approvalMember(t, h, "without-department")
	if data := decodePayload[obj](t, h.ok(t, noDept, "approval.template.available", obj{}).Data); data["noAssignments"] != true || len(data["items"].([]any)) != 0 {
		t.Fatalf("missing assignment hint: %v", data)
	}
	quote := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 quote"))
	file := write("attachment.upload", "quote", obj{"name": "quote.pdf", "content": quote})
	values := obj{"purpose": "Equipment", "delivery": "2027-01-05", "quote": []any{file["id"]}, "items": []any{obj{"rowId": "row1", "name": "Laptop", "quantity": 2, "unitPrice": "6000.00"}, obj{"rowId": "row2", "name": "Monitor", "quantity": 1, "unitPrice": "1600.00"}}}
	t.Run("members upload private attachments without a general file grant", func(t *testing.T) {
		attached := writeAs(first, "attachment.upload", "private-quote", obj{
			"templateCode": design["templateCode"], "version": 1, "fieldKey": "quote", "name": "private.pdf", "content": quote,
		})
		ownValues := maps.Clone(values)
		ownValues["quote"] = []any{attached["id"]}
		in := obj{"templateCode": design["templateCode"], "version": 1, "values": ownValues}
		writeAs(first, "draft.save", "private-draft", in)
		in["requestId"] = "foreign-attachment"
		res, err := h.callWith(t, third, "approval.draft.save", in, "foreign-attachment", c.OriginHumanUI)
		rejected(t, res, err, "forbidden")
	})
	draft := write("draft.save", "save-first", obj{"templateCode": design["templateCode"], "version": 1, "values": values})
	preview := func(key string, dept, supervisor, copyID int64) any {
		t.Helper()
		r := write("instance.preview", key, obj{"draftId": draft["draftId"], "expectedRevision": 1, "departmentId": dept})
		if r["total"] != "13600.00" || r["notifyType"] != float64(2) || r["nodes"].([]any)[0].(obj)["accountIds"].([]any)[0] != float64(supervisor) || r["ccAccountIds"].([]any)[0] != float64(copyID) {
			t.Fatalf("preview: %+v", r)
		}
		return r["previewId"]
	}
	unlinked := func(key, reason string) {
		t.Helper()
		result, err := h.callWith(t, h.root, "approval.instance.preview", obj{"draftId": draft["draftId"], "expectedRevision": 1, "departmentId": a.ID, "requestId": key}, key, c.OriginHumanUI)
		if result == nil || result.Issue == nil || result.Issue.Reason != reason || remote.submits != 0 {
			t.Fatalf("missing mapping: %v", err)
		}
	}
	unlinked("no-creator", "approvalIdentityPending")
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := h.pool.Exec(t.Context(), stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE identity_departments SET wecom_corp_key=$1 WHERE tenant_id='tenant-a' AND wecom_department_id IS NOT NULL", corp)
	bind := func(id int64, scope string) {
		exec("INSERT INTO identity_wecom_accounts(tenant_id,account_id,corp_key,wecom_userid,department_ids) VALUES('tenant-a',$1,$2,$3,'[5,6]')", id, scope, remote.users[id])
	}
	bind(h.root.id, "other-corp")
	exec("UPDATE identity_wecom_accounts SET main_department_id=$1 WHERE account_id=$2 AND corp_key='other-corp'", a.ID, h.root.id)
	if read("template.available", obj{})["items"].([]any)[0].(obj)["defaultDepartmentId"] != nil {
		t.Fatal("main department from another enterprise used")
	}
	unlinked("other-enterprise", "approvalIdentityPending")
	bind(h.root.id, corp)
	exec("UPDATE identity_wecom_accounts SET main_department_id=$1 WHERE account_id=$2 AND corp_key=$3", b.ID, h.root.id, corp)
	if read("template.available", obj{})["items"].([]any)[0].(obj)["defaultDepartmentId"] != float64(b.ID) {
		t.Fatal("main department not selected")
	}
	if read("template.available", obj{})["items"].([]any)[0].(obj)["needsAccountLink"] != false {
		t.Fatal("linked applicant still blocked")
	}
	unlinked("no-copy", "wecomCopyMissing")
	bind(second.id, corp)
	unlinked("no-approver", "wecomApproverMissing")
	bind(first.id, corp)
	bind(third.id, corp)
	exec("UPDATE identity_wecom_accounts SET department_ids='[6]' WHERE account_id=$1 AND corp_key=$2", h.root.id, corp)
	unlinked("wrong-assignment", "wecomNotAssigned")
	exec("UPDATE identity_wecom_accounts SET department_ids='[5,6]' WHERE account_id=$1 AND corp_key=$2", h.root.id, corp)
	stale := preview("stale-binding", a.ID, first.id, second.id)
	exec("UPDATE identity_wecom_accounts SET wecom_userid='changed' WHERE account_id=$1", first.id)
	_, err = h.callWith(t, h.root, "approval.instance.submit", obj{"draftId": draft["draftId"], "expectedRevision": 1, "previewId": stale, "requestId": "changed-member"}, "changed-member", c.OriginHumanUI)
	if c.Code(err) != "conflict" || remote.submits != 0 {
		t.Fatalf("changed mapping accepted: %v", err)
	}
	exec("UPDATE identity_wecom_accounts SET wecom_userid='first' WHERE account_id=$1", first.id)
	old := preview("route-a", a.ID, first.id, second.id)
	set(a.ID, third.id)
	_, err = h.callWith(t, h.root, "approval.instance.submit", obj{"draftId": draft["draftId"], "expectedRevision": 1, "previewId": old, "requestId": "stale"}, "stale", c.OriginHumanUI)
	if c.Code(err) != "conflict" || remote.submits != 0 {
		t.Fatalf("stale preview: %v", err)
	}
	current := preview("route-b", b.ID, second.id, first.id)
	h.ok(t, h.root, "application.runtime.application.disable", obj{"pluginId": "builtin:wecom", "applicationId": "wecom", "revision": 2})
	if items := read("template.available", obj{})["items"].([]any); len(items) != 0 {
		t.Fatal("disabled channel advertised templates", items)
	}
	_, err = h.callWith(t, h.root, "approval.instance.submit", obj{"draftId": draft["draftId"], "expectedRevision": 1, "previewId": current, "requestId": "disabled-channel"}, "disabled-channel", c.OriginHumanUI)
	if err == nil || remote.submits != 0 || remote.uploads != 0 {
		t.Fatalf("disabled channel delivered: %v", err)
	}
	h.ok(t, h.root, "application.runtime.application.enable", obj{"pluginId": "builtin:wecom", "applicationId": "wecom", "revision": 3})
	var id any
	for range 2 {
		r := write("instance.submit", "submit", obj{"draftId": draft["draftId"], "expectedRevision": 1, "previewId": current})
		if r["externalNo"] != "00123" || r["submissionStatus"] != "accepted" {
			t.Fatalf("submit: %v", r)
		}
		id = r["instanceId"]
	}
	if remote.uploads != 1 || remote.submits != 1 || remote.sent.NotifyType != 2 || remote.sent.DepartmentID != 6 || remote.sent.Users[h.root.id] != "applicant" || remote.sent.Users[second.id] != "second" || remote.sent.Users[first.id] != "first" {
		t.Fatalf("delivery: %+v", remote)
	}
	write("instance.refresh", "pull", obj{"instanceId": id})
	if err = worker.SyncPending(t.Context(), h.gw, "tenant-a"); err != nil {
		t.Fatal(err)
	}
	detail := read("instance.get", obj{"instanceId": id})
	if detail["businessStatus"] != "approved" || detail["total"] != "13600.00" {
		t.Fatalf("instance: %+v", detail)
	}
	fileID := detail["attachments"].([]any)[0].(obj)["id"]
	request := obj{"instanceId": id, "attachmentId": fileID}
	if read("attachment.get", request)["contentBase64"] != quote {
		t.Fatal("quote mismatch")
	}
	for name, input := range map[string]obj{"approval.instance.get": {"instanceId": id}, "approval.attachment.get": request} {
		if _, err = h.call(t, first, name, input); err == nil {
			t.Fatal("exposed " + name)
		}
	}

	remote.loseReceipt = true
	draft = write("draft.save", "save-second", obj{"templateCode": design["templateCode"], "version": 1, "values": values})
	current = preview("route-second", b.ID, second.id, first.id)
	lost := obj{"draftId": draft["draftId"], "expectedRevision": 1, "previewId": current}
	for range 2 {
		r := write("instance.submit", "lost", lost)
		if r["submissionStatus"] != "unknown" || r["externalNo"] != nil {
			t.Fatalf("lost: %v", r)
		}
	}
	lost["requestId"] = "different"
	if _, err = h.callWith(t, h.root, "approval.instance.submit", lost, "different", c.OriginHumanUI); err == nil || remote.submits != 2 {
		t.Fatalf("repeated unknown delivery: %d %v", remote.submits, err)
	}
	remote.loseReceipt = false
	condition := func(test ...any) obj {
		return obj{"match": "any", "groups": []any{obj{"match": "all", "conditions": test}}}
	}
	days := func(op string) obj { return obj{"source": "field", "field": "days", "op": op, "values": []any{"3"}} }
	member := func(op string) obj { return obj{"source": "applicant", "op": op, "ids": []any{h.root.id}} }
	opts := []any{obj{"key": "a", "label": "A"}, obj{"key": "b", "label": "B"}}
	route := func(id, op string) obj {
		return obj{"id": id, "name": id, "when": obj{"departmentId": a.ID, "organizationId": a.OrganizationID}, "condition": condition(member(op)), "cc": []any{}, "nodes": []any{
			obj{"nodeId": id + "1", "name": "Review", "mode": "single", "selector": "account", "accountId": first.id},
			obj{"nodeId": id + "2", "name": "HR", "mode": "single", "selector": "account", "accountId": second.id, "condition": condition(days("gte"), obj{"source": "field", "field": "kind", "op": "in", "values": []any{"a"}}, obj{"source": "field", "field": "tags", "op": "every", "values": []any{"a", "b"}})},
		}}
	}
	leave := obj{"templateCode": "leave", "title": "Leave", "organizationIds": []any{a.OrganizationID}, "branches": []any{route("project", "in"), route("regular", "notIn")}, "fields": []any{
		obj{"key": "days", "type": "number", "label": "Days", "required": true},
		obj{"key": "kind", "type": "single", "label": "Type", "required": true, "options": opts},
		obj{"key": "tags", "type": "multi", "label": "Tags", "required": false, "options": opts},
		obj{"key": "proof", "type": "file", "label": "Proof", "required": false, "requiredWhen": condition(days("gt"), member("in"))},
		obj{"key": "other", "type": "file", "label": "Other", "required": false},
	}}
	input := obj{"days": "3", "kind": "a", "tags": []any{"b", "a"}}
	trial := read("template.simulate", obj{"design": leave, "departmentId": a.ID, "applicantId": h.root.id, "values": input})
	if trial["branchId"] != "project" || len(trial["indices"].([]any)) != 2 || len(trial["missing"].([]any)) != 0 {
		t.Fatalf("trial: %v", trial)
	}
	write("template.publish", "publish-leave", obj{"design": leave})
	forms := read("template.available", obj{})
	assertHierarchy(forms["items"].([]any)[0].(obj)["departments"].([]any))
	if strings.Contains(fmt.Sprint(forms), "requiredWhen") {
		t.Fatal("rule leaked")
	}
	input["days"] = "3.5"
	evaluated := read("draft.evaluate", obj{"templateCode": "leave", "version": 1, "departmentId": a.ID, "values": input})
	if fmt.Sprint(evaluated["requiredKeys"]) != "[proof]" || len(evaluated["routeNodes"].([]any)) != 2 || evaluated["routeNodes"].([]any)[1].(obj)["conditional"] != true {
		t.Fatalf("requirements: %v", evaluated)
	}
	if data := read("draft.evaluate", obj{"templateCode": "leave", "version": 1, "departmentId": a.ID, "values": obj{"days": "2"}}); len(data["routeNodes"].([]any)) != 1 || strings.Contains(fmt.Sprint(data), "conditions") {
		t.Fatalf("inactive steps or conditions leaked: %v", data)
	}
	saved := write("draft.save", "save-leave", obj{"templateCode": "leave", "version": 1, "values": input})
	if _, err = h.callWith(t, h.root, "approval.instance.preview", obj{"requestId": "no-proof", "draftId": saved["draftId"], "departmentId": a.ID, "expectedRevision": 1}, "no-proof", c.OriginHumanUI); err == nil {
		t.Fatal("missing proof accepted")
	}
	other := write("attachment.upload", "other-upload", obj{"templateCode": "leave", "version": 1, "fieldKey": "other", "name": "other.pdf", "content": quote})
	for key, f := range map[string]obj{"unbound": file, "wrong-field": other} {
		input["proof"] = []any{f["id"]}
		if _, err = h.callWith(t, h.root, "approval.draft.save", obj{"requestId": key, "templateCode": "leave", "version": 1, "values": input, "draftId": saved["draftId"], "expectedRevision": 1}, key, c.OriginHumanUI); err == nil {
			t.Fatalf("invalid proof accepted %s", key)
		}
	}
	proof := write("attachment.upload", "proof-upload", obj{"templateCode": "leave", "version": 1, "fieldKey": "proof", "name": "proof.pdf", "content": quote})
	input["proof"] = []any{proof["id"]}
	write("draft.save", "fix-leave", obj{"templateCode": "leave", "version": 1, "values": input, "draftId": saved["draftId"], "expectedRevision": 1})
	plan := write("instance.preview", "preview-leave", obj{"departmentId": a.ID, "draftId": saved["draftId"], "expectedRevision": 2})
	if plan["nodes"].([]any)[1].(obj)["name"] != "HR" || plan["materials"].([]any)[0].(obj)["name"] != "proof.pdf" {
		t.Fatalf("path: %v", plan)
	}
	sent := write("instance.submit", "submit-leave", obj{"draftId": saved["draftId"], "expectedRevision": 2, "previewId": plan["previewId"]})
	actual := read("instance.get", obj{"instanceId": sent["instanceId"]})
	if strings.Contains(fmt.Sprint(actual), "requiredWhen") || actual["planned"].([]any)[1].(obj)["name"] != "HR" || actual["branchName"] != "project" || actual["fields"].([]any)[3].(obj)["required"] != true || remote.sent.Contents[2].Value.Selector.Options[0].Key != "b" {
		t.Fatalf("unexpected detail %v", actual)
	}
	prior := remote.creates
	leave["branches"].([]any)[0].(obj)["nodes"].([]any)[1].(obj)["name"] = "Named again"
	changed := write("template.publish", "rename-leave", obj{"design": leave, "expectedRevision": 1})
	if changed["version"] != float64(2) || changed["targets"].([]any)[0].(obj)["status"] != "active" || remote.creates != prior {
		t.Fatalf("unexpected new channel template: %v", changed)
	}
	oldDetail := read("instance.get", obj{"instanceId": sent["instanceId"]})
	if oldDetail["planned"].([]any)[1].(obj)["name"] != "HR" {
		t.Fatal("renamed historical step")
	}

	t.Run("extended controls through the gateway", func(t *testing.T) {
		branch := obj{"id": "route", "when": obj{"organizationId": a.OrganizationID, "departmentId": a.ID}, "nodes": []any{obj{"selector": "account", "mode": "single", "accountId": first.id}}, "cc": []any{}}
		field := func(kind string) obj { return obj{"type": kind, "key": kind, "label": kind, "required": true} }
		period := field("duration")
		period["unit"] = "hour"
		period["perDaySeconds"] = 28800
		place := field("location")
		place["distance"] = 200
		tips := field("tips")
		tips["required"] = false
		tips["hint"] = "Keep your receipts"
		table := field("table")
		table["children"] = []any{field("department"), field("datetime")}
		fields := []any{field("member"), table, period, place, field("related"), field("bank"), tips}
		form := obj{"title": "Travel", "templateCode": "travel", "organizationIds": []any{a.OrganizationID}, "fields": fields, "branches": []any{branch}}
		values := obj{"member": []any{first.id}, "table": []any{obj{"rowId": "row", "department": []any{b.ID}, "datetime": "2026-01-01T13:15"}},
			"duration": obj{"begin": "2026-01-01T12:00", "end": "2026-01-01T13:00", "seconds": 3600},
			"location": obj{"title": "Test", "address": "Test street", "latitude": "21.2", "longitude": "110.5", "time": 1767250000},
			"related":  []any{sent["instanceId"]}, "bank": obj{"accountName": "Test", "accountType": 2, "accountNumber": "0001234567", "bank": obj{"bankAlias": "Example"}}}
		form["fields"] = append(fields, field("formula"))
		before := remote.creates
		trial := read("template.simulate", obj{"design": form, "values": values, "departmentId": a.ID, "applicantId": h.root.id})
		if trial["branchId"] != "route" || remote.creates != before {
			t.Fatal("simulation used channel validation")
		}
		form["fields"] = fields
		pub := write("template.publish", "publish-travel", obj{"design": form})
		if pub["targets"].([]any)[0].(obj)["status"] != "active" {
			t.Fatal(pub)
		}
		saved := write("draft.save", "save-travel", obj{"templateCode": "travel", "version": 1, "values": values})
		path := write("instance.preview", "preview-travel", obj{"draftId": saved["draftId"], "departmentId": a.ID, "expectedRevision": 1})
		receipt := write("instance.submit", "submit-travel", obj{"draftId": saved["draftId"], "expectedRevision": 1, "previewId": path["previewId"]})
		contents := remote.sent.Contents
		if len(contents) != 6 || contents[0].Value.Members[0].UserID != "first" || contents[1].Value.Rows[0].List[0].Value.Departments[0].ID != "6" || contents[1].Value.Rows[0].List[1].Value.Date.Type != "hour" || contents[4].Value.Related[0].Number != sent["externalNo"] || contents[5].Value.Bank["account_number"] != "0001234567" {
			t.Fatal("incorrect extended submission")
		}
		got := read("instance.get", obj{"instanceId": receipt["instanceId"]})
		if got["values"].(obj)["bank"].(obj)["accountNumber"] != "****4567" || strings.Contains(fmt.Sprint(got), "0001234567") {
			t.Fatal("bank number not masked")
		}
		values["related"] = []any{"unavailable"}
		other := write("draft.save", "invalid-reference", obj{"templateCode": "travel", "version": 1, "values": values})
		if _, err := h.callWith(t, h.root, "approval.instance.preview", obj{"draftId": other["draftId"], "departmentId": a.ID, "expectedRevision": 1, "requestId": "foreign"}, "foreign", c.OriginHumanUI); err == nil {
			t.Fatal("accepted unrelated approval")
		}
	})

	t.Run("typed values and computed text through the gateway", func(t *testing.T) {
		branch := obj{"id": "later", "when": obj{"organizationId": a.OrganizationID, "departmentId": a.ID},
			"condition": condition(obj{"source": "field", "field": "when", "op": "gt", "values": []any{"2026-01-02T08:03"}}),
			"nodes":     []any{obj{"selector": "account", "mode": "single", "accountId": first.id}}, "cc": []any{}}
		fields := func(prefix, result string) []any {
			field := func(key, kind string) obj {
				return obj{"type": kind, "key": key, "label": prefix + key, "required": true}
			}
			formula := field(result, "formula")
			formula["expression"] = "[rate]*[qty]"
			return []any{field("punch", "punch"), field("shift", "shift"), field("phone", "phone"), field("when", "datetime"),
				field("rate", "money"), field("qty", "number"), formula}
		}
		children := fields("Item ", "subtotal")
		table := obj{"type": "table", "key": "lines", "label": "Lines", "required": true, "children": children}
		form := obj{"title": "Mapped fields", "templateCode": "mapped", "organizationIds": []any{a.OrganizationID},
			"fields": append(fields("", "total"), table), "branches": []any{branch}}
		row := obj{"rowId": "r1", "rate": "2", "qty": "3", "phone": "010-00000000", "when": "2026-01-02T18:37",
			"punch": obj{"time": "2026-01-02T18:37", "direction": "out"},
			"shift": obj{"date": "2026-01-06", "from": "晚班", "to": "早班"}}
		values := obj{"rate": "6.2", "qty": "2", "phone": "+86 13800000000", "when": "2026-01-02T08:04",
			"punch": obj{"time": "2026-01-02T08:04", "direction": "in", "reason": "忘记打卡"},
			"shift": obj{"date": "2026-01-05", "from": "早班", "to": "晚班", "reason": "临时调整"}, "lines": []any{row}}
		created, submitted := remote.creates, remote.submits
		// A row formula cannot read a parent field, even if it is numeric.
		children[6].(obj)["expression"] = "[total]"
		invalid := obj{"design": form, "requestId": "mapped-invalid-formula"}
		if r, err := h.callWith(t, h.root, "approval.template.publish", invalid, "mapped-invalid-formula", c.OriginHumanUI); c.Code(err) != "invalid" || r == nil || r.Issue == nil || r.Issue.Reason != "approvalFormula" || remote.creates != created {
			t.Fatalf("cross-scope formula reached publication: %v %+v", err, r)
		}
		children[6].(obj)["expression"] = "[rate]/[qty]"
		computed := obj{"total": "12.4", "lines": []any{obj{"rowId": "r1", "subtotal": "0.67"}}}
		trial := read("template.simulate", obj{"design": form, "departmentId": a.ID, "applicantId": h.root.id, "values": values})
		if trial["branchId"] != "later" || len(trial["missing"].([]any)) != 0 || !reflect.DeepEqual(trial["computedValues"], computed) || remote.creates != created {
			t.Fatalf("incorrect simulated route or formula values: %+v", trial)
		}
		pub := write("template.publish", "mapped-publish", obj{"design": form})
		if pub["targets"].([]any)[0].(obj)["status"] != "active" || remote.creates != created+1 {
			t.Fatalf("mapped template was not activated: %+v", pub)
		}
		evaluated := read("draft.evaluate", obj{"templateCode": "mapped", "version": 1, "departmentId": a.ID, "values": values})
		if !reflect.DeepEqual(evaluated["computedValues"], computed) || len(evaluated["routeNodes"].([]any)) != 1 {
			t.Fatalf("evaluation disagrees with simulation: %+v", evaluated)
		}
		for _, key := range []string{"total", "subtotal"} {
			forged := maps.Clone(values)
			path := "values.total"
			if key == "subtotal" {
				line := maps.Clone(row)
				line[key] = "99"
				forged["lines"] = []any{line}
				path = "values.lines[0].subtotal"
			} else {
				forged[key] = "99"
			}
			requestID := "mapped-forged-" + key
			req := obj{"templateCode": "mapped", "version": 1, "values": forged, "requestId": requestID}
			if r, err := h.callWith(t, h.root, "approval.draft.save", req, requestID, c.OriginHumanUI); c.Code(err) != "invalid" || r == nil || r.Issue == nil || r.Issue.Reason != "contractMismatch" || r.Issue.Field != path {
				t.Fatalf("forged %s not rejected at the affected field: %v %+v", key, err, r)
			}
		}
		saved := write("draft.save", "mapped-save", obj{"templateCode": "mapped", "version": 1, "values": values})
		preview := write("instance.preview", "mapped-preview", obj{"draftId": saved["draftId"], "expectedRevision": 1, "departmentId": a.ID})
		opened := read("draft.get", obj{"draftId": saved["draftId"]})
		if preview["branchId"] != "later" || !reflect.DeepEqual(opened["values"], values) || remote.submits != submitted {
			t.Fatal("preview changed the editable draft, route or channel")
		}
		receipt := write("instance.submit", "mapped-submit", obj{"draftId": saved["draftId"], "expectedRevision": 1, "previewId": preview["previewId"]})
		if receipt["submissionStatus"] != "accepted" || remote.submits != submitted+1 || len(remote.sent.Contents) != 8 {
			t.Fatalf("mapped submission not accepted exactly once: %+v", receipt)
		}
		check := func(cells []channel.Content, punch, shift, phone, total string, hour, minute int) {
			t.Helper()
			stamp := time.Date(2026, 1, 2, hour, minute, 0, 0, cfg.Timezone()).Unix()
			if len(cells) != 7 || cells[0].Control != "Textarea" || cells[0].Value.Text != punch || cells[1].Control != "Textarea" || cells[1].Value.Text != shift ||
				cells[2].Control != "Text" || cells[2].Value.Text != phone || cells[3].Control != "Date" || cells[3].Value.Date == nil ||
				cells[3].Value.Date.Type != "hour" || cells[3].Value.Date.Timestamp != fmt.Sprint(stamp) || cells[4].Control != "Money" || cells[5].Control != "Number" ||
				cells[6].Control != "Text" || cells[6].Value.Text != total {
				t.Fatal("channel payload changed a typed field or lost minute precision")
			}
		}
		check(remote.sent.Contents[:7], "补卡时间：2026-01-02 08:04\n打卡方向：上班\n补卡原因：忘记打卡", "调班日期：2026-01-05\n原班次：早班\n新班次：晚班\n调班原因：临时调整", "+86 13800000000", "12.4", 8, 4)
		lines := remote.sent.Contents[7]
		if lines.Control != "Table" || len(lines.Value.Rows) != 1 {
			t.Fatal("channel lost the detail row")
		}
		check(lines.Value.Rows[0].List, "补卡时间：2026-01-02 18:37\n打卡方向：下班", "调班日期：2026-01-06\n原班次：晚班\n新班次：早班", "010-00000000", "0.67", 18, 37)
		want, wantRow := maps.Clone(values), maps.Clone(row)
		wantRow["subtotal"] = "0.67"
		want["total"], want["lines"] = "12.4", []any{wantRow}
		detail := read("instance.get", obj{"instanceId": receipt["instanceId"]})
		if !reflect.DeepEqual(detail["values"], want) {
			t.Fatal("owner detail did not preserve structured inputs and computed results")
		}
	})

	t.Run("leave type from readback", func(t *testing.T) {
		branch := obj{"id": "route", "when": obj{"organizationId": a.OrganizationID, "departmentId": a.ID}, "nodes": []any{obj{"selector": "account", "mode": "single", "accountId": first.id}}, "cc": []any{}}
		form := obj{"title": "Vacation", "templateCode": "vacation", "organizationIds": []any{a.OrganizationID}, "fields": []any{obj{"key": "period", "type": "vacation", "label": "Leave", "required": true}}, "branches": []any{branch}}
		pub := write("template.publish", "publish-vacation", obj{"design": form})
		if pub["targets"].([]any)[0].(obj)["status"] != "active" {
			t.Fatal(pub)
		}
		found := false
		for _, raw := range read("template.available", obj{})["items"].([]any) {
			item := raw.(obj)
			if item["templateCode"] == "vacation" {
				found = item["departments"].([]any)[0].(obj)["vacations"].([]any)[0].(obj)["key"] == "9"
			}
		}
		if !found {
			t.Fatal("missing channel leave types")
		}
		period := obj{"unit": "day", "leaveKey": "9", "begin": "2026-01-01T00:00", "end": "2026-01-01T12:00", "seconds": 86400}
		saved := write("draft.save", "save-vacation", obj{"templateCode": "vacation", "version": 1, "values": obj{"period": period}})
		path := write("instance.preview", "preview-vacation", obj{"draftId": saved["draftId"], "departmentId": a.ID, "expectedRevision": 1})
		receipt := write("instance.submit", "submit-vacation", obj{"draftId": saved["draftId"], "expectedRevision": 1, "previewId": path["previewId"]})
		data := read("instance.get", obj{"instanceId": receipt["instanceId"]})
		if data["fields"].([]any)[0].(obj)["options"].([]any)[0].(obj)["label"] != "Annual" || remote.sent.Contents[0].Value.Vacation == nil {
			t.Fatal("leave snapshot or submission missing")
		}
	})
	t.Run("two supervisor levels", func(t *testing.T) {
		set(a.ID, first.id)
		copyA := h.account(t, "buka-copy-a")
		copyB := h.account(t, "buka-copy-b")
		extra := h.account(t, "buka-copy-extra")
		for i, id := range []int64{copyA.id, copyB.id, extra.id} {
			h.ok(t, h.root, "identity.departmentMembership.add", obj{"departmentId": a.ID, "accountId": id})
			remote.users[id] = fmt.Sprintf("recipient-%d", i)
			bind(id, corp)
		}
		next := func(id int64) {
			h.ok(t, h.root, "identity.departmentMembership.setSupervisor", obj{"departmentId": a.ID, "accountId": first.id, "supervisorAccountId": id})
		}
		node := obj{"nodeId": "line", "name": "Management", "selector": "supervisor_chain", "mode": "sequential", "levels": 2}
		branch := obj{"id": "main", "when": obj{"organizationId": a.OrganizationID, "departmentId": 0}, "nodes": []any{node}, "cc": []any{
			obj{"selector": "account", "accountId": copyA.id}, obj{"selector": "account", "accountId": copyB.id},
		}}
		form := obj{"title": "Clock correction", "templateCode": "buka", "organizationIds": []any{a.OrganizationID},
			"fields": []any{obj{"key": "reason", "type": "text", "label": "Reason", "required": true}}, "branches": []any{branch}}
		pub := write("template.publish", "publish-buka", obj{"design": form})
		if pub["targets"].([]any)[0].(obj)["status"] != "active" {
			t.Fatalf("publication: %+v", pub)
		}
		live := obj{"templateCode": "buka", "version": 1, "departmentId": a.ID, "values": obj{}}
		data := read("draft.evaluate", live)
		partial := data["routeNodes"].([]any)
		choices := data["approverNodes"].([]any)
		if len(partial) != 2 || len(choices) != 1 || len(data["templateCc"].([]any)) != 2 {
			t.Fatalf("expected one optional level and both template copies: %v", data)
		}
		missing := partial[1].(obj)
		nodeID, _ := missing["nodeId"].(string)
		if nodeID == "" || missing["selector"] != "supervisor_chain" || missing["part"] != float64(2) || missing["issue"] != nil ||
			choices[0].(obj)["nodeId"] != nodeID || choices[0].(obj)["mode"] != "single" || len(missing["names"].([]any)) != 0 {
			t.Fatalf("the missing second level should allow a single replacement: %v", data)
		}
		search := obj{"templateCode": "buka", "version": 1, "departmentId": a.ID, "values": obj{}, "nodeId": nodeID, "ids": []any{h.root.id, extra.id, noDept.id}}
		if rows := read("draft.evaluate", search)["candidates"].([]any); len(rows) != 1 || rows[0].(obj)["id"] != float64(extra.id) {
			t.Fatalf("replacement candidates must exclude the applicant and nonmembers: %v", rows)
		}
		live["additionalCcAccountIds"] = []any{noDept.id}
		invalidCopy := read("draft.evaluate", live)
		delete(live, "additionalCcAccountIds")
		if invalidCopy["ccIssue"] != "inactiveParticipant" || invalidCopy["routeIssue"] != nil || len(invalidCopy["additionalCc"].([]any)) != 0 || len(invalidCopy["routeNodes"].([]any)) != 2 {
			t.Fatalf("an ineligible copy recipient must not appear as an approval step: %v", invalidCopy)
		}
		values := obj{"reason": "Clock offline"}
		d := write("draft.save", "save-buka", obj{"templateCode": "buka", "version": 1, "departmentId": a.ID, "values": values})
		if restored := read("draft.get", obj{"draftId": d["draftId"]}); restored["departmentId"] != float64(a.ID) || restored["additionalCcAccountIds"] != nil {
			t.Fatalf("draft department or template copies persisted incorrectly: %v", restored)
		}
		request := obj{"departmentId": a.ID, "draftId": d["draftId"], "expectedRevision": 1}
		skipped := write("instance.preview", "missing-link", request)
		if nodes := skipped["nodes"].([]any); len(nodes) != 1 || fmt.Sprint(nodes[0].(obj)["accountIds"]) != fmt.Sprint([]int64{first.id}) || len(skipped["ccAccountIds"].([]any)) != 2 {
			t.Fatalf("only the missing supervisor should be skipped: %v", skipped)
		}
		// The verified first supervisor may also fill the missing second level.
		chosen := []any{obj{"nodeId": nodeID, "accountIds": []any{first.id}}}
		manual := write("draft.save", "save-replacement", obj{"templateCode": "buka", "version": 1, "departmentId": a.ID, "values": values, "approverChoices": chosen})
		if restored := read("draft.get", obj{"draftId": manual["draftId"]}); fmt.Sprint(restored["approverChoices"]) != fmt.Sprint(chosen) {
			t.Fatalf("lost the replacement after opening the draft: %v", restored)
		}
		replaced := write("instance.preview", "preview-replacement", obj{"departmentId": a.ID, "draftId": manual["draftId"], "expectedRevision": 1})
		if nodes := replaced["nodes"].([]any); len(nodes) != 2 || fmt.Sprint(nodes[0].(obj)["accountIds"]) != fmt.Sprint([]int64{first.id}) ||
			fmt.Sprint(nodes[1].(obj)["accountIds"]) != fmt.Sprint([]int64{first.id}) || nodes[1].(obj)["mode"] != "single" {
			t.Fatalf("a repeated approver must retain both steps: %v", replaced)
		}
		next(h.root.id)
		request["requestId"] = "loop"
		if res, err := h.callWith(t, h.root, "approval.instance.preview", request, "loop", c.OriginHumanUI); c.Code(err) != "invalid" || res == nil || res.Issue == nil || res.Issue.Reason != "supervisorCycle" || res.Issue.Constraint != "2" {
			t.Fatalf("a cycle cannot be skipped: %v %+v", err, res)
		}
		cyclic := read("draft.evaluate", live)["routeNodes"].([]any)
		if len(cyclic) != 2 || len(cyclic[0].(obj)["names"].([]any)) != 1 || cyclic[1].(obj)["issue"] != "supervisorCycle" || cyclic[1].(obj)["part"] != float64(2) {
			t.Fatalf("incorrect cycle position in live route: %v", cyclic)
		}
		next(second.id)
		if _, err := h.call(t, h.root, "approval.draft.evaluate", search); c.Code(err) != "invalid" {
			t.Fatalf("replacement search still open after the supervisor was assigned: %v", err)
		}
		for code, path := range map[string]obj{"conflict": skipped, "invalid": replaced} {
			key := "submit-stale-" + code
			stale := obj{"draftId": path["draftId"], "expectedRevision": 1, "previewId": path["previewId"], "requestId": key}
			count := remote.submits
			if _, err := h.callWith(t, h.root, "approval.instance.submit", stale, key, c.OriginHumanUI); c.Code(err) != code || remote.submits != count {
				t.Fatalf("expected %s without sending after assignment: %v", code, err)
			}
		}
		live["searchCc"] = true
		live["ids"] = []any{h.root.id, first.id, second.id, copyA.id, copyB.id, extra.id, noDept.id}
		live["additionalCcAccountIds"] = []any{extra.id}
		if _, err := h.call(t, noDept, "approval.draft.evaluate", live); err == nil {
			t.Fatal("copy directory searchable without the current assignment")
		}
		data = read("draft.evaluate", live)
		candidates := data["candidates"].([]any)
		found := make(map[int64]bool)
		for _, raw := range candidates {
			found[int64(raw.(obj)["id"].(float64))] = true
		}
		if len(candidates) != 6 || !found[h.root.id] || !found[first.id] || !found[second.id] || !found[copyA.id] || !found[copyB.id] || !found[extra.id] || found[noDept.id] {
			t.Fatalf("copy candidates should include all active participants and exclude nonmembers: %v", data)
		}
		delete(live, "searchCc")
		delete(live, "ids")
		add := obj{"templateCode": "buka", "version": 1, "values": values, "departmentId": a.ID, "draftId": d["draftId"], "expectedRevision": 1}
		reject := func(key, reason string, ids ...any) {
			t.Helper()
			add["requestId"] = key
			add["additionalCcAccountIds"] = ids
			if len(ids) == 0 {
				delete(add, "additionalCcAccountIds")
			}
			result, err := h.callWith(t, h.root, "approval.draft.save", add, key, c.OriginHumanUI)
			if c.Code(err) != "invalid" || result == nil || result.Issue == nil || result.Issue.Reason != reason {
				t.Fatalf("%s: %v %+v", key, err, result)
			}
		}
		reject("copy-nonmember", "inactiveParticipant", noDept.id)
		added := []any{extra.id, copyA.id, first.id, extra.id}
		add["additionalCcAccountIds"] = added
		write("draft.save", "add-copy", add)
		add["expectedRevision"], request["expectedRevision"] = 2, 2
		reject("omit-saved-copy", "approvalCcRemoval")
		reject("omit-repeated-copy", "approvalCcRemoval", extra.id, copyA.id, first.id)
		if restored := read("draft.get", obj{"draftId": d["draftId"]}); fmt.Sprint(restored["additionalCcAccountIds"]) != fmt.Sprint(added) {
			t.Fatalf("saved additional recipient lost: %v", restored)
		}
		stale := write("instance.preview", "old-line", request)
		next(third.id)
		before := remote.submits
		submit := obj{"draftId": d["draftId"], "expectedRevision": 2, "previewId": stale["previewId"], "requestId": "changed-line"}
		_, err := h.callWith(t, h.root, "approval.instance.submit", submit, "changed-line", c.OriginHumanUI)
		if c.Code(err) != "conflict" || remote.submits != before {
			t.Fatalf("outdated chain submitted: %v", err)
		}
		fresh := write("instance.preview", "new-line", request)
		live["additionalCcAccountIds"] = added
		data = read("draft.evaluate", live)
		copies := []int64{copyA.id, copyB.id, extra.id, copyA.id, first.id, extra.id}
		if data["ccIssue"] != nil || len(data["templateCc"].([]any)) != 2 || len(data["additionalCc"].([]any)) != len(added) || fmt.Sprint(fresh["ccAccountIds"]) != fmt.Sprint(copies) {
			t.Fatalf("copies disagree: %v %v", data, fresh)
		}
		for i, row := range data["routeNodes"].([]any) {
			if fmt.Sprint(row.(obj)["names"]) != fmt.Sprint(fresh["nodes"].([]any)[i].(obj)["names"]) {
				t.Fatalf("live and confirmed steps disagree: %v %v", data, fresh)
			}
		}
		checkSteps := func(steps []any) {
			t.Helper()
			if len(steps) != 2 {
				t.Fatalf("unexpected step count: %+v", steps)
			}
			for i, id := range []int64{first.id, third.id} {
				step := steps[i].(obj)
				if step["name"] != "Management" || step["mode"] != "single" || step["part"] != float64(i+1) || step["parts"] != float64(2) || step["accountIds"].([]any)[0] != float64(id) {
					t.Fatalf("step %d: %+v", i, step)
				}
			}
		}
		checkSteps(fresh["nodes"].([]any))
		submit["previewId"] = fresh["previewId"]
		receipt := write("instance.submit", "submit-buka", submit)
		steps := remote.sent.Nodes
		if fmt.Sprint(remote.sent.Copies) != fmt.Sprint(copies) || remote.sent.NotifyType != 2 {
			t.Fatalf("copy recipients did not reach the channel: %v", remote.sent.Copies)
		}
		if remote.submits != before+1 || len(steps) != 2 || steps[0].Mode != "single" || steps[1].Mode != "single" || steps[0].AccountIDs[0] != first.id || steps[1].AccountIDs[0] != third.id {
			t.Fatalf("unexpected channel steps: %+v", steps)
		}
		next(second.id)
		checkSteps(read("instance.get", obj{"instanceId": receipt["instanceId"]})["planned"].([]any))
	})
	t.Run("applicant chooses approvers", func(t *testing.T) {
		node := obj{"nodeId": "review", "name": "Review", "selector": "applicant_choice", "mode": "all", "condition": condition(days("gte"))}
		form := obj{"title": "Peer review", "templateCode": "peers", "organizationIds": []any{a.OrganizationID},
			"fields":   []any{obj{"key": "days", "type": "number", "label": "Days", "required": true}},
			"branches": []any{obj{"id": "main", "when": obj{"organizationId": a.OrganizationID, "departmentId": 0}, "nodes": []any{node}, "cc": []any{}}}}
		pub := write("template.publish", "publish-peers", obj{"design": form})
		if pub["targets"].([]any)[0].(obj)["status"] != "active" {
			t.Fatalf("publication: %+v", pub)
		}
		viewer := approvalMember(t, h, "peer-viewer")
		outsider := h.account(t, "peer-outsider")
		h.ok(t, h.root, "identity.departmentMembership.add", obj{"departmentId": a.ID, "accountId": viewer.id})
		remote.users[viewer.id] = "peer-viewer"
		bind(viewer.id, corp)
		rows := decodePayload[obj](t, h.ok(t, viewer, "approval.template.available", obj{}).Data)["items"].([]any)
		visible := rows[0].(obj)
		if visible["templateCode"] != "peers" || visible["conditional"] != true || visible["hasApproverChoices"] != true || visible["branches"] != nil || visible["defaultDepartmentId"] != float64(a.ID) {
			t.Fatalf("available form: %+v", visible)
		}
		eval := obj{"templateCode": "peers", "version": 1, "departmentId": a.ID, "values": obj{"days": "1"}}
		evaluate := func() obj {
			return decodePayload[obj](t, h.ok(t, viewer, "approval.draft.evaluate", eval).Data)
		}
		if data := evaluate(); len(data["approverNodes"].([]any)) != 0 || data["candidates"] != nil {
			t.Fatalf("exposed inactive node: %+v", data)
		}
		eval["nodeId"] = "review"
		if _, err := h.call(t, viewer, "approval.draft.evaluate", eval); c.Code(err) != "invalid" {
			t.Fatalf("lookup on skipped node: %v", err)
		}
		amount := obj{"days": "4"}
		eval["values"] = amount
		eval["ids"] = []any{first.id, second.id, viewer.id, outsider.id}
		result := evaluate()
		nodes := result["approverNodes"].([]any)
		if len(nodes) != 1 || nodes[0].(obj)["mode"] != "all" || nodes[0].(obj)["nodeId"] != "review" || nodes[0].(obj)["condition"] != nil {
			t.Fatalf("unexpected node projection: %+v", nodes)
		}
		candidates := result["candidates"].([]any)
		if len(candidates) != 2 {
			t.Fatalf("wrong candidate scope: %+v", candidates)
		}
		for _, raw := range candidates {
			row := raw.(obj)
			if (row["id"] != float64(first.id) && row["id"] != float64(second.id)) || row["label"] == "" || row["code"] == "" || len(row) != 3 {
				t.Fatalf("candidate projection: %+v", row)
			}
		}
		eval["search"] = "purchase-two"
		if rows := evaluate()["candidates"].([]any); len(rows) != 1 || rows[0].(obj)["id"] != float64(second.id) {
			t.Fatalf("candidate search: %+v", rows)
		}
		eval["departmentId"] = b.ID
		if _, err := h.call(t, viewer, "approval.draft.evaluate", eval); err == nil {
			t.Fatal("candidate search outside assignment")
		}
		input := obj{"templateCode": "peers", "version": 1, "values": amount, "departmentId": a.ID}
		choice := obj{"nodeId": "review", "accountIds": []any{outsider.id}}
		input["approverChoices"] = []any{choice}
		input["requestId"] = "outsider-choice"
		if r, err := h.callWith(t, viewer, "approval.draft.save", input, "outsider-choice", c.OriginHumanUI); c.Code(err) != "invalid" || r.Issue == nil || r.Issue.Reason != "inactiveParticipant" {
			t.Fatalf("out-of-scope choice: %v %+v", err, r)
		}
		choice["accountIds"], input["requestId"] = []any{viewer.id}, "self-choice"
		if r, err := h.callWith(t, viewer, "approval.draft.save", input, "self-choice", c.OriginHumanUI); c.Code(err) != "invalid" || r.Issue == nil || r.Issue.Reason != "selfApproval" {
			t.Fatalf("self-approval: %v %+v", err, r)
		}
		delete(input, "approverChoices")
		d := writeAs(viewer, "draft.save", "save-partial-peers", input)
		req := obj{"draftId": d["draftId"], "departmentId": a.ID, "expectedRevision": 1, "requestId": "preview-no-peers"}
		if r, err := h.callWith(t, viewer, "approval.instance.preview", req, "preview-no-peers", c.OriginHumanUI); c.Code(err) != "invalid" || r.Issue == nil || r.Issue.Reason != "approvalChoiceRequired" {
			t.Fatalf("missing choices: %v %+v", err, r)
		}
		choice["accountIds"] = []any{second.id, first.id, second.id}
		input["approverChoices"] = []any{choice}
		input["draftId"], input["expectedRevision"] = d["draftId"], 1
		writeAs(viewer, "draft.save", "save-chosen-peers", input)
		getDraft := obj{"draftId": d["draftId"]}
		if _, err := h.call(t, first, "approval.draft.get", getDraft); c.Code(err) != "not_found" {
			t.Fatalf("another member read a private draft: %v", err)
		}
		opened := decodePayload[obj](t, h.ok(t, viewer, "approval.draft.get", getDraft).Data)
		if opened["departmentId"] != float64(a.ID) || fmt.Sprint(opened["approverChoices"]) != fmt.Sprint(input["approverChoices"]) || len(opened["values"].(obj)) != 1 {
			t.Fatalf("selection not separated from controls: %+v", opened)
		}
		req["expectedRevision"] = 2
		preview := writeAs(viewer, "instance.preview", "preview-chosen-peers", req)
		submit := obj{"draftId": d["draftId"], "expectedRevision": 2, "previewId": preview["previewId"], "requestId": "submit-revoked-peers"}
		before := remote.submits
		exec("DELETE FROM identity_department_memberships WHERE tenant_id='tenant-a' AND account_id=$1 AND department_id=$2", second.id, b.ID)
		if _, err := h.callWith(t, viewer, "approval.instance.submit", submit, "submit-revoked-peers", c.OriginHumanUI); err == nil || remote.submits != before {
			t.Fatalf("revoked choice delivered: %v", err)
		}
		h.ok(t, h.root, "identity.departmentMembership.add", obj{"departmentId": b.ID, "accountId": second.id})
		submit["previewId"] = writeAs(viewer, "instance.preview", "preview-restored-peers", req)["previewId"]
		receipt := writeAs(viewer, "instance.submit", "submit-restored-peers", submit)
		detail := decodePayload[struct {
			ApplicantID       int64
			DepartmentName    string
			ParticipantLabels []struct {
				ID    int64
				Label string
			}
		}](t, h.ok(t, viewer, "approval.instance.get", obj{"instanceId": receipt["instanceId"]}).Data)
		if detail.ApplicantID != viewer.id || detail.DepartmentName != a.Name {
			t.Fatalf("unexpected applicant or department: %+v", detail)
		}
		names := map[int64]string{}
		for _, person := range detail.ParticipantLabels {
			names[person.ID] = person.Label
		}
		wantNames := map[int64]string{viewer.id: viewer.name, first.id: first.name, second.id: second.name}
		if len(detail.ParticipantLabels) != len(wantNames) || !maps.Equal(names, wantNames) {
			t.Fatalf("expected only the applicant and both distinct approvers: %+v", detail.ParticipantLabels)
		}
		steps := remote.sent.Nodes
		if receipt["submissionStatus"] != "accepted" || remote.submits != before+1 || len(steps) != 1 || steps[0].Mode != "all" || fmt.Sprint(steps[0].AccountIDs) != fmt.Sprint([]int64{second.id, first.id, second.id}) {
			t.Fatalf("wrong chosen approvers: %+v %+v", receipt, steps)
		}
	})
}
