//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"horizon/internal/repository/dbgen"
	"strings"
	"testing"
	"time"

	"horizon/applications/approval"
	"horizon/applications/approval/port"
	wecomapproval "horizon/applications/wecom/approval"
	"horizon/applications/wecom/channel"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
)

type syncProvider struct {
	channel.Provider
	detail       channel.Detail
	reads        int
	fault        error
	cursors      []string
	beforeReturn func()
}

func (p *syncProvider) ApprovalNumbers(_ context.Context, _, _ time.Time, cursor string) ([]string, string, error) {
	p.cursors = append(p.cursors, cursor)
	if cursor == "" {
		return []string{"other"}, "resume", nil
	}
	if p.fault != nil {
		return nil, "", p.fault
	}
	return []string{"00123"}, "", nil
}

func (p *syncProvider) Detail(_ context.Context, _ string) (channel.Detail, error) {
	p.reads++
	detail := p.detail
	if hook := p.beforeReturn; hook != nil {
		p.beforeReturn = nil
		hook()
	}
	return detail, p.fault
}

func wecomTestSettings() map[string]any {
	return map[string]any{
		"wecom.corpId": "corp", "wecom.agentId": "42", "wecom.secret": "not-real",
	}
}

// The application settings integration test exercises the complete draft and
// publish path. Seed its sealed workspace representation for transport tests.
func syncTestConfig(t *testing.T, h *projectHarness, overrides map[string]string) *channel.Store {
	t.Helper()
	core := governance.New(h.pool, h.iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	if err := core.EnsureScope(t.Context(), core.Q, "tenant-a", governance.Target{Key: "workspace:0", Kind: "workspace"}); err != nil {
		t.Fatal(err)
	}
	values := wecomTestSettings()
	for k, v := range overrides {
		values["wecom."+k] = v
	}
	for k, v := range values {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if core.Definition(k).Secret {
			sealed, err := core.Seal("tenant-a", "workspace:0", k, string(raw))
			if err != nil {
				t.Fatal(err)
			}
			raw, err = json.Marshal(sealed)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := core.Q.GovSetValue(t.Context(), dbgen.GovSetValueParams{TenantID: "tenant-a", ScopeKey: "workspace:0", ConfigKey: k, ValueJson: raw}); err != nil {
			t.Fatal(err)
		}
	}
	return &channel.Store{Core: core}
}

func TestApprovalSyncInbox(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	cfg := syncTestConfig(t, h, nil)
	var remote *syncProvider
	p := approval.NewPlugin(governance.New(h.pool, h.iam, governance.Options{}), wecomapproval.Directory{Store: cfg, Provider: func(*channel.Connection) channel.Provider { return remote }})
	if err := p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	install := "builtin:approval"
	h.ok(t, h.root, "application.runtime.installation.install", map[string]any{"pluginId": install, "version": p.Manifest().Version})
	h.ok(t, h.root, "application.runtime.installation.enable", map[string]any{"pluginId": install, "revision": 1})
	enableWeCom(t, h)
	remote = &syncProvider{detail: channel.Detail{
		Number: "00123", Template: "x", Status: 2, Applicant: json.RawMessage(`{"userid":"applicant"}`),
		Records:  json.RawMessage(`[{"details":[{"approver":{"userid":"approver"},"speech":"yes","sp_status":2,"media_id":["opinion-secret"]}]}]`),
		Comments: json.RawMessage(`[{"commentid":"c1","commentUserInfo":{"userid":"approver"},"commentcontent":"first","media_id":["comment-secret"]}]`),
		Copies:   json.RawMessage(`[{"userid":"approver"}]`),
	}}
	config, err := cfg.Resolve(ctx, h.pool, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := config.ForOrganization("tenant-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	notify := func(event string) error {
		return p.ReceiveNotice(ctx, h.gw, "tenant-a", port.Notice{Connection: conn.Key(), Number: "00123", EventKey: "wecom:" + event})
	}
	for range 2 {
		if err := notify("unassociated"); err != nil {
			t.Fatal(err)
		}
	}
	syncNow := func() {
		t.Helper()
		if err := p.SyncPending(ctx, h.gw, "tenant-a"); err != nil {
			t.Fatal(err)
		}
	}
	syncNow()
	if remote.reads != 0 {
		t.Fatal("unassociated event read an external order")
	}
	_, err = h.pool.Exec(ctx, `WITH t AS (
 INSERT INTO approval_templates(tenant_id,owner_id,template_code,title,revision,design) VALUES('tenant-a',$1,'purchase','Purchase',1,'{}') RETURNING id
 ), v AS (
 INSERT INTO approval_template_versions(tenant_id,template_id,version,design)
 SELECT 'tenant-a',id,1,'{"title":"Purchase","fields":[]}' FROM t RETURNING id
 )
 INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,external_no,snapshot)
 SELECT 'i-a','tenant-a',$1,id,$2,'00123','{"submissionStatus":"accepted","externalTemplateId":"x","configRevision":1,"values":{"item":"test"}}'::jsonb || jsonb_build_object('externalParticipants',jsonb_build_object($3::text,'applicant','99999999','approver')) FROM v`, h.root.id, conn.Key(), fmt.Sprint(h.root.id))
	if err != nil {
		t.Fatal(err)
	}
	// The accepted order must be discoverable through polling alone.
	if _, err = h.pool.Exec(ctx, "DELETE FROM approval_inbox WHERE tenant_id='tenant-a' AND event_key='wecom:unassociated'"); err != nil {
		t.Fatal(err)
	}
	tick := time.Now().Truncate(time.Minute).Add(-time.Minute)
	if err = p.Reconcile(ctx, h.gw, "tenant-a", tick); err != nil {
		t.Fatal(err)
	}
	if err = p.Reconcile(ctx, h.gw, "tenant-a", tick); err != nil {
		t.Fatal(err)
	}
	syncNow()
	syncNow()
	if remote.reads != 1 {
		t.Fatalf("got %d reads after replay", remote.reads)
	}
	input := map[string]any{"instanceId": "i-a"}
	get := func() string {
		t.Helper()
		data, err := json.Marshal(h.ok(t, h.root, "approval.instance.get", input).Data)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	read := get()
	for _, want := range []string{`"businessStatus":"approved"`, `"origin":"comment"`, `"origin":"opinion"`, `"ccAccountIds":[99999999]`, `"opinion":"yes"`} {
		if !strings.Contains(read, want) || strings.Contains(read, "secret") {
			t.Fatalf("incorrect or unredacted projection %s", read)
		}
	}
	other := h.account(t, "another-sync-user", "approval.instance.get", "approval.attachment.get")
	if _, err = h.call(t, other, "approval.instance.get", input); err == nil {
		t.Fatal("other user's instance disclosed")
	}
	if _, err = h.call(t, other, "approval.attachment.get", map[string]any{"instanceId": "i-a", "attachmentId": "form-1"}); err == nil {
		t.Fatal("attachment disclosed")
	}
	if _, err = h.call(t, h.root, "approval.sync.apply", input); err == nil {
		t.Fatal("human called worker")
	}
	refresh := func(key string) {
		t.Helper()
		res, err := h.callWith(t, h.root, "approval.instance.refresh", map[string]any{"instanceId": "i-a", "requestId": key}, key, contracts.OriginHumanUI)
		succeeded(t, res, err)
		syncNow()
	}
	remote.detail.Comments = json.RawMessage(`[{"commentid":"c1","commentUserInfo":{"userid":"approver"},"commentcontent":"first"},{"commentid":"c2","commentUserInfo":{"userid":"approver"},"commentcontent":"second"}]`)
	remote.detail.Process = json.RawMessage(`{"node_list":[{"node_type":1,"sub_node_list":[{"userid":"approver","speech":"updated","sp_yj":2,"media_ids":["opinion-secret"]}]},{"node_type":2,"sub_node_list":[{"userid":"approver"}]}]}`)
	refresh("refresh-01")
	if read = get(); !strings.Contains(read, "second") || !strings.Contains(read, `"status":"approved"`) || strings.Contains(read, `"opinion":"yes"`) || strings.Contains(read, "secret") {
		t.Fatal("modern process, same-status comment or media projection incorrect", read)
	}
	count := func(want int) {
		t.Helper()
		var n int
		if err := h.pool.QueryRow(ctx, "SELECT count(*) FROM cap_outbox WHERE event_type='approval.instance.statusChanged' AND tenant_id='tenant-a'").Scan(&n); err != nil || n != want {
			t.Fatalf("status events %d want %d %v", n, want, err)
		}
	}
	count(1)
	now := time.Now().Add(time.Minute)
	if err = p.Reconcile(ctx, h.gw, "tenant-a", now); err != nil {
		t.Fatal(err)
	}
	syncNow()
	if remote.reads != 2 {
		t.Fatal("read unrelated order")
	}
	remote.fault = channel.ErrRateLimited
	if err = p.Reconcile(ctx, h.gw, "tenant-a", now.Add(time.Minute)); err == nil {
		t.Fatal("scan failure ignored")
	}
	remote.fault = nil
	if err = p.Reconcile(ctx, h.gw, "tenant-a", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	syncNow()
	if strings.Join(remote.cursors, ",") != ",resume,resume" || remote.reads != 3 {
		t.Fatal("lost scan position", remote.cursors, remote.reads)
	}
	count(1)
	// Simulate a second worker committing a newer result between the first
	// worker's channel read and its transactional update.
	res, err := h.callWith(t, h.root, "approval.instance.refresh", map[string]any{"instanceId": "i-a", "requestId": "refresh-02"}, "refresh-02", contracts.OriginHumanUI)
	succeeded(t, res, err)
	remote.detail.Status = 1
	remote.beforeReturn = func() {
		remote.detail.Status = 6
		syncNow()
	}
	if err = p.SyncPending(ctx, h.gw, "tenant-a"); err == nil || !strings.Contains(get(), `"businessStatus":"revoked"`) {
		t.Fatal("late read overwrote newer result")
	}
	count(2)
	// A disabled app still owns outstanding external receipts. New user calls
	// stay gated while inbox events are applied by the system worker.
	for i, pack := range []string{"builtin:wecom", "builtin:approval"} {
		h.ok(t, h.root, "application.runtime.installation.disable", map[string]any{"pluginId": pack, "revision": 2})
		before := remote.reads
		if err := notify(fmt.Sprint(12346 + i)); err != nil {
			t.Fatal(err)
		}
		syncNow()
		if remote.reads != before+1 {
			t.Fatal("disabled installation lost an event", pack)
		}
	}
	if _, err = h.call(t, h.root, "approval.instance.get", input); err == nil {
		t.Fatal("disabled approval application still accepts user actions")
	}
	for _, pack := range []string{"builtin:wecom", "builtin:approval"} {
		h.ok(t, h.root, "application.runtime.installation.enable", map[string]any{"pluginId": pack, "revision": 3})
	}
	remote.fault = channel.ErrRateLimited
	refresh("refresh-03")
	if read = get(); !strings.Contains(read, `"syncStatus":"failed"`) || !strings.Contains(read, `"businessStatus":"revoked"`) {
		t.Fatal(read)
	}
	count(2)
	h.ok(t, h.root, "application.runtime.installation.uninstall", map[string]any{"pluginId": "builtin:wecom", "revision": 4})
	if err := notify("after-uninstall"); err == nil {
		t.Fatal("uninstalled worker accepted an event")
	}
	if !strings.Contains(get(), "revoked") {
		t.Fatal("uninstall lost approval history")
	}

}

func enableWeCom(t *testing.T, h *projectHarness) {
	t.Helper()
	h.ok(t, h.root, "application.runtime.installation.install", map[string]any{"pluginId": "builtin:wecom", "version": "1.1.0"})
	h.ok(t, h.root, "application.runtime.installation.enable", map[string]any{"pluginId": "builtin:wecom", "revision": 1})
}
