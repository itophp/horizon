//go:build integration

package tests

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"horizon/applications/approval"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
)

func TestApprovalTemplateWorkspace(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	const installation = "builtin:approval"
	var revision int64
	h.ok(t, h.root, "application.runtime.installation.install", map[string]any{"pluginId": installation, "version": "1.3.0"})
	if err := h.pool.QueryRow(ctx, "SELECT revision FROM runtime_installations WHERE tenant_id='tenant-a' AND plugin_id=$1", installation).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	h.ok(t, h.root, "application.runtime.installation.enable", map[string]any{"pluginId": installation, "revision": revision})
	plugin := approval.Plugin{Core: governance.New(h.pool, h.iam, governance.Options{})}
	if err := plugin.Start(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../docs/approval-center-a01/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		PublishInput struct{ Design map[string]any }
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	design := fixture.PublishInput.Design
	design["fields"] = append(design["fields"].([]any), map[string]any{
		"key": "transport", "type": "single", "label": "Transport", "required": false,
		"options": []any{map[string]any{"key": "air", "label": "Air"}}, "print": true,
	})
	branch := design["branches"].([]any)[0].(map[string]any)
	branch["nodes"] = append(branch["nodes"].([]any), map[string]any{
		"selector": "multi_account", "mode": "sequential", "members": []any{map[string]any{"selector": "account", "accountId": 205}},
	})
	if _, err := h.call(t, h.root, "approval.template.suggest", map[string]any{"design": design, "locale": "en", "sourceText": "test"}); contracts.Code(err) != "forbidden" {
		t.Fatalf("missing editor runtime must be refused: %v", err)
	}
	h.ok(t, h.root, "approval.template.references", map[string]any{"source": "accounts", "search": "", "ids": []any{h.root.id}})
	create := map[string]any{"design": design, "requestId": "create-01"}
	for range 2 {
		res, err := h.callWith(t, h.root, "approval.template.create", create, "create-01", contracts.OriginHumanUI)
		succeeded(t, res, err)
	}
	if err := plugin.Start(ctx); err != nil {
		t.Fatal(err)
	}
	get := map[string]any{"templateCode": design["templateCode"]}
	got := decodePayload[struct{ Design map[string]any }](t, h.ok(t, h.root, "approval.template.get", get).Data)
	wantJSON, err := json.Marshal(design)
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(got.Design)
	if err != nil || string(gotJSON) != string(wantJSON) {
		t.Fatal("draft did not preserve the editor configuration")
	}
	update := map[string]any{"design": design, "expectedRevision": 1}
	other := h.account(t, "other-designer", "approval.template.get", "approval.template.list", "approval.template.update")
	if _, err := h.call(t, other, "approval.template.get", get); err == nil {
		t.Fatal("another designer read private draft")
	}
	if _, err := h.call(t, other, "approval.template.update", update); err == nil {
		t.Fatal("another designer changed private draft")
	}
	if _, err := h.call(t, other, "approval.template.suggest", map[string]any{"design": design, "locale": "en", "sourceText": "test"}); err == nil {
		t.Fatal("unauthorized suggestion")
	}
	if len(decodePayload[struct{ Items []any }](t, h.ok(t, other, "approval.template.list", nil).Data).Items) != 0 {
		t.Fatal("draft list leaked")
	}
	results := make(chan error, 2)
	for i := range 2 {
		go func() {
			_, err := h.callWith(t, h.root, "approval.template.update", update, fmt.Sprintf("edit-%d", i), contracts.OriginHumanUI)
			results <- err
		}()
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatalf("expected one concurrent writer: %v %v", a, b)
	}
	for _, event := range []string{"approval.template.created", "approval.template.updated"} {
		var count int
		if err := h.pool.QueryRow(ctx, "SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type=$1", event).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected one %s event, got %d: %v", event, count, err)
		}
	}
	if got := decodePayload[struct{ Revision int }](t, h.ok(t, h.root, "approval.template.get", get).Data); got.Revision != 2 {
		t.Fatalf("revision %+v", got)
	}
	var version int64
	if err := h.pool.QueryRow(ctx, `INSERT INTO approval_template_versions(tenant_id,template_id,version,design)
 SELECT tenant_id,id,1,design FROM approval_templates RETURNING id`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	requireCode := func(err error, code string) {
		t.Helper()
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != code {
			t.Fatalf("want %s got %v", code, err)
		}
	}
	_, err = h.pool.Exec(ctx, `INSERT INTO approval_publications(tenant_id,version_id,connection_key,config_revision,request_id,result) VALUES('tenant-b',$1,'app',1,'publish','{}')`, version)
	requireCode(err, "23503")
	instance := func(id, key string) error {
		_, err := h.pool.Exec(ctx, `INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,external_no,snapshot) VALUES($1,'tenant-a',$2,$3,$4,'001','{}')`, id, h.root.id, version, key)
		return err
	}
	if err := instance("a", "enterprise-a"); err != nil {
		t.Fatal(err)
	}
	requireCode(instance("b", "enterprise-a"), "23505")
	if err := instance("b", "enterprise-b"); err != nil {
		t.Fatal(err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	insert := "INSERT INTO approval_submissions(tenant_id,instance_id,request_id,receipt) VALUES('tenant-a','a','request-1','{}')"
	if _, err = tx.Exec(ctx, insert); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, insert)
	requireCode(err, "23505")
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = h.pool.Exec(ctx, insert); err != nil {
		t.Fatal(err)
	}
}
