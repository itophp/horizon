//go:build integration

package tests

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"horizon/deployment"
	gencap "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

const formDesign = `{"intent":{"operation":"add_form","pageId":"project.detail","capabilityRef":"project.create@2.0.0","fields":["code","name"],"label":{"zhCN":"手动创建项目","en":"Create project manually"},"labels":[{"field":"code","label":{"zhCN":"项目编号","en":"Project code"}},{"field":"name","label":{"zhCN":"项目名称","en":"Project name"}}]}}`

func reviewedVersion(receipt ar.DefinitionReceipt) map[string]any {
	return map[string]any{"applicationId": receipt.ApplicationID, "version": receipt.Version, "digest": receipt.Digest, "revision": receipt.Revision}
}

func (r *designRig) preview(t *testing.T, got ar.DefinitionReceipt) ar.ApplicationV2 {
	t.Helper()
	if got.Validation != "passed" || !got.IsCurrentProposal {
		t.Fatalf("candidate was not validated: %+v", got)
	}
	view := r.call(t, designPrefix+"preview", map[string]any{"applicationId": got.ApplicationID, "version": got.Version})
	if view["readOnly"] != true || view["digest"] != got.Digest || view["version"] != got.Version {
		t.Fatal("preview is not pinned to receipt")
	}
	return decodePayload[ar.ApplicationV2](t, view["application"])
}

func (r *designRig) reader(t *testing.T, name string, grants ...string) iamClient {
	t.Helper()
	a := decodeData[genidentity.AccountRecord](t, r.client.invoke(t, "identity.account.create", map[string]any{"username": name, "fullName": "Design reader", "initialStatus": "active", "password": "TestOnly!2026Secure"}, true))
	permissions := []*genidentity.PermissionGrant{}
	for _, g := range grants {
		permissions = append(permissions, &genidentity.PermissionGrant{Permission: g, Effect: "allow", Scope: "ALL"})
	}
	seedTenantRole(t, r.pool, "tenant-a", "role-"+name, r.root, a.ID, permissions)
	return loginTenantIAM(t, r.client.handler, name, "tenant-a")
}

func submitProjectForm(t *testing.T, client iamClient, active map[string]any, key string) *httptest.ResponseRecorder {
	t.Helper()
	runtime := map[string]any{"applicationId": "projects", "pageId": "project.detail"}
	for _, k := range []string{"metadataVersion", "installationRevision", "applicationVersion", "definitionDigest", "catalogRevision"} {
		runtime[k] = active[k]
	}
	return client.request(t, http.MethodPost, "/api/capabilities/project.create", map[string]any{"version": "2.0.0", "runtime": runtime, "input": map[string]any{"code": key, "name": "Manual form"}, "idempotencyKey": "manual-" + key}, true)
}

func (r *designRig) restart(t *testing.T) (*identity.Service, *gateway.Gateway) {
	t.Helper()
	iam := identity.New(r.pool, false)
	core := governance.New(r.pool, iam, governance.Options{PublicWorkspace: "tenant-a", EncryptionKey: []byte("01234567890123456789012345678901")})
	manager := deployment.BuiltinPlugins(core)
	if err := iam.ConfigurePluginPermissions(manager.Catalog); err != nil {
		t.Fatal(err)
	}
	registration := deployment.WithPlugins(core, manager)
	var dispatcher *gateway.Gateway
	registration.AttachGateway = append(registration.AttachGateway, func(g *gateway.Gateway) { dispatcher = g })
	restarted, _ := transport.HandlerWithRegistration(app.System{}, core, registration, iam)
	r.client = loginTenantIAM(t, restarted, "root-admin", "tenant-a")
	return iam, dispatcher
}

// D5 exercises both the optional UI version guard and the underlying business grant.
// No UI or model action is used as evidence of a project row.
func TestControlledDesignPublishAndRollback(t *testing.T) {
	r := newDesignRig(t)
	id := map[string]any{"applicationId": "projects"}
	project := createProjectFixture(t, r.client, map[string]any{"code": "PREVIEW", "name": "Preview fixture"}, "design-preview-project").Data.(map[string]any)
	task := r.call(t, "project.task.create", map[string]any{"projectId": project["id"], "title": "Working"})
	r.call(t, "project.task.create", map[string]any{"projectId": project["id"], "title": "Later"})
	r.call(t, "project.task.status.change", map[string]any{"id": task["id"], "from": "todo", "status": "in_progress"})
	base := r.call(t, designPrefix+"get", id)
	got := r.run(t, "propose", designModifyInput(base), taskDesign)
	preview := r.preview(t, got)
	var provider ar.Provider
	for _, v := range preview.Protocol.Providers {
		if strings.HasPrefix(v.ID, "design") {
			provider = v
		}
	}
	if provider.Capability.Name != "project.task.list" || !slices.ContainsFunc(provider.Input, func(m ar.Mapping) bool { return m.Target == "projectId" && m.Value.Path == "route.id" }) ||
		!slices.ContainsFunc(provider.Input, func(m ar.Mapping) bool { return m.Target == "status" && m.Value.Literal == `"in_progress"` }) {
		t.Fatal("the isolation or filter mapping is missing", provider.Input)
	}
	data := map[string]any{"applicationId": "projects", "pageId": "project.detail", "previewVersion": got.Version, "providerId": provider.ID, "input": map[string]any{"projectId": project["id"], "status": "in_progress", "page": 1, "pageSize": 20}}
	read := r.call(t, "application.runtime.data.read", data)
	if read["total"] != float64(1) || read["items"].([]any)[0].(map[string]any)["title"] != "Working" {
		t.Fatal("preview did not use a server filtered result")
	}
	if r.call(t, "application.runtime.resolve", id)["applicationVersion"] != base["version"] {
		t.Fatal("preview published a candidate")
	}
	r.call(t, designPrefix+"publish", reviewedVersion(got))
	delete(data, "previewVersion")
	if r.call(t, "application.runtime.data.read", data)["total"] != float64(1) {
		t.Fatal("published provider unavailable")
	}
	if r.call(t, "project.task.list", map[string]any{"projectId": project["id"]})["total"] != float64(2) {
		t.Fatal("the original list was filtered")
	}
	next := designModifyInput(r.call(t, designPrefix+"get", id))
	next["request"] = "再加一个手动填写编号和名称的新建项目表单"
	form := r.run(t, "propose", next, formDesign)
	r.preview(t, form)
	if len(form.Bindings) != 1 || form.Bindings[0].ReadOnly || form.Bindings[0].Ref != "project.create@2.0.0" {
		t.Fatal(form.Bindings)
	}
	var n int
	count := func(want int) {
		t.Helper()
		if err := r.pool.QueryRow(t.Context(), `SELECT count(*) FROM projects WHERE tenant_id='tenant-a'`).Scan(&n); err != nil || n != want {
			t.Fatal(n, want, err)
		}
	}
	count(1)
	r.call(t, designPrefix+"publish", reviewedVersion(form))
	active := r.call(t, "application.runtime.resolve", id)
	if active["applicationVersion"] != form.Version {
		t.Fatal("wrong published version")
	}
	reader := r.reader(t, "design-reader", "project.list", "project.get", "project.task.list")
	limited := decodePayload[ar.ApplicationV2](t, invokeCapability(t, reader, "application.runtime.resolve", map[string]any{"input": id}).Data)
	if limited.Protocol == nil || !slices.Contains(ar.ProtocolCapabilityRefs(*limited.Protocol), ar.CapabilityRef{Name: "project.task.list", Version: "1.0.0"}) || slices.Contains(ar.ProtocolCapabilityRefs(*limited.Protocol), ar.CapabilityRef{Name: "project.create", Version: "2.0.0"}) {
		t.Fatal("published role projection did not remove the write binding")
	}
	checkStatus(t, submitProjectForm(t, reader, active, "DENIED"), 403)
	count(1)
	accepted := decodeBody[gencap.CapabilityResult](t, submitProjectForm(t, r.client, active, "ACCEPTED"))
	if accepted.Status != "executing" {
		t.Fatal("expected a workflow-backed manual create", accepted)
	}
	if err := r.engine.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	var terminal, reason string
	if err := r.pool.QueryRow(t.Context(), `SELECT status,error_code FROM cap_invocations WHERE tenant_id='tenant-a' AND invocation_id=$1`, accepted.InvocationID).Scan(&terminal, &reason); err != nil || terminal != "succeeded" {
		t.Fatal(terminal, reason, err)
	}
	// The new owner membership invalidates effective project scope. Replay
	// must pass freshness with the same reviewed definition and a new stamp.
	checkStatus(t, submitProjectForm(t, r.client, active, "ACCEPTED"), http.StatusConflict)
	fresh := r.call(t, "application.runtime.resolve", id)
	if fresh["catalogRevision"].(float64) <= active["catalogRevision"].(float64) {
		t.Fatal("membership revision did not advance")
	}
	for _, k := range []string{"metadataVersion", "installationRevision", "applicationVersion", "definitionDigest"} {
		if fresh[k] != active[k] {
			t.Errorf("%s changed on project creation: %v -> %v", k, active[k], fresh[k])
		}
	}
	retry := submitProjectForm(t, r.client, fresh, "ACCEPTED")
	checkStatus(t, retry, http.StatusOK)
	replayed := decodeBody[gencap.CapabilityResult](t, retry)
	if replayed.Status != "succeeded" || !replayed.Replayed || replayed.InvocationID != accepted.InvocationID {
		t.Fatal("unconfirmed project creation", replayed)
	}
	count(2)
	current := r.call(t, designPrefix+"get", id)
	r.call(t, designPrefix+"rollback", map[string]any{"applicationId": "projects", "version": base["version"], "digest": base["digest"], "revision": current["revision"]})
	r.restart(t)
	rolled := r.call(t, "application.runtime.resolve", id)
	if rolled["applicationVersion"] == form.Version || rolled["applicationVersion"] == base["version"] {
		t.Fatal("rollback must be a new version")
	}
	checkStatus(t, submitProjectForm(t, r.client, fresh, "STALE"), 409)
	count(2)
	history := r.call(t, designPrefix+"history", id)["items"].([]any)
	if len(history) != 4 || history[0].(map[string]any)["source"] != "rollback" {
		t.Fatal("incomplete history", history)
	}
	if after := r.receipt(t, form.RunID); after.IsCurrentProposal || after.Digest != form.Digest || after.PublishedVersion != rolled["applicationVersion"] {
		t.Fatal(after)
	}
}

func (r *designRig) setEnabled(t *testing.T, plugin, appID, action string) {
	t.Helper()
	install := r.call(t, "application.runtime.installation.get", map[string]any{"pluginId": plugin})["installation"].(map[string]any)
	r.call(t, "application.runtime.application."+action, map[string]any{"pluginId": plugin, "applicationId": appID, "revision": install["revision"]})
}

func TestControlledDesignFirstPublication(t *testing.T) {
	r := newDesignRig(t)
	got := r.run(t, "create", map[string]any{"slug": "portfolio", "request": "新建项目一览"}, newDesign)
	r.preview(t, got)
	id := map[string]any{"applicationId": got.ApplicationID}
	amend := strings.Replace(strings.Replace(newDesign, "项目一览", "进行中的项目", 1), `"fields"`, `"inputs":[{"target":"status","from":"constant","value":"active"}],"fields"`, 1)
	next := r.run(t, "propose", map[string]any{"applicationId": got.ApplicationID, "baseVersion": got.Version, "revision": got.Revision, "request": "追加仅显示进行中的项目"}, amend)
	r.preview(t, next)
	if next.ParentVersion != got.Version || len(next.Additions) <= len(next.Changes) || len(next.Changes) == 0 || next.PublishedVersion != "" {
		t.Fatal(next)
	}
	if old := r.receipt(t, got.RunID); old.IsCurrentProposal || old.Digest != got.Digest || old.Version != got.Version || old.Validation != "passed" {
		t.Fatal(old)
	}
	stale := decodeBody[gencap.CapabilityResult](t, r.client.invoke(t, designPrefix+"publish", reviewedVersion(got), true))
	if stale.ErrorCode != "conflict" {
		t.Fatal(stale)
	}
	r.call(t, designPrefix+"publish", reviewedVersion(next))
	if r.receipt(t, next.RunID).Enabled {
		t.Fatal("publication enabled the application")
	}
	createProjectFixture(t, r.client, map[string]any{"code": "PORTFOLIO", "name": "Published project"}, "portfolio-fixture")
	iam, dispatcher := r.restart(t)
	principal, err := iam.Authenticate(t.Context(), r.client.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), principal)
	tools := channelAgentTools(t, ctx, dispatcher, gateway.TaskReference{RunID: 101, TenantID: principal.TenantID, AccountID: r.root, IdentityBindingID: principal.IdentityBindingID})
	remote := connectMCP(t, r.client.handler, r.client)
	read := contracts.Input{"applicationId": got.ApplicationID, "pageId": "project.index", "providerId": "projects", "input": map[string]any{"page": 1, "pageSize": 20}}
	// Keep both tool handles across installation changes. A cached directory
	// must never give a disabled application access to business data.
	check := func(phase string, enabled bool) {
		t.Helper()
		for _, channel := range []string{"web", "agent", "mcp"} {
			t.Run(phase+"/"+channel, func(t *testing.T) {
				call := func(name string, input contracts.Input) contracts.Result {
					t.Helper()
					tool := strings.ReplaceAll(name, ".", "_")
					switch channel {
					case "agent":
						return agentCall(t, ctx, tools, tool, input)
					case "mcp":
						return remoteCall(t, ctx, remote, tool, input, "")
					default:
						response := r.client.invoke(t, name, input, true)
						checkStatus(t, response, http.StatusOK)
						return decodeBody[contracts.Result](t, response)
					}
				}
				data := call("application.runtime.data.read", read)
				if !enabled {
					page := call("application.runtime.resolve", id)
					if page.Status != contracts.StatusFailed || page.ErrorCode != "not_found" || page.Data != nil {
						t.Fatalf("disabled application exposed: %s %s", page.Status, page.ErrorCode)
					}
					if data.Status != contracts.StatusFailed || data.ErrorCode != "unavailable" || data.Data != nil {
						t.Fatalf("disabled provider exposed: %s %s", data.Status, data.ErrorCode)
					}
					return
				}
				// Full metadata exceeds the Agent result budget. Use the built-in
				// fragments to verify the exact same published projection.
				if channel == "agent" {
					for field, want := range map[string]string{"route": "/apps/portfolio", "applicationVersion": next.Version, "definitionDigest": next.Digest} {
						page := call("application.runtime.resolve", contracts.Input{"applicationId": got.ApplicationID, "fragment": map[string]any{"path": []string{field}}})
						value, _ := page.Data.(map[string]any)
						part, _ := value["fragment"].(map[string]any)
						if page.Status != contracts.StatusSucceeded || part["json"] != strconv.Quote(want) || part["next"] != nil {
							t.Fatalf("wrong %s: %s %s", field, page.Status, page.ErrorCode)
						}
					}
				} else {
					page := call("application.runtime.resolve", id)
					active, _ := page.Data.(map[string]any)
					if page.Status != contracts.StatusSucceeded || active["route"] != "/apps/portfolio" || active["applicationVersion"] != next.Version || active["definitionDigest"] != next.Digest {
						t.Fatalf("wrong application version: %s %s", page.Status, page.ErrorCode)
					}
				}
				values, _ := data.Data.(map[string]any)
				rows, _ := values["items"].([]any)
				if data.Status != contracts.StatusSucceeded || len(rows) != 1 || rows[0].(map[string]any)["code"] != "PORTFOLIO" {
					t.Fatalf("unexpected provider data: %s %s, %d rows", data.Status, data.ErrorCode, len(rows))
				}
			})
		}
	}
	check("published", false)
	r.setEnabled(t, "builtin:runtime-host", got.ApplicationID, "enable")
	check("enabled", true)
	r.setEnabled(t, "builtin:runtime-host", got.ApplicationID, "disable")
	check("disabled", false)
	if r.receipt(t, next.RunID).Enabled {
		t.Fatal("disable did not take effect")
	}
}

func TestControlledDesignDisabledDependency(t *testing.T) {
	r := newDesignRig(t)
	got := r.run(t, "create", map[string]any{"slug": "check-dependency", "request": "项目目录"}, newDesign)
	r.preview(t, got)
	r.setEnabled(t, "com.horizon.projects", "projects", "disable")
	now := r.call(t, designPrefix+"validate", map[string]any{"applicationId": got.ApplicationID, "version": got.Version})
	if now["valid"] != false {
		t.Fatal(now)
	}
	if checked := r.receipt(t, got.RunID); checked.Validation != "passed" || len(checked.Bindings) != 1 || checked.Bindings[0].Available {
		t.Fatal(checked)
	}
	checkStatus(t, r.client.invoke(t, designPrefix+"publish", reviewedVersion(got), true), http.StatusForbidden)
	if r.receipt(t, got.RunID).PublishedVersion != "" {
		t.Fatal("published despite disabled dependency")
	}
}

func TestControlledDesignReviewBoundaries(t *testing.T) {
	r := newDesignRig(t)
	got := r.run(t, "create", map[string]any{"slug": "actor-scope", "request": "项目目录"}, newDesign)
	r.preview(t, got)
	reviewer := r.reader(t, "design-reviewer", "project.list", designPrefix+"contracts", designPrefix+"receipt", designPrefix+"get", designPrefix+"list", designPrefix+"preview", designPrefix+"validate", designPrefix+"publish")
	// A reviewer can read this version and still cannot read the author's run.
	checkSucceeded(t, reviewer.invoke(t, designPrefix+"get", map[string]any{"applicationId": got.ApplicationID, "version": got.Version}, true))
	response := decodeBody[gencap.CapabilityResult](t, reviewer.invoke(t, designPrefix+"receipt", map[string]any{"runId": got.RunID}, true))
	if response.Status != "failed" || response.ErrorCode != "not_found" {
		t.Fatal("another identity obtained run evidence", response)
	}
	search := invokeCapability(t, reviewer, designPrefix+"contracts", map[string]any{"input": map[string]any{"kind": "capability", "query": "project.create@2.0.0，project.list@1.0.0，project.get@1.0.0，project.list@1.0.0"}})
	if search.Status != "succeeded" {
		t.Fatal(search)
	}
	data := search.Data.(map[string]any)
	names, targets := data["names"].([]any), data["targets"].([]any)
	if len(names) != 1 || names[0] != "project.list@1.0.0" || len(targets) != 4 {
		t.Fatal(data)
	}
	for i, want := range []string{"unavailable", "resolved", "unavailable", "resolved"} {
		target := targets[i].(map[string]any)
		if target["status"] != want || want == "unavailable" && len(target["refs"].([]any)) != 0 {
			t.Fatal(data)
		}
	}
	checkSucceeded(t, reviewer.invoke(t, designPrefix+"publish", reviewedVersion(got), true))
	if after := r.receipt(t, got.RunID); after.PublishedVersion != got.Version || after.Enabled {
		t.Fatal(after)
	}
}

func TestControlledDesignReceiptTenantAndBinding(t *testing.T) {
	r := newDesignRig(t)
	got := r.run(t, "create", map[string]any{"slug": "private-receipt", "request": "项目目录"}, newDesign)
	r.preview(t, got)
	deny := func(client iamClient) {
		t.Helper()
		response := client.invoke(t, designPrefix+"receipt", map[string]any{"runId": got.RunID}, true)
		checkStatus(t, response, http.StatusOK)
		result := decodeBody[gencap.CapabilityResult](t, response)
		if result.Status != "failed" || result.ErrorCode != "not_found" || strings.Contains(response.Body.String(), got.ApplicationID) || strings.Contains(response.Body.String(), got.Digest) {
			t.Fatal("design receipt escaped its original tenant or identity binding", result.Status, result.ErrorCode)
		}
	}
	var grants []*genidentity.PermissionGrant
	for _, code := range []string{"project.list", designPrefix + "receipt", designPrefix + "get", designPrefix + "list", designPrefix + "preview", designPrefix + "validate", designPrefix + "publish"} {
		grants = append(grants, &genidentity.PermissionGrant{Permission: code, Effect: "allow", Scope: "ALL"})
	}
	record := r.call(t, "example.record.create", map[string]any{"title": "Design binding"})
	binding := r.call(t, "identity.binding.claim", map[string]any{"identityType": "com.horizon.example.employee", "version": "1.0.0", "entityId": record["id"]})
	var id pgtype.UUID
	if err := id.Scan(binding["id"]); err != nil {
		t.Fatal(err)
	}
	seedRoleForBinding(t, r.pool, "tenant-a", "design-bound", r.root, r.root, id, grants)
	owner := loginTenantIAM(t, r.client.handler, "root-admin", "tenant-a")
	selected := owner.request(t, "POST", "/api/auth/identity", map[string]any{"identityBindingId": binding["id"]}, true)
	checkStatus(t, selected, http.StatusOK)
	profile := decodeBody[genidentity.SessionProfile](t, selected)
	if profile.Account == nil || profile.Account.ID != r.root || profile.IdentityBindingID == nil || *profile.IdentityBindingID != binding["id"] {
		t.Fatal("expected the original owner in a different binding")
	}
	owner.csrf = profile.CsrfToken
	checkSucceeded(t, owner.invoke(t, designPrefix+"get", map[string]any{"applicationId": got.ApplicationID, "version": got.Version}, true))
	deny(owner)

	const tenant = "other-design-tenant"
	other, err := identity.Bootstrap(t.Context(), r.pool, tenant, "other-designer", accountCompletionPassword)
	if err != nil {
		t.Fatal(err)
	}
	seedTenantRole(t, r.pool, tenant, "design-other", other.ID, other.ID, grants)
	iam := identity.New(r.pool, false)
	core := governance.New(r.pool, iam, governance.Options{PublicWorkspace: tenant, EncryptionKey: []byte("01234567890123456789012345678901")})
	deny(loginTenantIAM(t, deploymentHandler(app.System{}, core, iam), other.Username, tenant))
	if after := r.receipt(t, got.RunID); after.Version != got.Version || after.Digest != got.Digest {
		t.Fatal("denied attempts changed original receipt")
	}
}
