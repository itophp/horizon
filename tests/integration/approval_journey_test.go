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
	"os"
	"strings"
	"testing"
)

type journeyProvider struct {
	syncProvider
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
	first := h.account(t, "purchase-one", "approval.instance.get", "approval.attachment.get")
	third := h.account(t, "purchase-three")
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
	syncTestConfig(t, h.root.id)
	path := os.Getenv("HORIZON_APPROVAL_CONFIG_FILE")
	config, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data := strings.NewReplacer("approval:", "approval:\n  timezone: Asia/Shanghai", "organization_ids: [1]", fmt.Sprintf("organization_ids: [%d]", a.OrganizationID), `"99999999": approver`, fmt.Sprintf("\"%d\": first\n        \"%d\": second\n        \"%d\": third", first.id, second.id, third.id), `{"1": "5"}`, fmt.Sprintf(`{"%d": "5","%d": "6"}`, a.ID, b.ID)).Replace(string(config))
	if err = os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	remote := &journeyProvider{}
	remote.detail = channel.Detail{Number: "00123", Template: "x", Status: 2, Applicant: json.RawMessage(`{"userid":"applicant"}`), Records: json.RawMessage(`[{"sp_status":2,"approverattr":1,"details":[{"approver":{"userid":"second"},"sp_status":2}]}]`)}
	var worker approval.Plugin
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
	type obj = map[string]any
	h.ok(t, h.root, "application.runtime.installation.install", obj{"pluginId": "builtin:approval", "version": "1.4.0"})
	h.ok(t, h.root, "application.runtime.installation.enable", obj{"pluginId": "builtin:approval", "revision": 1})
	enableWeCom(t, h)
	write := func(action, key string, in obj) obj {
		t.Helper()
		in["requestId"] = key
		r, err := h.callWith(t, h.root, "approval."+action, in, key, c.OriginHumanUI)
		if err != nil {
			t.Fatalf("%s: %v %+v", action, err, r)
		}
		return decodePayload[obj](t, r.Data)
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
	if len(options) != 1 || len(options[0].(obj)["departments"].([]any)) != 2 || remote.creates != 1 {
		t.Fatalf("options: %v", options)
	}
	quote := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 quote"))
	file := write("attachment.upload", "quote", obj{"name": "quote.pdf", "content": quote})
	values := obj{"purpose": "Equipment", "delivery": "2027-01-05", "quote": []any{file["id"]}, "items": []any{obj{"rowId": "row1", "name": "Laptop", "quantity": 2, "unitPrice": "6000.00"}, obj{"rowId": "row2", "name": "Monitor", "quantity": 1, "unitPrice": "1600.00"}}}
	draft := write("draft.save", "save-first", obj{"templateCode": design["templateCode"], "version": 1, "values": values})
	preview := func(key string, dept, supervisor, copyID int64) any {
		t.Helper()
		r := write("instance.preview", key, obj{"draftId": draft["draftId"], "expectedRevision": 1, "departmentId": dept})
		if r["total"] != "13600.00" || r["notifyType"] != float64(2) || r["nodes"].([]any)[0].(obj)["accountIds"].([]any)[0] != float64(supervisor) || r["ccAccountIds"].([]any)[0] != float64(copyID) {
			t.Fatalf("preview: %+v", r)
		}
		return r["previewId"]
	}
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
	if remote.uploads != 1 || remote.submits != 1 || remote.sent.NotifyType != 2 || remote.sent.DepartmentID != b.ID {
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
	if fmt.Sprint(evaluated["requiredKeys"]) != "[proof]" {
		t.Fatalf("requirements: %v", evaluated)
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
		next := func(id int64) {
			h.ok(t, h.root, "identity.departmentMembership.setSupervisor", obj{"departmentId": a.ID, "accountId": first.id, "supervisorAccountId": id})
		}
		node := obj{"nodeId": "line", "name": "Management", "selector": "supervisor_chain", "mode": "sequential", "levels": 2}
		branch := obj{"id": "main", "when": obj{"organizationId": a.OrganizationID, "departmentId": a.ID}, "nodes": []any{node}, "cc": []any{}}
		form := obj{"title": "Clock correction", "templateCode": "buka", "organizationIds": []any{a.OrganizationID},
			"fields": []any{obj{"key": "reason", "type": "text", "label": "Reason", "required": true}}, "branches": []any{branch}}
		pub := write("template.publish", "publish-buka", obj{"design": form})
		if pub["targets"].([]any)[0].(obj)["status"] != "active" {
			t.Fatalf("publication: %+v", pub)
		}
		d := write("draft.save", "save-buka", obj{"templateCode": "buka", "version": 1, "values": obj{"reason": "Clock offline"}})
		request := obj{"departmentId": a.ID, "draftId": d["draftId"], "expectedRevision": 1}
		checkLevel := func(key, reason string) {
			t.Helper()
			request["requestId"] = key
			res, err := h.callWith(t, h.root, "approval.instance.preview", request, key, c.OriginHumanUI)
			if c.Code(err) != "invalid" || res == nil || res.Issue == nil || res.Issue.Reason != reason || res.Issue.Constraint != "2" {
				t.Fatalf("%s: %v %+v", key, err, res)
			}
		}
		checkLevel("missing-link", "supervisorMissing")
		next(h.root.id)
		checkLevel("loop", "supervisorCycle")
		next(second.id)
		stale := write("instance.preview", "old-line", request)
		next(third.id)
		before := remote.submits
		submit := obj{"draftId": d["draftId"], "expectedRevision": 1, "previewId": stale["previewId"], "requestId": "changed-line"}
		_, err := h.callWith(t, h.root, "approval.instance.submit", submit, "changed-line", c.OriginHumanUI)
		if c.Code(err) != "conflict" || remote.submits != before {
			t.Fatalf("outdated chain submitted: %v", err)
		}
		fresh := write("instance.preview", "new-line", request)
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
		if remote.submits != before+1 || len(steps) != 2 || steps[0].Mode != "single" || steps[1].Mode != "single" || steps[0].AccountIDs[0] != first.id || steps[1].AccountIDs[0] != third.id {
			t.Fatalf("unexpected channel steps: %+v", steps)
		}
		next(second.id)
		checkSteps(read("instance.get", obj{"instanceId": receipt["instanceId"]})["planned"].([]any))
	})
}
