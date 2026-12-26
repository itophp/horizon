//go:build integration

package tests

import (
	"encoding/json"
	"strings"
	"testing"

	"horizon/applications/approval"
	"horizon/deployment"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestApprovalInboxParticipantScope(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	plugin := approval.Plugin{Core: governance.New(h.pool, h.iam, governance.Options{})}
	if err := plugin.Start(ctx); err != nil {
		t.Fatal(err)
	}
	h.ok(t, h.root, "application.runtime.installation.install", map[string]any{"pluginId": "builtin:approval", "version": plugin.Manifest().Version})
	h.ok(t, h.root, "application.runtime.installation.enable", map[string]any{"pluginId": "builtin:approval", "revision": 1})
	owner := approvalMember(t, h, "inbox-submitter")
	participant := approvalMember(t, h, "inbox-processor")
	outsider := approvalMember(t, h, "inbox-observer")
	peer := approvalMember(t, h, "inbox-peer")
	visitor := projectActor{ctx: identity.WithAnonymousPrincipal(identity.WithInteractiveTenant(ctx, "tenant-a"))}
	for name, input := range map[string]map[string]any{
		"approval.inbox.list": {"box": "pending"},
		"approval.inbox.get":  {"box": "pending", "instanceId": "mine"},
	} {
		res, err := h.callWith(t, visitor, name, input, "", contracts.OriginAnonymous)
		rejected(t, res, err, "not_found")
	}
	foreign, err := identity.BootstrapWithTenantProvisioning(ctx, h.pool, "tenant-b", "inbox-other-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	const design = `{"title":"Trip","groupName":"Admin","summaryFields":["place","hidden"],"fields":[{"type":"text","label":"Place","key":"place"},{"type":"text","label":"Hidden","key":"hidden"}]}`
	seed := func(tenant, id string, applicant int64) {
		t.Helper()
		_, err := h.pool.Exec(ctx, `WITH t AS (
   INSERT INTO approval_templates(tenant_id,owner_id,template_code,title,revision,design) VALUES($1,$2,'trip','Trip',1,'{}') RETURNING id
  ), v AS (
   INSERT INTO approval_template_versions(tenant_id,template_id,version,design) SELECT $1,id,1,$3::jsonb FROM t RETURNING id
  ) INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,external_no,snapshot)
    SELECT $4,$1,$2,id,'test','123','{}' FROM v`, tenant, applicant, design, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	seed("tenant-a", "mine", owner.id)
	seed("tenant-b", "foreign", foreign.ID)
	update := func(status, action, submission, mode string) {
		t.Helper()
		snapshot := map[string]any{
			"submissionStatus": submission, "syncStatus": "partial", "fieldIds": map[string]string{"hidden": "X"},
			"values": map[string]any{"place": "Chengdu", "hidden": "secret hidden", "unlisted": "secret private"},
			"nodes":  []any{map[string]any{"accountIds": []int64{outsider.id}}}, "ccAccountIds": []int64{outsider.id},
			"detail": map[string]any{
				"businessStatus": status, "syncedAt": "2026-01-02T09:00:00Z", "Form": map[string]any{"X": map[string]bool{"Hidden": true}},
				"ccAccountIds": []int64{participant.id, owner.id, 0}, "nodes": []any{map[string]any{
					"id": "n1", "mode": mode, "participants": []any{
						map[string]any{"accountId": participant.id, "status": action, "time": "2026-01-02T08:00:00Z", "opinion": "mine"},
						map[string]any{"accountId": peer.id, "status": "approved", "opinion": "secret peer"},
						map[string]any{"accountId": outsider.id, "status": "not_acted", "opinion": "secret future"},
						map[string]any{"accountId": 0, "status": "pending", "opinion": "secret unresolved"},
					},
				}},
			},
		}
		// Deliberately duplicate the participant ID into another tenant's snapshot.
		if _, err := h.pool.Exec(ctx, `UPDATE approval_instances SET snapshot=$1 WHERE id IN ('mine','foreign')`, snapshot); err != nil {
			t.Fatal(err)
		}
	}
	list := func(actor projectActor, box string, want int, filter map[string]any) []map[string]any {
		t.Helper()
		input := map[string]any{"box": box}
		for k, v := range filter {
			input[k] = v
		}
		got := decodePayload[struct{ Items []map[string]any }](t, h.ok(t, actor, "approval.inbox.list", input).Data).Items
		if len(got) != want || (want == 1 && got[0]["instanceId"] != "mine") {
			t.Fatalf("unexpected %s items: %v", box, got)
		}
		return got
	}
	denied := func(actor projectActor, box, id string) {
		t.Helper()
		if _, err := h.call(t, actor, "approval.inbox.get", map[string]any{"box": box, "instanceId": id}); err == nil {
			t.Fatalf("unauthorized %s read of %s", box, id)
		}
	}
	update("pending", "pending", "accepted", "all")
	item := list(participant, "pending", 1, map[string]any{"applicantSearch": "SUBMITTER", "applicantId": owner.id})[0]
	if item["applicantCode"] != owner.name || item["groupName"] != "Admin" || item["firstSeenAt"] != "" || item["processedAt"] != "" {
		t.Fatal(item)
	}
	list(participant, "pending", 0, map[string]any{"applicantId": outsider.id})
	list(participant, "pending", 0, map[string]any{"applicantSearch": "absent"})
	list(participant, "cc", 0, nil)
	list(participant, "processed", 0, nil)
	list(outsider, "pending", 0, nil)
	denied(outsider, "pending", "mine")
	denied(participant, "cc", "mine")
	denied(participant, "pending", "foreign")
	denied(participant, "pending", "")
	denied(peer, "pending", "mine")
	list(peer, "processed", 1, nil)
	h.ok(t, peer, "approval.inbox.get", map[string]any{"box": "processed", "instanceId": "mine"})
	h.ok(t, participant, "approval.inbox.get", map[string]any{"box": "pending", "instanceId": "mine"})
	if _, err := h.call(t, participant, "approval.instance.get", map[string]any{"instanceId": "mine"}); err == nil {
		t.Fatal("participant got applicant detail")
	}
	if _, err := h.call(t, participant, "approval.attachment.get", map[string]any{"instanceId": "mine", "attachmentId": "form-1"}); err == nil {
		t.Fatal("participant got applicant file")
	}
	update("pending", "pending", "accepted", "any")
	list(participant, "pending", 0, nil)
	update("pending", "transferred", "accepted", "all")
	denied(participant, "pending", "mine")
	item = list(participant, "processed", 1, nil)[0]
	if item["myStatus"] != "transferred" || item["processedAt"] != "2026-01-02T08:00:00Z" || item["businessStatus"] != "pending" {
		t.Fatal(item)
	}
	detail := h.ok(t, participant, "approval.inbox.get", map[string]any{"instanceId": "mine", "box": "processed"}).Data
	mine := h.ok(t, owner, "approval.instance.list", map[string]any{}).Data
	for _, value := range []any{item, detail, mine} {
		raw, err := json.Marshal(value)
		if err != nil || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), "Chengdu") || strings.Contains(string(raw), "accountIds") {
			t.Fatal("unauthorized or missing summary", string(raw), err)
		}
	}
	update("approved", "approved", "accepted", "all")
	list(participant, "cc", 1, nil)
	h.ok(t, participant, "approval.inbox.get", map[string]any{"box": "cc", "instanceId": "mine"})
	// The applicant can also be a confirmed recipient without being an approver.
	list(owner, "cc", 1, nil)
	list(owner, "processed", 0, nil)
	h.ok(t, owner, "approval.inbox.get", map[string]any{"box": "cc", "instanceId": "mine"})
	denied(owner, "processed", "mine")
	list(outsider, "cc", 0, nil)
	denied(outsider, "cc", "mine")
	update("revoked", "pending", "accepted", "all")
	list(participant, "pending", 0, nil)
	list(participant, "cc", 0, nil)
	update("pending", "pending", "unknown", "all")
	list(participant, "pending", 0, nil)
	denied(participant, "pending", "mine")
}
