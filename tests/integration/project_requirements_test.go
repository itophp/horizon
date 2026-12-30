//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"horizon/applications/projects"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

const (
	reqSearch  = "project.requirement.planSearch"
	reqGet     = "project.requirement.workspaceGet"
	reqSave    = "project.requirement.batchApply"
	reqConfirm = "project.requirement.baselineConfirm"
)

const draftRequirements = `{"schemaVersion":1,"features":[{"id":"F1","name":"访客登记","version":"1","status":"add"}],
"flows":[{"id":"F1","name":"登记","version":"1","featureIds":["F1"]}],
"apps":[{"id":"A","name":"前台","version":"1","group":"OA"}],
"stories":[{"id":"S2","name":"同名","version":"1","description":"## confidential-req-body\n\n<资料> & Markdown","source":"表格!A1","acceptance":"允许接待"},
           {"id":"S1","name":"同名","version":"2","description":"","source":"","acceptance":""}],
"steps":[{"id":"D1","name":"接待","version":"1","flowId":"F1","appId":"A","role":"门岗","storyIds":["S2","S1"],"pageIds":[],"fieldIds":[],"edges":[{"id":"E","to":"D1","condition":""}]}],
"pages":[],"fields":[],"objects":[]}`

type requirementSnapshot struct {
	ID, Revision, ConfirmedBy int64
	Document, ConfirmedAt     string
}

// Exercise the installed tenant snapshot over the real HTTP resolver. A
// compiled module alone cannot show which tabs and actions a user receives.
func TestProjectRequirementRuntime(t *testing.T) {
	handler, pool, root := iamFixture(t)
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	resolve := func(actor iamClient) ar.ApplicationV2 {
		t.Helper()
		result := invokeCapability(t, actor, "application.runtime.resolve", map[string]any{"input": map[string]any{"applicationId": "projects"}})
		if result.Status != "succeeded" {
			t.Fatal(result.Status, result.ErrorCode)
		}
		app := decodePayload[ar.ApplicationV2](t, result.Data)
		if app.Protocol == nil || app.ApplicationVersion != "2.0.11.0" {
			t.Fatalf("unexpected installed projects version: %s", app.ApplicationVersion)
		}
		return app
	}
	panel := func(app ar.ApplicationV2) *ar.ComponentSpec {
		t.Helper()
		var find func(ar.Node) *ar.ComponentSpec
		find = func(node ar.Node) *ar.ComponentSpec {
			layout := node.Layout
			if node.Component != nil {
				if node.Component.Kind == "project-requirements" {
					return node.Component
				}
				layout = node.Component.Content
			}
			if layout != nil {
				for _, child := range layout.Children {
					if result := find(child); result != nil {
						return result
					}
				}
			}
			return nil
		}
		for _, page := range app.Protocol.Pages {
			if page.ID == "project.detail" {
				if page.LayoutVersion != ar.CurrentLayoutVersion {
					t.Fatalf("detail layout=%s", page.LayoutVersion)
				}
				return find(page.Root)
			}
		}
		t.Fatal("missing project detail page")
		return nil
	}
	assertActions := func(app ar.ApplicationV2, expected map[string]string) {
		t.Helper()
		component := panel(app)
		if component == nil {
			t.Fatal("missing requirements component")
		}
		got := map[string]string{}
		for _, binding := range component.Events {
			if binding.Action != "invoke" || (binding.IdempotencyKey != nil) != (binding.Event == "save" || binding.Event == "confirm") {
				t.Fatalf("wrong invocation policy for %s", binding.Event)
			}
			if len(binding.Payload.Fields) == 0 || binding.Payload.Fields[0].Target != "projectId" || binding.Payload.Fields[0].Value.Path != "route.id" {
				t.Fatalf("unscoped project binding for %s", binding.Event)
			}
			got[binding.Event] = binding.Target
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("unexpected actions: got %v, want %v", got, expected)
		}
	}
	assertActions(resolve(client), map[string]string{"plans": reqSearch + "@1.0.0", "load": reqGet + "@1.0.0", "save": reqSave + "@1.0.0", "confirm": reqConfirm + "@1.0.0"})
	rig := designRig{client: client, pool: pool, root: root.ID}
	reader := rig.reader(t, "req-reader", "project.list", "project.get", reqGet, reqSearch)
	assertActions(resolve(reader), map[string]string{"plans": reqSearch + "@1.0.0", "load": reqGet + "@1.0.0"})
}

func TestProjectRequirementLibraryWithoutPlans(t *testing.T) {
	h := newProjectHarness(t)
	const load = "project.requirement.libraryGet"
	const save = "project.requirement.librarySave"
	owner := h.account(t, "library-owner", projects.AdminPermission, load, save, reqSearch)
	outsider := h.account(t, "library-not-member", load, save)
	id := rowID(t, h.ok(t, owner, "project.create", map[string]any{"code": "LIB", "name": "Stories"}))
	scope := map[string]any{"projectId": id}
	const storiesOnly = `{"schemaVersion":1,"features":[],"flows":[],"apps":[],"steps":[],"pages":[],"fields":[],"objects":[],
		"stories":[{"id":"S1","name":"查询预约","role":"访客","version":"1","description":"想核对到访时间","source":"","acceptance":""}]}`
	body := map[string]any{"projectId": id, "expectedRevision": 0, "document": storiesOnly}
	for name, input := range map[string]map[string]any{load: scope, save: body} {
		res, err := h.call(t, outsider, name, input)
		rejected(t, res, err, "not_found")
	}
	assertDocument := func(revision int64, document string) {
		t.Helper()
		result := decodePayload[requirementSnapshot](t, h.ok(t, owner, load, scope).Data)
		var got, want map[string]any
		if result.Revision != revision || json.Unmarshal([]byte(result.Document), &got) != nil || json.Unmarshal([]byte(document), &want) != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected project library after revision %d", revision)
		}
	}
	h.ok(t, owner, save, body)
	assertDocument(1, storiesOnly)
	grouped := strings.NewReplacer(
		`"apps":[]`, `"apps":[{"id":"A","name":"访客管理","version":"1","group":""}]`,
		`"role":"访客"`, `"role":"访客","appId":"A"`,
	).Replace(storiesOnly)
	body = map[string]any{"projectId": id, "expectedRevision": 1, "document": grouped}
	h.ok(t, owner, save, body)
	assertDocument(2, grouped)
	missing := strings.Replace(grouped, `"appId":"A"`, `"appId":"missing"`, 1)
	res, err := h.call(t, owner, save, map[string]any{"projectId": id, "expectedRevision": 2, "document": missing})
	rejected(t, res, err, "invalid")
	assertDocument(2, grouped)
	raw := strings.Replace(draftRequirements, `"status":"add"`, `"storyIds":["S1","S2"],"description":"check","acceptance":"verified"`, 1)
	body = map[string]any{"projectId": id, "expectedRevision": 2, "document": raw}
	h.ok(t, owner, save, body)
	assertDocument(3, raw)
	res, err = h.call(t, owner, save, body)
	rejected(t, res, err, "conflict")
	body["expectedRevision"] = 3
	body["document"] = strings.Replace(raw, `"S1","S2"`, `"missing","S2"`, 1)
	res, err = h.call(t, owner, save, body)
	rejected(t, res, err, "invalid")
	plans := decodePayload[struct{ Items []struct{ ID int64 } }](t, h.ok(t, owner, reqSearch, scope).Data)
	if len(plans.Items) != 0 {
		t.Fatal("library created a plan")
	}
}

func TestProjectRequirementWorkspace(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	owner := h.account(t, "req-owner", projects.AdminPermission, projects.ReadPermission, projects.WritePermission, reqSearch, reqGet, reqSave, reqConfirm)
	editor := h.account(t, "req-editor", reqGet, reqSave)
	outside := h.account(t, "req-outside", reqSearch, reqGet, reqSave, reqConfirm)
	createProject := func(code string) int64 {
		return rowID(t, h.ok(t, owner, "project.create", map[string]any{"code": code, "name": "Requirements"}))
	}
	projectID := createProject("RQ-A")
	otherProject := createProject("RQ-B")
	h.ok(t, owner, "project.member.add", map[string]any{"projectId": projectID, "accountId": editor.id})
	createPlan := func(project int64, kind, title string) int64 {
		return rowID(t, h.ok(t, owner, "project.plan.create", map[string]any{
			"projectId": project, "ownerId": owner.id, "planType": kind, "title": title,
		}))
	}
	planID := createPlan(projectID, "milestone", "Outside reception")
	otherPlan := createPlan(otherProject, "phase", "Outside reception")
	createPlan(projectID, "deliverable", "Deliverable")
	scope := map[string]any{"projectId": projectID, "planId": planID}
	save := func(revision int64, doc string) map[string]any {
		return map[string]any{"projectId": projectID, "planId": planID, "expectedRevision": revision, "document": doc}
	}
	confirm := func(revision int64) map[string]any {
		return map[string]any{"projectId": projectID, "planId": planID, "expectedRevision": revision}
	}
	refuse := func(actor projectActor, name string, input map[string]any, code string) {
		t.Helper()
		res, err := h.call(t, actor, name, input)
		rejected(t, res, err, code)
	}
	plans := decodePayload[struct {
		Items []struct {
			ID    int64
			Title string
		}
	}](t, h.ok(t, owner, reqSearch, map[string]any{
		"projectId": projectID, "query": "RECEPTION",
	}).Data)
	if len(plans.Items) != 1 || plans.Items[0].ID != planID || plans.Items[0].Title != "Outside reception" {
		t.Fatalf("wrong authorized plan search: %+v", plans)
	}
	empty := decodePayload[struct {
		Revision  int64
		Document  string
		Baselines []requirementSnapshot
	}](t, h.ok(t, owner, reqGet, scope).Data)
	if empty.Document != "" || empty.Revision != 0 || empty.Baselines == nil || len(empty.Baselines) != 0 {
		t.Fatalf("unexpected initial workspace: %+v", empty)
	}
	refuse(editor, reqConfirm, confirm(1), "forbidden")
	refuse(owner, reqGet, map[string]any{"projectId": projectID, "planId": otherPlan}, "not_found")
	mismatched := save(0, draftRequirements)
	mismatched["planId"] = otherPlan
	refuse(owner, reqSave, mismatched, "not_found")
	refuse(owner, reqSave, save(0, strings.Replace(draftRequirements, `"to":"D1"`, `"to":"missing"`, 1)), "invalid")
	for name, input := range map[string]map[string]any{
		reqSearch: {"projectId": projectID}, reqGet: scope, reqSave: save(0, draftRequirements), reqConfirm: confirm(1),
	} {
		refuse(outside, name, input, "not_found")
		other, err := h.iam.NewPrincipal(&genidentity.AccountRecord{ID: owner.id}, "tenant-other", []*genidentity.PermissionGrant{
			{Permission: name, Effect: "allow", Scope: "ALL"},
		})
		if err != nil {
			t.Fatal(err)
		}
		refuse(projectActor{ctx: identity.WithPrincipal(ctx, other)}, name, input, "forbidden")
	}

	replay := func(actor projectActor, name string, input map[string]any, key string) *contracts.Result {
		t.Helper()
		first, err := h.callWith(t, actor, name, input, key, contracts.OriginHumanUI)
		succeeded(t, first, err)
		again, err := h.callWith(t, actor, name, input, key, contracts.OriginHumanUI)
		succeeded(t, again, err)
		if !again.Replayed || first.InvocationID != again.InvocationID || len(first.EventIDs) != 1 {
			t.Fatalf("incorrect idempotency or events for %s", name)
		}
		return first
	}
	first := replay(editor, reqSave, save(0, draftRequirements), "save-requirements")
	if decodePayload[requirementSnapshot](t, first.Data).Revision != 1 {
		t.Fatal("expected draft 1")
	}
	baseline := decodePayload[requirementSnapshot](t, replay(owner, reqConfirm, confirm(1), "confirm-requirements").Data)
	if baseline.ID <= 0 || baseline.Revision != 1 {
		t.Fatalf("unexpected baseline: %+v", baseline)
	}
	refuse(owner, reqConfirm, confirm(1), "conflict")

	// Two different request keys, one expected revision. Exactly one append
	// must succeed, and only the modified story should gain another revision.
	next := strings.Replace(draftRequirements, "## confidential-req-body", "## edited", 1)
	var wg sync.WaitGroup
	results := make([]string, 2)
	for i := range results {
		wg.Go(func() {
			_, err := h.callWith(t, editor, reqSave, save(1, next), fmt.Sprintf("save-next-%d", i), contracts.OriginHumanUI)
			if err != nil {
				results[i] = contracts.Code(err)
			}
		})
	}
	wg.Wait()
	if !((results[0] == "" && results[1] == "conflict") || (results[1] == "" && results[0] == "conflict")) {
		t.Fatalf("concurrent edits: %v", results)
	}
	refuse(owner, reqConfirm, confirm(1), "conflict")
	if err := (projects.Plugin{Module: projects.New(h.pool)}).Start(ctx); err != nil {
		t.Fatalf("repeat plugin migration: %v", err)
	}
	workspace := h.ok(t, editor, reqGet, scope)
	loaded := decodePayload[struct {
		Revision  int64
		Document  string
		Baselines []requirementSnapshot
	}](t, workspace.Data)
	if loaded.Revision != 2 || len(loaded.Baselines) != 1 || loaded.Baselines[0].ID != baseline.ID ||
		loaded.Baselines[0].ConfirmedBy != owner.id || loaded.Baselines[0].ConfirmedAt == "" {
		t.Fatal("wrong draft or confirmation metadata")
	}
	for _, pair := range [][2]string{{loaded.Document, next}, {loaded.Baselines[0].Document, draftRequirements}} {
		var got, want any
		if json.Unmarshal([]byte(pair[0]), &got) != nil || json.Unmarshal([]byte(pair[1]), &want) != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("draft or pinned baseline changed during round trip")
		}
	}
	var changed, events, leaks int
	if err := h.pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM project_requirement_item_revisions WHERE tenant_id='tenant-a' AND project_id=$1 AND plan_id=$2 AND revision=2),
		       (SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type IN ($3,$4)),
		       (SELECT count(*) FROM cap_invocations WHERE tenant_id='tenant-a' AND capability LIKE 'project.requirement.%'
		        AND (input::text LIKE '%confidential-req-body%' OR result::text LIKE '%confidential-req-body%'))
		      +(SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND payload::text LIKE '%confidential-req-body%')`,
		projectID, planID, projects.RequirementSavedEvent, projects.RequirementConfirmedEvent).Scan(&changed, &events, &leaks); err != nil {
		t.Fatal(err)
	}
	if changed != 1 || events != 3 || leaks != 0 {
		t.Fatalf("changed=%d events=%d leaked payloads=%d", changed, events, leaks)
	}
	h.ok(t, owner, "project.member.remove", map[string]any{"projectId": projectID, "accountId": editor.id})
	refuse(editor, reqGet, scope, "not_found")
	refuse(editor, reqSave, save(2, next), "not_found")
	h.ok(t, owner, "project.status.change", map[string]any{"id": projectID, "from": "active", "status": "archived"})
	h.ok(t, owner, reqGet, scope)
	refuse(owner, reqSave, save(2, next), "conflict")
	refuse(owner, reqConfirm, confirm(2), "conflict")
}
