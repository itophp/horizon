//go:build integration

package tests

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"horizon/applications/approval"
	"horizon/applications/wecom"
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

func syncTestConfig(t *testing.T, account int64) *channel.Config {
	t.Helper()
	dir := filepath.ToSlash(t.TempDir())
	config := fmt.Sprintf(`approval:
  connections:
    - key: example
      tenant: tenant-a
      revision: 1
      provider: wecom
      organization_ids: [1]
      corp_id: corp
      agent_id: "42"
      secret_file: %s/secret
      account_userids:
        "%d": applicant
        "99999999": approver
      department_ids: {"1": "5"}
      callback:
        path: /notify
        token_file: %s/token
        encoding_aes_key_file: %s/aes
`, dir, account, dir, dir)
	for k, v := range map[string]string{"config": config, "secret": "not-real", "token": "test", "aes": base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))} {
		if err := os.WriteFile(dir+"/"+k, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HORIZON_APPROVAL_CONFIG_FILE", dir+"/config")
	cfg, err := channel.Load(dir + "/config")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func syncNotify(t *testing.T, h http.Handler, bad bool) int {
	t.Helper()
	return syncNotifyEvent(t, h, bad, "12345")
}
func syncNotifyEvent(t *testing.T, h http.Handler, bad bool, eventTime string) int {
	t.Helper()
	raw := `<xml><ToUserName>corp</ToUserName><AgentID>42</AgentID><MsgType>event</MsgType><Event>sys_approval_change</Event><CreateTime>` + eventTime + `</CreateTime><ApprovalInfo><SpNoStr>00123</SpNoStr><TemplateId>x</TemplateId><StatuChangeEvent>10</StatuChangeEvent></ApprovalInfo></xml>`
	msg := make([]byte, 20)
	binary.BigEndian.PutUint32(msg[16:], uint32(len(raw)))
	msg = append(msg, raw+"corp"...)
	n := 32 - len(msg)%32
	msg = append(msg, bytes.Repeat([]byte{byte(n)}, n)...)
	key := bytes.Repeat([]byte{7}, 32)
	b, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	cipher.NewCBCEncrypter(b, key[:16]).CryptBlocks(msg, msg)
	blob := base64.StdEncoding.EncodeToString(msg)
	parts := []string{"test", "12345", "nonce", blob}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	sig := hex.EncodeToString(sum[:])
	if bad {
		sig = "00"
	}
	req := httptest.NewRequest(http.MethodPost, "/notify?timestamp=12345&nonce=nonce&msg_signature="+sig, strings.NewReader("<xml><Encrypt>"+blob+"</Encrypt></xml>"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code
}

func TestApprovalSyncInbox(t *testing.T) {
	syncTestConfig(t, 1)
	h := newProjectHarness(t)
	ctx := t.Context()
	cfg := syncTestConfig(t, h.root.id)
	var remote *syncProvider
	p := approval.NewPlugin(governance.New(h.pool, h.iam, governance.Options{}), wecomapproval.Directory{Config: cfg, Provider: func(*channel.Connection) channel.Provider { return remote }})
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
	handler := wecom.Plugin{Config: cfg, Receive: wecomapproval.Receiver(p.ReceiveNotice)}.CallbackHandler(h.gw)
	if status := syncNotify(t, handler, true); status != 403 {
		t.Fatalf("bad signature %d", status)
	}
	for range 2 {
		if status := syncNotify(t, handler, false); status != 200 {
			t.Fatalf("notification %d", status)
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
		t.Fatal("unassociated callback read an external order")
	}
	_, err := h.pool.Exec(ctx, `WITH t AS (
 INSERT INTO approval_templates(tenant_id,owner_id,template_code,title,revision,design) VALUES('tenant-a',$1,'purchase','Purchase',1,'{}') RETURNING id
 ), v AS (
 INSERT INTO approval_template_versions(tenant_id,template_id,version,design)
 SELECT 'tenant-a',id,1,'{"title":"Purchase","fields":[]}' FROM t RETURNING id
 )
 INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,external_no,snapshot)
 SELECT 'i-a','tenant-a',$1,id,'example','00123','{"submissionStatus":"accepted","externalTemplateId":"x","configRevision":1,"values":{"item":"test"}}' FROM v`, h.root.id)
	if err != nil {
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
	// stay gated while signed callbacks are applied by the system worker.
	for i, pack := range []string{"builtin:wecom", "builtin:approval"} {
		h.ok(t, h.root, "application.runtime.installation.disable", map[string]any{"pluginId": pack, "revision": 2})
		before := remote.reads
		if status := syncNotifyEvent(t, handler, false, fmt.Sprint(12346+i)); status != 200 {
			t.Fatalf("callback during disable: %d", status)
		}
		syncNow()
		if remote.reads != before+1 {
			t.Fatal("disabled installation lost a callback", pack)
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
	if status := syncNotifyEvent(t, handler, false, "12348"); status != http.StatusServiceUnavailable {
		t.Fatalf("callback after uninstall: %d", status)
	}
	if !strings.Contains(get(), "revoked") {
		t.Fatal("uninstall lost approval history")
	}

}

func enableWeCom(t *testing.T, h *projectHarness) {
	t.Helper()
	h.ok(t, h.root, "application.runtime.installation.install", map[string]any{"pluginId": "builtin:wecom", "version": "1.0.0"})
	h.ok(t, h.root, "application.runtime.installation.enable", map[string]any{"pluginId": "builtin:wecom", "revision": 1})
}
