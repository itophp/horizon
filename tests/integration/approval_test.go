//go:build integration

package tests

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"horizon/applications/approval"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/approvaldb"
)

// The shared h.account fixture always creates a role, even with zero grants.
func approvalMember(t *testing.T, h *projectHarness, username string) projectActor {
	t.Helper()
	id, err := dbgen.New(h.pool).IAMCreateAccount(t.Context(), dbgen.IAMCreateAccountParams{
		TenantID: "tenant-a", Username: username, PasswordHash: "not-a-real-hash", Status: "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	member, err := h.iam.PrincipalForTask(t.Context(), "tenant-a", id)
	if err != nil {
		t.Fatal(err)
	}
	if !member.IsAuthenticatedMember() || member.Account.IsAdmin || len(member.Grants) != 0 {
		t.Fatal("expected an active member without roles or grants")
	}
	return projectActor{id: id, name: username, ctx: identity.WithPrincipal(t.Context(), member)}
}

func TestApprovalTemplateWorkspace(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	const installation = "builtin:approval"
	var revision int64
	h.ok(t, h.root, "application.runtime.installation.install", map[string]any{"pluginId": installation, "version": "1.7.3"})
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
	design["groupName"], design["icon"] = "Procurement", "lucide:package-open"
	design["fields"] = append(design["fields"].([]any), map[string]any{
		"key": "transport", "type": "single", "label": "Transport", "required": false,
		"options": []any{map[string]any{"key": "air", "label": "Air"}}, "print": true,
	})
	branch := design["branches"].([]any)[0].(map[string]any)
	branch["nodes"] = append(branch["nodes"].([]any), map[string]any{
		"selector": "multi_account", "mode": "sequential", "members": []any{map[string]any{"selector": "account", "accountId": 205}},
	})
	verifyDirectSuggestion(t, h, design)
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
	outsider := approvalMember(t, h, "applicant-only")
	t.Run("members see daily pages without template management", func(t *testing.T) {
		app := decodePayload[ar.ApplicationV2](t, h.ok(t, outsider, "application.runtime.resolve", map[string]any{"applicationId": "approval"}).Data)
		if app.Protocol == nil || len(app.Navigation) != 1 || app.Navigation[0].PageID != "approval.home" {
			t.Fatal("expected a single approval entry")
		}
		pages := map[string]string{}
		for _, page := range app.Protocol.Pages {
			pages[page.Route] = page.Permission
		}
		for _, route := range []string{
			"/approval", "/approval/apply", "/approval/apply/:versionId", "/approval/instances", "/approval/instances/:instanceId",
			"/approval/inbox/pending", "/approval/inbox/pending/:instanceId", "/approval/inbox/processed", "/approval/inbox/processed/:instanceId",
			"/approval/inbox/cc", "/approval/inbox/cc/:instanceId",
		} {
			if pages[route] != ar.AuthenticatedPermission {
				t.Errorf("member page %s missing or restricted: %q", route, pages[route])
			}
		}
		for _, route := range []string{"/approval/management", "/approval/templates", "/approval/editor/:templateId"} {
			if _, shown := pages[route]; shown {
				t.Errorf("template management page exposed: %s", route)
			}
		}
	})
	for name, in := range map[string]map[string]any{
		"approval.template.list": nil, "approval.template.get": get, "approval.template.update": update,
	} {
		res, err := h.call(t, outsider, name, in)
		rejected(t, res, err, "forbidden")
	}
	if got := decodePayload[struct{ Revision int }](t, h.ok(t, other, "approval.template.get", get).Data); got.Revision != 1 {
		t.Fatalf("authorized designer read revision %d", got.Revision)
	}
	if _, err := h.call(t, other, "approval.template.suggest", map[string]any{"design": design, "locale": "en", "sourceText": "test"}); err == nil {
		t.Fatal("unauthorized suggestion")
	}
	list := func() map[string]any {
		t.Helper()
		items := decodePayload[struct{ Items []map[string]any }](t, h.ok(t, other, "approval.template.list", nil).Data).Items
		if len(items) != 1 || items[0]["templateCode"] != design["templateCode"] || items[0]["groupName"] != "Procurement" || items[0]["icon"] != "lucide:package-open" || items[0]["design"] != nil {
			t.Fatalf("unexpected template projection: %+v", items)
		}
		return items[0]
	}
	if item := list(); item["publicationStatus"] != "draft" || item["publishedVersion"] != nil || item["hasUnpublishedChanges"] != true || item["canDescribe"] != false {
		t.Fatalf("expected an unpublished design: %+v", item)
	}
	foreignAccount, err := identity.BootstrapWithTenantProvisioning(ctx, h.pool, "tenant-b", "foreign-template-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := h.iam.PrincipalForTask(ctx, "tenant-b", foreignAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := projectActor{id: foreignAccount.ID, ctx: identity.WithPrincipal(ctx, principal)}
	h.ok(t, foreign, "application.runtime.installation.install", map[string]any{"pluginId": installation, "version": "1.7.3"})
	h.ok(t, foreign, "application.runtime.installation.enable", map[string]any{"pluginId": installation, "revision": 1})
	if len(decodePayload[struct{ Items []any }](t, h.ok(t, foreign, "approval.template.list", nil).Data).Items) != 0 {
		t.Fatal("other tenant discovered a template")
	}
	res, err := h.call(t, foreign, "approval.template.get", get)
	rejected(t, res, err, "not_found")
	res, err = h.call(t, foreign, "approval.template.update", update)
	rejected(t, res, err, "conflict")

	t.Run("design references are tenant scoped and leave ordinary name resolution restricted", func(t *testing.T) {
		type obj = map[string]any
		const lookup = "approval.template.references"
		editor := h.account(t, "directory-editor", lookup, "approval.template.update")
		seedTenantRole(t, h.pool, "tenant-a", "editor-own-directory", h.root.id, editor.id, []*genidentity.PermissionGrant{
			{Permission: "identity.accounts.read", Effect: "allow", Scope: "OWN"},
			{Permission: "identity.organizations.read", Effect: "allow", Scope: "OWN"},
		})
		p, err := h.iam.PrincipalForTask(ctx, "tenant-a", editor.id)
		if err != nil {
			t.Fatal(err)
		}
		editor.ctx = identity.WithPrincipal(ctx, p)
		inactive := h.account(t, "inactive-designer")
		if _, err := h.pool.Exec(ctx, "UPDATE iam_accounts SET status='inactive' WHERE tenant_id='tenant-a' AND id=$1", inactive.id); err != nil {
			t.Fatal(err)
		}
		localOrg := createMembershipTestDepartment(t, h, h.root, "Local", "local").OrganizationID
		foreignOrg := createMembershipTestDepartment(t, h, foreign, "Foreign", "foreign").OrganizationID
		find := func(query obj) []obj {
			t.Helper()
			return decodePayload[struct{ Items []obj }](t, h.ok(t, editor, lookup, query).Data).Items
		}
		for _, test := range []struct {
			source string
			id     int64
			extra  []any
		}{
			{"accounts", other.id, []any{inactive.id, foreign.id}},
			{"organizations", localOrg, []any{foreignOrg}},
		} {
			query := obj{"source": test.source, "search": "", "ids": append(test.extra, test.id)}
			query["purpose"] = "design"
			items := find(query)
			if len(items) != 1 || items[0]["id"] != float64(test.id) || len(items[0]) != 3 || items[0]["label"] == "" || items[0]["code"] == "" {
				t.Fatalf("unexpected %s design options: %+v", test.source, items)
			}
			delete(query, "purpose")
			if items := find(query); len(items) != 0 {
				t.Fatalf("ordinary %s lookup expanded beyond OWN: %+v", test.source, items)
			}
		}
		search := obj{"source": "accounts", "purpose": "design", "search": "other-designer", "ids": []any{}}
		if items := find(search); len(items) != 1 || items[0]["id"] != float64(other.id) {
			t.Fatalf("active designer with no department was not searchable: %+v", items)
		}
		res, err := h.call(t, other, lookup, search)
		rejected(t, res, err, "forbidden")
		labelsOnly := h.account(t, "labels-only", lookup)
		res, err = h.call(t, labelsOnly, lookup, search)
		rejected(t, res, err, "forbidden")
		for _, source := range []string{"roles", "departments"} {
			res, err := h.call(t, editor, lookup, obj{"source": source, "purpose": "design", "search": "", "ids": []any{}})
			rejected(t, res, err, "forbidden")
		}
	})

	results := make(chan error, 2)
	for i := range 2 {
		go func() {
			_, err := h.callWith(t, other, "approval.template.update", update, fmt.Sprintf("edit-%d", i), contracts.OriginHumanUI)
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
	var owner int64
	if err = h.pool.QueryRow(ctx, "SELECT owner_id FROM approval_templates WHERE tenant_id='tenant-a'").Scan(&owner); err != nil || owner != h.root.id {
		t.Fatalf("creator changed after another designer edited the template: %d, %v", owner, err)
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
	receipt := func(connection, status string) {
		t.Helper()
		if _, err := h.pool.Exec(ctx, `INSERT INTO approval_publications(tenant_id,version_id,connection_key,config_revision,request_id,result)
 VALUES('tenant-a',$1,$2,1,'publish',jsonb_build_object('status',$3::text))`, version, connection, status); err != nil {
			t.Fatal(err)
		}
	}
	receipt("a", "active")
	snapshot := approvaldb.MyPublicationParams{TenantID: "tenant-a", TemplateCode: design["templateCode"].(string), OwnerID: other.id, Version: 1}
	if _, err := approvaldb.New(h.pool).MyPublication(ctx, snapshot); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("sharing the editor changed the AI description boundary: %v", err)
	}
	snapshot.OwnerID = h.root.id
	if _, err := approvaldb.New(h.pool).MyPublication(ctx, snapshot); err != nil {
		t.Fatalf("creator could not load the published design for a description: %v", err)
	}
	if item := list(); item["publicationStatus"] != "active" || item["publishedVersion"] != float64(1) || item["hasUnpublishedChanges"] != false {
		t.Fatalf("draft revision 2 should match published version 1: %+v", item)
	}
	design["title"] = "Revised title"
	h.ok(t, other, "approval.template.update", map[string]any{"design": design, "expectedRevision": 2})
	if item := list(); item["publicationStatus"] != "changed" || item["publishedVersion"] != float64(1) || item["hasUnpublishedChanges"] != true {
		t.Fatalf("unpublished edit not detected: %+v", item)
	}
	receipt("b", "failed")
	if item := list(); item["publicationStatus"] != "partial" || item["publishedVersion"] != float64(1) {
		t.Fatalf("mixed target statuses: %+v", item)
	}
	receipt("c", "unknown")
	if item := list(); item["publicationStatus"] != "unknown" || item["publishedVersion"] != float64(1) {
		t.Fatalf("unconfirmed target was hidden: %+v", item)
	}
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

func verifyDirectSuggestion(t *testing.T, h *projectHarness, design map[string]any) {
	t.Helper()
	// Echo only the aliased design actually sent to the local model.
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []struct{ Content string } }
		var input struct{ Design map[string]any }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 ||
			json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil || input.Design == nil {
			t.Error("invalid approval suggestion request")
			http.Error(w, "request", 400)
			return
		}
		reply, err := json.Marshal(map[string]any{"design": input.Design, "unresolved": []string{}})
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err = json.NewEncoder(w).Encode(map[string]any{"id": "test", "choices": []any{map[string]any{
			"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": string(reply)},
		}}}); err != nil {
			t.Error(err)
		}
	}))
	defer model.Close()
	changes := aiConfigChanges(t, map[string]any{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "synthetic-local-model"})
	h.ok(t, h.root, "ai.config.save", decodePayload[map[string]any](t, map[string]any{"baseRevision": 0, "changes": changes}))
	const action = "approval.template.suggest"
	in := map[string]any{"design": design, "locale": "en", "sourceText": "test"}
	human := h.ok(t, h.root, action, in)
	agent, err := h.callWith(t, h.root, action, in, "", contracts.OriginAgent)
	succeeded(t, agent, err)
	if !reflect.DeepEqual(decodePayload[map[string]any](t, human.Data), decodePayload[map[string]any](t, agent.Data)) {
		t.Fatal("suggestions differed by channel")
	}
	result, err := h.callWith(t, h.root, action, in, "", contracts.OriginAPI)
	rejected(t, result, err, "forbidden")
}
