//go:build integration

package tests

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"horizon/applications/approval"
	wecomapproval "horizon/applications/wecom/approval"
	"horizon/applications/wecom/channel"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/approvaldb"
)

type boundFormProvider struct {
	channel.Provider
	form                    channel.Template
	creates, updates, reads int
	updateErr               error
}

func (p *boundFormProvider) CreateTemplate(_ context.Context, form channel.Template) (string, error) {
	p.creates++
	if p.creates > 1 {
		return "", &channel.APIError{Kind: channel.ErrRejected, Code: 301086}
	}
	p.form = form
	return "bound-form", nil
}

func (p *boundFormProvider) UpdateTemplate(_ context.Context, id string, form channel.Template) error {
	p.updates++
	if id != "bound-form" || !reflect.DeepEqual(form.Name, p.form.Name) {
		return channel.ErrRejected
	}
	if p.updateErr == nil {
		p.form = form
	}
	return p.updateErr
}

func (p *boundFormProvider) GetTemplate(_ context.Context, id string) (channel.Template, error) {
	p.reads++
	if id != "bound-form" {
		return channel.Template{}, channel.ErrUnavailable
	}
	return p.form, nil
}

type rejectingTemplateProvider struct {
	channel.Provider
	creates int
}

func (p *rejectingTemplateProvider) CreateTemplate(context.Context, channel.Template) (string, error) {
	p.creates++
	return "", fmt.Errorf("access_token=private-test-token: %w", &channel.APIError{Kind: channel.ErrRejected, Code: 301088})
}

func TestApprovalPublicationConfiguration(t *testing.T) {
	h := newProjectHarness(t)
	remote := &journeyProvider{}
	var provider channel.Provider = remote
	h = buildProjectHarness(t, h.pool, h.iam, h.rootAccount, func(_ *governance.Core, m *plugin.Manager) *plugin.Manager {
		instances := m.Plugins()
		for i, item := range instances {
			if p, ok := item.(approval.Plugin); ok {
				directory := p.Config.(wecomapproval.Directory)
				directory.Provider = func(*channel.Connection) channel.Provider { return provider }
				p.Config = directory
				if err := p.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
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
	h.ok(t, h.root, "application.runtime.installation.install", obj{"pluginId": "builtin:approval", "version": "1.7.3"})
	h.ok(t, h.root, "application.runtime.installation.enable", obj{"pluginId": "builtin:approval", "revision": 1})
	h.ok(t, h.root, "application.runtime.installation.install", obj{"pluginId": "builtin:wecom", "version": "1.1.0"})
	dept := createMembershipTestDepartment(t, h, h.root, "Engineering", "engineering")
	publicationInput := func(code string) obj {
		design := obj{
			"templateCode": code, "title": "Request", "organizationIds": []any{dept.OrganizationID},
			"fields": []any{obj{"key": "reason", "type": "text", "label": "Reason", "required": true}},
			"branches": []any{obj{
				"id": "main", "when": obj{"organizationId": dept.OrganizationID, "departmentId": dept.ID},
				"nodes": []any{obj{"selector": "direct_supervisor", "mode": "single"}}, "cc": []any{},
			}},
		}
		return obj{"design": design, "requestId": code}
	}
	publish := func(actor projectActor, code, want string) {
		t.Helper()
		res, err := h.callWith(t, actor, "approval.template.publish", publicationInput(code), code, contracts.OriginHumanUI)
		targets := decodePayload[struct {
			Targets []struct {
				OrganizationID int64
				Status, Reason string
			}
		}](t, succeeded(t, res, err).Data).Targets
		if want == "active" {
			if len(targets) != 1 || targets[0].OrganizationID != dept.OrganizationID || targets[0].Status != "active" || remote.creates != 1 {
				t.Fatal("three settings did not enable publication", targets)
			}
			return
		}
		if len(targets) != 1 || targets[0].OrganizationID != dept.OrganizationID || targets[0].Status != "failed" || targets[0].Reason != want {
			t.Fatalf("%s: expected failed/%s, got %+v", code, want, targets)
		}
		if remote.creates != 0 {
			t.Fatalf("%s: unexpectedly created a remote template", code)
		}
	}
	publish(h.root, "inactive", "channelInactive")
	h.ok(t, h.root, "application.runtime.installation.enable", obj{"pluginId": "builtin:wecom", "revision": 1})

	store := syncTestConfig(t, h, nil)
	if err := store.Core.Q.GovResetValue(t.Context(), dbgen.GovResetValueParams{TenantID: "tenant-a", ScopeKey: "workspace:0", ConfigKey: "wecom.secret"}); err != nil {
		t.Fatal(err)
	}
	publish(h.root, "incomplete", "wecom.secret")
	designer := h.account(t, "template-designer", "approval.template.publish", "identity.organizations.read")
	publish(designer, "restricted", "configuration")

	syncTestConfig(t, h, nil)
	publish(h.root, "three-fields", "active")

	t.Run("the shared template list preserves the AI description boundary", func(t *testing.T) {
		items := decodePayload[struct{ Items []obj }](t, h.ok(t, h.root, "approval.template.list", nil).Data).Items
		if len(items) != 4 {
			t.Fatalf("missing templates in the shared list: %+v", items)
		}
		for _, item := range items {
			if item["canDescribe"] != (item["templateCode"] != "restricted") {
				t.Fatalf("unexpected permission to describe a template: %+v", item)
			}
		}
	})

	t.Run("another authorized designer publishes an existing template once", func(t *testing.T) {
		const key = "retry-incomplete"
		in := publicationInput("incomplete")
		in["expectedRevision"], in["requestId"] = 1, key
		viewer := h.account(t, "template-viewer", "approval.template.list", "approval.template.get", "identity.organizations.read")
		res, err := h.callWith(t, viewer, "approval.template.publish", in, key, contracts.OriginHumanUI)
		rejected(t, res, err, "forbidden")
		for i := range 2 {
			res, err = h.callWith(t, designer, "approval.template.publish", in, key, contracts.OriginHumanUI)
			got := decodePayload[obj](t, succeeded(t, res, err).Data)
			if res.Replayed != (i == 1) || remote.creates != 2 || got["version"] != float64(2) || got["targets"].([]any)[0].(obj)["status"] != "active" {
				t.Fatalf("attempt %d: replayed=%v creates=%d receipt=%+v", i+1, res.Replayed, remote.creates, got)
			}
		}
		res, err = h.callWith(t, h.root, "approval.template.publish", in, key, contracts.OriginHumanUI)
		if err == nil || remote.creates != 2 {
			t.Fatalf("replay by a different publisher: %+v, creates=%d", res, remote.creates)
		}
	})

	t.Run("publication validates target and condition references without granting directory access", func(t *testing.T) {
		publisher := h.account(t, "publisher-only", "approval.template.publish")
		res, err := h.call(t, publisher, "approval.template.references", obj{"source": "accounts", "purpose": "design", "ids": []any{h.root.id}, "search": ""})
		rejected(t, res, err, "forbidden")

		input := func(key string, org, applicant int64) obj {
			in := publicationInput(key)
			design := in["design"].(obj)
			design["organizationIds"] = []any{org}
			branch := design["branches"].([]any)[0].(obj)
			branch["when"] = obj{"organizationId": org, "departmentId": 0}
			branch["condition"] = obj{"match": "all", "groups": []any{obj{"match": "all", "conditions": []any{
				obj{"source": "organization", "op": "in", "ids": []any{org}},
				obj{"source": "applicant", "op": "in", "ids": []any{applicant}},
			}}}}
			return in
		}
		before := remote.creates
		const missing = 1<<53 - 1
		res, err = h.callWith(t, publisher, "approval.template.publish", input("bad-org", missing, h.root.id), "bad-org", contracts.OriginHumanUI)
		rejected(t, res, err, "forbidden")
		res, err = h.callWith(t, publisher, "approval.template.publish", input("bad-member", dept.OrganizationID, missing), "bad-member", contracts.OriginHumanUI)
		rejected(t, res, err, "invalid")
		if remote.creates != before {
			t.Fatal("invalid publication references reached the channel")
		}

		in := input("design-directory", dept.OrganizationID, h.root.id)
		simulator := h.account(t, "template-simulator", "approval.template.references", "approval.template.simulate", "approval.template.update")
		h.ok(t, simulator, "approval.template.simulate", obj{"design": in["design"], "departmentId": dept.ID, "applicantId": h.root.id, "values": obj{"reason": "Test"}})
		res, err = h.callWith(t, publisher, "approval.template.publish", in, "design-directory", contracts.OriginHumanUI)
		got := decodePayload[obj](t, succeeded(t, res, err).Data)
		if got["targets"].([]any)[0].(obj)["status"] != "active" || remote.creates != before+1 {
			t.Fatalf("authorized publication with valid conditions: %+v", got)
		}
	})

	t.Run("replay preserves only the public rejection details", func(t *testing.T) {
		reject := &rejectingTemplateProvider{}
		provider = reject
		const key = "rejected-template"
		want := obj{
			"templateCode": key, "revision": float64(1), "version": float64(1),
			"targets": []any{obj{
				"organizationId": float64(dept.OrganizationID), "status": "failed", "reason": "rejected",
				"channelError": obj{"stage": "createTemplate", "code": float64(301088)},
			}},
		}
		for i := range 2 {
			res, err := h.callWith(t, h.root, "approval.template.publish", publicationInput(key), key, contracts.OriginHumanUI)
			got := decodePayload[obj](t, succeeded(t, res, err).Data)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("attempt %d: missing or unexpected fields in public rejection receipt", i+1)
			}
			if res.Replayed != (i == 1) || reject.creates != 1 {
				t.Fatalf("attempt %d: replayed=%v creates=%d", i+1, res.Replayed, reject.creates)
			}
		}

		retry := publicationInput("three-fields")
		retry["design"].(obj)["title"] = "Updated request"
		retry["expectedRevision"], retry["requestId"] = 1, "failed-republication"
		res, err := h.callWith(t, h.root, "approval.template.publish", retry, "failed-republication", contracts.OriginHumanUI)
		succeeded(t, res, err)
		items := decodePayload[struct{ Items []obj }](t, h.ok(t, h.root, "approval.template.list", nil).Data).Items
		for _, item := range items {
			if item["templateCode"] == "three-fields" {
				if item["publicationStatus"] != "failed" || item["publishedVersion"] != float64(1) || item["hasUnpublishedChanges"] != true {
					t.Fatalf("failed republish lost the previous active version: %+v", item)
				}
				return
			}
		}
		t.Fatal("missing republished template")
	})

	t.Run("changed fields update the verified form in place", func(t *testing.T) {
		bound := &boundFormProvider{}
		provider = bound
		form := publicationInput("buka")["design"].(obj)
		form["title"] = "补卡申请"
		reason := obj{"key": "reason", "type": "text", "label": "补卡原因", "required": true}
		date := obj{"key": "date", "type": "date", "label": "补卡日期", "required": true}
		when := obj{"key": "when", "type": "text", "label": "补卡时间", "required": true}
		file := obj{"key": "proof", "type": "file", "label": "证明附件", "required": false}
		form["fields"] = []any{reason, date, when, file}
		publishVersion := func(rev int, want string) obj {
			t.Helper()
			key := fmt.Sprintf("buka-%d", rev)
			in := obj{"design": form, "requestId": key}
			if rev > 0 {
				in["expectedRevision"] = rev
			}
			var target obj
			for i := range 2 {
				res, err := h.callWith(t, h.root, "approval.template.publish", in, key, contracts.OriginHumanUI)
				got := decodePayload[obj](t, succeeded(t, res, err).Data)
				target = got["targets"].([]any)[0].(obj)
				if res.Replayed != (i == 1) || got["version"] != float64(rev+1) || target["status"] != want {
					t.Fatalf("revision %d, attempt %d: %+v", rev, i, got)
				}
			}
			return target
		}
		checkLive := func(version int64) {
			t.Helper()
			rows, err := approvaldb.New(h.pool).CurrentPublications(t.Context(), approvaldb.CurrentPublicationsParams{
				TenantID: "tenant-a", Code: "buka", Organizations: []int64{dept.OrganizationID},
			})
			if err != nil || (version == 0 && len(rows) != 0) || (version > 0 && (len(rows) != 1 || rows[0].Version != version)) {
				t.Fatalf("expected live version %d, got %d rows, error %v", version, len(rows), err)
			}
		}
		publishVersion(0, "active")
		form["fields"] = []any{reason, when, file}
		when["type"] = "date"
		bound.updateErr = &channel.APIError{Kind: channel.ErrRejected, Code: 301086}
		failed := publishVersion(1, "failed")
		if !reflect.DeepEqual(failed["channelError"], obj{"stage": "updateTemplate", "code": float64(301086)}) {
			t.Fatalf("wrong update error: %v", failed)
		}
		checkLive(1)
		bound.updateErr = nil
		publishVersion(2, "active")
		checkLive(3)
		fields := bound.form.Content.Controls
		if len(fields) != 3 || fields[0].Property.ID != "Text-1" || fields[1].Property.Type != "Date" || fields[1].Property.ID == "Date-1" || fields[2].Property.ID != "File-1" {
			t.Fatalf("updated controls: %+v", fields)
		}
		form["groupName"] = "人事"
		publishVersion(3, "active")
		if bound.creates != 1 || bound.updates != 2 || bound.reads != 3 {
			t.Fatalf("expected only readback for local change, got %+v", bound)
		}
		when["type"] = "datetime"
		bound.updateErr = channel.ErrUnknown
		publishVersion(4, "unknown")
		checkLive(0)
		res, err := h.callWith(t, h.root, "approval.template.publish", obj{"design": form, "expectedRevision": 5, "requestId": "after-unknown"}, "after-unknown", contracts.OriginHumanUI)
		rejected(t, res, err, "conflict")
		if bound.creates != 1 || bound.updates != 3 || bound.reads != 3 {
			t.Fatalf("ambiguous write retried or replaced: %+v", bound)
		}
	})
}
