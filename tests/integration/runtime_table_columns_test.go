//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"github.com/cloudwego/eino/components/tool"
	"horizon/foundation/ai/attachment"
	"horizon/foundation/ai/configuration"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"horizon/applications/projects"
	"horizon/deployment"
	"horizon/deployment/database"
	gencapability "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
	runtimeModule "horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestRuntimeTableColumnsScopesAndRelatedRows(t *testing.T) {
	handler, pool, rootAccount := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(client iamClient, name string, input map[string]any, key string) map[string]any {
		t.Helper()
		result := invokeCapability(t, client, name, map[string]any{"input": input, "idempotencyKey": key})
		if result.Status != "succeeded" {
			t.Fatalf("%s: %+v", name, result)
		}
		return result.Data.(map[string]any)
	}
	target := func(client iamClient) map[string]any {
		t.Helper()
		current := call(client, "application.runtime.installation.get", map[string]any{"pluginId": "com.horizon.projects"}, "")["installation"].(map[string]any)
		if current["version"] != projects.RuntimeApplication().Version {
			t.Fatalf("unexpected default project release: %v", current["version"])
		}
		app := call(client, "application.runtime.resolve", map[string]any{"applicationId": "projects"}, "")
		return map[string]any{"applicationId": "projects", "pageId": "project.detail", "componentId": "project-tasks", "metadataVersion": app["metadataVersion"]}
	}

	const prefix = "application.runtime.tableColumns."
	input := target(root)
	global := maps.Clone(input)
	global["revision"] = 0
	global["hidden"] = []string{"priority"}
	global["columns"] = []map[string]any{
		{"id": "risk", "name": "Risk", "kind": "ai", "output": "label", "prompt": "Assess risk", "labels": []string{"Low", "High"}},
	}
	if result := call(root, prefix+"saveGlobal", global, "shared-columns"); result["revision"] != float64(1) {
		t.Fatal(result)
	}
	if result := call(root, prefix+"saveGlobal", global, "shared-columns"); result["revision"] != float64(1) {
		t.Fatal(result)
	}
	stale := invokeCapability(t, root, prefix+"saveGlobal", map[string]any{"input": global, "idempotencyKey": "stale-columns"})
	if stale.Status != "failed" || stale.ErrorCode != "conflict" {
		t.Fatal(stale)
	}

	roleResponse := root.invoke(t, "identity.role.create", map[string]any{
		"name": "Table reader", "code": "runtime-table-reader", "description": "", "status": "active",
		"grants": []map[string]any{
			{"permission": "project.list", "effect": "allow", "scope": "ALL"},
			{"permission": "project.get", "effect": "allow", "scope": "ALL"},
			{"permission": "project.task.list", "effect": "allow", "scope": "ALL"},
		},
	}, true)
	checkSucceeded(t, roleResponse)
	role := decodeData[genidentity.RoleRecord](t, roleResponse)
	readerResponse := root.invoke(t, "identity.account.create", map[string]any{
		"username": "runtime-table-reader", "fullName": "Table reader", "email": "", "initialStatus": "active",
		"password": "TestOnly!2026Secure",
	}, true)
	checkSucceeded(t, readerResponse)
	account := decodeData[genidentity.AccountRecord](t, readerResponse)
	checkIAMInvocation(t, root.invoke(t, "identity.roleGrant.create", map[string]any{
		"accountId": account.ID, "roleId": role.ID, "minutes": 30, "reason": "Runtime table fixture",
	}, true))
	reader := loginIAM(t, handler, "runtime-table-reader")
	view := call(reader, prefix+"read", input, "")
	if view["canManageGlobal"] != false || view["canGenerate"] != false || view["canSuggest"] != false || view["global"].(map[string]any)["revision"] != float64(1) {
		t.Fatal(view)
	}
	draftInput := maps.Clone(input)
	draftInput["sourceText"] = "Classify delivery risk"
	denied := reader.request(t, http.MethodPost, "/api/capabilities/"+prefix+"suggest", map[string]any{"input": draftInput}, true)
	checkStatus(t, denied, http.StatusForbidden)
	if failure := decodeBody[contracts.Error](t, denied); failure.Code != "forbidden" {
		t.Fatal(failure)
	}
	checkStatus(t, reader.request(t, http.MethodPost, "/api/capabilities/"+prefix+"saveGlobal",
		map[string]any{"input": global, "idempotencyKey": "unauthorized-columns"}, true), http.StatusForbidden)

	personal := maps.Clone(input)
	personal["revision"] = 0
	personal["hidden"] = []string{"global/risk"}
	personal["columns"] = []map[string]any{
		{"id": "caption", "name": "Caption", "kind": "formula", "output": "text", "formula": `CONCAT([title], " #", [id])`},
	}
	call(reader, prefix+"savePersonal", personal, "personal-columns")
	view = call(reader, prefix+"read", input, "")
	column := view["personal"].(map[string]any)["columns"].([]any)[0].(map[string]any)
	if column["id"] != "personal/caption" || len(column["program"].([]any)) != 4 || column["unavailable"] != false {
		t.Fatal(column)
	}
	rootView := call(root, prefix+"read", input, "")
	if rootView["canSuggest"] != true || rootView["personal"].(map[string]any)["revision"] != float64(0) {
		t.Fatal(rootView)
	}
	if _, err := identity.Bootstrap(t.Context(), pool, "tenant-other-columns", "other-columns-admin", "TestOnly!2026Secure"); err != nil {
		t.Fatal(err)
	}
	other := loginTenantIAM(t, handler, "other-columns-admin", "tenant-other-columns")
	otherView := call(other, prefix+"read", target(other), "")
	if otherView["global"].(map[string]any)["revision"] != float64(0) {
		t.Fatal(otherView)
	}

	first := createProjectFixture(t, root, map[string]any{"code": "COLUMNS-1", "name": "First project"}, "columns-first").Data.(map[string]any)
	second := createProjectFixture(t, root, map[string]any{"code": "COLUMNS-2", "name": "Second project"}, "columns-second").Data.(map[string]any)
	task := call(root, "project.task.create", map[string]any{
		"projectId": second["id"], "title": "Task from another parent", "description": "Unselected task description",
	}, "columns-task")
	generate := maps.Clone(input)
	generate["revision"], generate["columnId"] = 1, "global/risk"
	generate["parentId"], generate["recordId"] = first["id"], task["id"]
	forged := invokeCapability(t, root, prefix+"generate", map[string]any{"input": generate})
	if forged.Status != "failed" || forged.ErrorCode != "not_found" {
		t.Fatal(forged)
	}

	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	registration := deployment.WithPlugins(core, deployment.BuiltinPlugins(core))
	modelOutput := "High"
	runtime := &runtimeModule.Module{ResolveAgent: func(context.Context, string, string) (configuration.Agent, bool, error) {
		return configuration.Agent{ID: "test", Version: 1, AllTools: true}, true, nil
	}, GenerateAgent: func(_ context.Context, _ configuration.Agent, instruction, data string, _ []attachment.Image, _ []tool.BaseTool) (string, error) {
		var supplied map[string]any
		if err := json.Unmarshal([]byte(data), &supplied); err != nil ||
			supplied["title"] != "Task from another parent" || supplied["status"] == nil || supplied["priority"] == nil || supplied["description"] != nil || supplied["projectId"] != nil || !strings.Contains(instruction, "Assess risk") {
			t.Fatalf("unexpected model inputs: %q %q (%v)", instruction, data, err)
		}
		raw, err := json.Marshal(map[string]string{"value": modelOutput})
		return string(raw), err
	}}
	catalog := registry.New((app.CapabilityModules{Core: core, Runtime: runtime, Registration: registration}).Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(catalog)
	g := gateway.New(gateway.Options{Registry: catalog, Identity: iam, Pool: pool, Audit: audit.NewStore(pool)})
	runtime.Invoke = func(ctx context.Context, name, version string, input contracts.Input, key string) (*contracts.Result, error) {
		return g.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input, IdempotencyKey: key})
	}
	principal, err := iam.PrincipalForTask(t.Context(), "tenant-a", rootAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), principal)
	t.Run("draft AI settings without record access", func(t *testing.T) {
		resolve, generate := runtime.ResolveAgent, runtime.GenerateAgent
		defer func() { runtime.ResolveAgent, runtime.GenerateAgent = resolve, generate }()
		runtime.ResolveAgent = func(_ context.Context, slot, ref string) (configuration.Agent, bool, error) {
			if slot != "component:form-assistant" || ref != "" {
				t.Fatalf("unexpected assistant binding %s %s", slot, ref)
			}
			return configuration.Agent{ID: "drafter", Version: 1}, true, nil
		}
		reply := `{"name":"Delivery risk","output":"label","labels":["High","Low"],"prompt":"Assess risk from status"}`
		runtime.GenerateAgent = func(_ context.Context, agent configuration.Agent, _ string, data string, images []attachment.Image, tools []tool.BaseTool) (string, error) {
			var supplied map[string]any
			if err := json.Unmarshal([]byte(data), &supplied); err != nil || supplied["sourceText"] != draftInput["sourceText"] ||
				!strings.Contains(data, `"status"`) || strings.Contains(data, "Task from another parent") ||
				agent.ID != "drafter" || images != nil || len(tools) != 0 {
				t.Fatalf("unexpected draft inputs: %s", data)
			}
			return reply, nil
		}
		req := gateway.Request{Name: prefix + "suggest", Version: "1.0.0", Input: draftInput, Origin: contracts.OriginHumanUI}
		result, err := g.Invoke(ctx, req)
		if err != nil || result.Status != contracts.StatusSucceeded {
			t.Fatal(result, err)
		}
		fields := map[string]string{}
		for _, raw := range result.Data.(map[string]any)["suggestions"].([]any) {
			item := raw.(map[string]any)
			fields[item["field"].(string)] = item["value"].(string)
		}
		if !maps.Equal(fields, map[string]string{"name": "Delivery risk", "output": "label", "labels": "High\nLow", "prompt": "Assess risk from status"}) {
			t.Fatal(fields)
		}
		if call(root, prefix+"read", input, "")["personal"].(map[string]any)["revision"] != float64(0) {
			t.Fatal("assistant saved a column")
		}
		reply = `{"name":"Status","output":"text","prompt":"Summarize status"}`
		if result, err := g.Invoke(ctx, req); err != nil || result.Status != contracts.StatusSucceeded || len(result.Data.(map[string]any)["suggestions"].([]any)) != 3 {
			t.Fatal(result, err)
		}
		reply = `{}`
		if result, err := g.Invoke(ctx, req); err != nil || result.Status != contracts.StatusSucceeded || len(result.Data.(map[string]any)["suggestions"].([]any)) != 0 {
			t.Fatal(result, err)
		}
		for _, invalid := range []string{
			`{"name":"Risk","output":"label","labels":["High","High"],"prompt":"Assess risk"}`,
			`{"name":"Risk","output":"label","prompt":"Assess risk"}`,
			`{"name":"Risk","output":"text","prompt":"Assess risk","agentRef":"untrusted"}`,
		} {
			reply = invalid
			if result, err := g.Invoke(ctx, req); err != nil || result.Status != contracts.StatusFailed {
				t.Fatal(result, err)
			}
		}
	})
	generate["parentId"] = second["id"]
	request := gateway.Request{Name: prefix + "generate", Version: "1.0.0", Input: generate, Origin: contracts.OriginHumanUI}
	result, err := g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusSucceeded || result.Data.(map[string]any)["value"] != "High" {
		t.Fatal(result, err)
	}
	var auditSnapshot string
	if err := pool.QueryRow(ctx, `SELECT input::text || COALESCE(result::text, '')
		FROM cap_invocations WHERE invocation_id=$1`, result.InvocationID).Scan(&auditSnapshot); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"Assess risk", "Task from another parent", "High"} {
		if strings.Contains(auditSnapshot, value) {
			t.Fatal("column AI payload persisted in invocation audit")
		}
	}
	modelOutput = "Wrong label"
	result, err = g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusFailed || result.ErrorCode != "invalid" {
		t.Fatal(result, err)
	}

	global["revision"] = 1
	responses := make(chan *httptest.ResponseRecorder, 2)
	for _, key := range []string{"concurrent-column-a", "concurrent-column-b"} {
		go func() {
			responses <- root.request(t, http.MethodPost, "/api/capabilities/"+prefix+"saveGlobal",
				map[string]any{"input": global, "idempotencyKey": key}, true)
		}()
	}
	var successes, conflicts int
	for range 2 {
		response := <-responses
		checkStatus(t, response, http.StatusOK)
		out := decodeBody[gencapability.CapabilityResult](t, response)
		if out.Status == "succeeded" {
			successes++
		}
		if out.Status == "failed" && out.ErrorCode == "conflict" {
			conflicts++
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("expected one successful revision and one conflict, got %d and %d", successes, conflicts)
	}
	var revisions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM runtime_table_column_revisions
		WHERE tenant_id='tenant-a' AND application_id='projects' AND page_id='project.detail'
		  AND component_id='project-tasks' AND owner_id=0 AND updated_by=$1`, rootAccount.ID).Scan(&revisions); err != nil || revisions != 2 {
		t.Fatal(revisions, err)
	}
}

func TestRuntimeTableColumnsUpgradeInitializedSchema(t *testing.T) {
	ctx := t.Context()
	dsn := isolatedIAMDatabase(t)
	if initialized, err := database.Initialize(ctx, dsn, database.Options{SkipAdministrator: true}); err != nil || !initialized {
		t.Fatal(initialized, err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	// Recreate the preceding deployment state inside the isolated schema.
	if _, err := conn.Exec(ctx, `DROP TABLE runtime_table_column_revisions;
		UPDATE runtime_installation_templates SET version='2.0.0' WHERE plugin_id='com.horizon.projects'`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if initialized, err := database.Initialize(ctx, dsn, database.Options{SkipAdministrator: true}); err != nil || initialized {
			t.Fatal(initialized, err)
		}
	}
	var available bool
	var version string
	if err := conn.QueryRow(ctx, `SELECT to_regclass('runtime_table_column_revisions') IS NOT NULL, version
		FROM runtime_installation_templates WHERE plugin_id='com.horizon.projects'`).Scan(&available, &version); err != nil || !available || version != "2.0.11" {
		t.Fatal(available, version, err)
	}
}

func TestRuntimeTableColumnsDefaultOnPublishedTables(t *testing.T) {
	handler, _, _ := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, input map[string]any, key string) map[string]any {
		t.Helper()
		result := invokeCapability(t, root, name, map[string]any{"input": input, "idempotencyKey": key})
		if result.Status != "succeeded" {
			t.Fatal(name, result)
		}
		return result.Data.(map[string]any)
	}
	installation := call("application.runtime.installation.get", map[string]any{"pluginId": "com.horizon.projects"}, "")["installation"].(map[string]any)
	if installation["version"] != "2.0.3" {
		call("application.runtime.installation.upgrade", map[string]any{
			"pluginId": "com.horizon.projects", "version": "2.0.3", "revision": installation["revision"],
		}, "default-columns-legacy-projects")
	}
	app := call("application.runtime.resolve", map[string]any{"applicationId": "projects"}, "")
	const prefix = "application.runtime.tableColumns."
	for _, tc := range []struct {
		page, component, field string
	}{
		{"project.list", "project-list", "name"},
		{"project.detail", "project-plans", "title"},
		{"project.detail", "project-members", "name"},
	} {
		t.Run(tc.component, func(t *testing.T) {
			target := map[string]any{
				"applicationId": "projects", "pageId": tc.page, "componentId": tc.component,
				"metadataVersion": app["metadataVersion"],
			}
			view := call(prefix+"read", target, "")
			policy := view["policy"].(map[string]any)
			ai, _ := policy["ai"].(map[string]any)
			if view["canGenerate"] != true || ai["list"] != true || policy["formula"].(map[string]any)[tc.field] != "string" {
				t.Fatal(view)
			}
			save := maps.Clone(target)
			save["revision"], save["hidden"] = 0, []string{tc.field}
			save["columns"] = []map[string]any{{
				"id": "caption", "name": "Caption", "kind": "formula", "output": "text",
				"formula": "[" + tc.field + "]",
			}, {
				"id": "summary", "name": "Summary", "kind": "ai", "output": "text",
				"prompt": "Summarize this row",
			}}
			call(prefix+"savePersonal", save, "default-columns-"+tc.component)
			view = call(prefix+"read", target, "")
			personal := view["personal"].(map[string]any)
			if personal["revision"] != float64(1) || personal["hidden"].([]any)[0] != tc.field {
				t.Fatal(personal)
			}
		})
	}
}

func TestRuntimeTableColumnsOrganizationTabs(t *testing.T) {
	handler, _, _ := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, input map[string]any, key string) map[string]any {
		t.Helper()
		result := invokeCapability(t, root, name, map[string]any{"input": input, "idempotencyKey": key})
		if result.Status != "succeeded" {
			t.Fatalf("%s %v: status=%s error=%s", name, input["panelId"], result.Status, result.ErrorCode)
		}
		return result.Data.(map[string]any)
	}
	app := call("application.runtime.resolve", map[string]any{"applicationId": "organizations"}, "")
	const prefix = "application.runtime.tableColumns."
	target := map[string]any{
		"applicationId": "organizations", "pageId": "organizations.console",
		"componentId": "views", "panelId": "organizations", "metadataVersion": app["metadataVersion"],
	}
	view := call(prefix+"read", target, "")
	policy := view["policy"].(map[string]any)
	if ai, _ := policy["ai"].(map[string]any); ai["rowProvider"] != "protocol.organizations" ||
		policy["formula"].(map[string]any)["name"] != "string" {
		t.Fatal(view)
	}
	save := maps.Clone(target)
	save["revision"], save["hidden"], save["columns"] = 0, []string{"description"}, []any{}
	call(prefix+"savePersonal", save, "organization-table-columns")
	if view := call(prefix+"read", target, ""); view["personal"].(map[string]any)["revision"] != float64(1) {
		t.Fatal(view)
	}
	target["panelId"] = "departments"
	if view := call(prefix+"read", target, ""); view["personal"].(map[string]any)["revision"] != float64(0) {
		t.Fatal(view)
	}
}

func TestRuntimeTableColumnsRoleAIReadsOnlyAuthorizedMetadata(t *testing.T) {
	handler, pool, rootAccount := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, input map[string]any, key string) map[string]any {
		t.Helper()
		result := invokeCapability(t, root, name, map[string]any{"input": input, "idempotencyKey": key})
		if result.Status != "succeeded" {
			t.Fatalf("%s: status=%s error=%s", name, result.Status, result.ErrorCode)
		}
		return result.Data.(map[string]any)
	}
	role := call("identity.role.create", map[string]any{
		"name": "Column test role", "code": "column-test-role", "description": "Unselected description", "status": "active",
		"grants": []map[string]any{{"permission": "identity.roles.read", "effect": "allow", "scope": "ALL"}},
	}, "role-column-test-create")
	application := call("application.runtime.resolve", map[string]any{"applicationId": "permissions"}, "")
	const prefix = "application.runtime.tableColumns."
	target := map[string]any{
		"applicationId": "permissions", "pageId": "permissions.console", "componentId": "views", "panelId": "roles",
		"metadataVersion": application["metadataVersion"],
	}
	view := call(prefix+"read", target, "")
	if view["canGenerate"] != true || view["policy"].(map[string]any)["ai"].(map[string]any)["list"] != true {
		t.Fatal(view)
	}
	save := maps.Clone(target)
	save["revision"], save["hidden"] = 0, []string{}
	column := map[string]any{"id": "summary", "name": "Summary", "kind": "ai", "output": "text", "prompt": "Summarize this role"}
	save["columns"] = []map[string]any{column}
	for _, key := range []string{"fields", "related"} {
		column[key] = []string{"grants"}
		response := root.request(t, http.MethodPost, "/api/capabilities/"+prefix+"savePersonal",
			map[string]any{"input": save, "idempotencyKey": "role-column-" + key}, true)
		checkStatus(t, response, http.StatusBadRequest)
		denied := decodeBody[contracts.Error](t, response)
		if denied.Code != "invalid" || denied.Issue == nil || denied.Issue.Reason != "additionalProperties" || denied.Issue.Field != "input.columns[0]" {
			t.Fatalf("unexpected response to a column-level %s override: %+v", key, denied)
		}
		delete(column, key)
	}
	call(prefix+"savePersonal", save, "role-column-save")

	project := createProjectFixture(t, root, map[string]any{"code": "DEFAULT-AI", "name": "Default AI project"}, "default-ai-project").Data.(map[string]any)
	projectApp := call("application.runtime.resolve", map[string]any{"applicationId": "projects"}, "")
	projectTarget := map[string]any{
		"applicationId": "projects", "pageId": "project.list", "componentId": "project-list",
		"metadataVersion": projectApp["metadataVersion"],
	}
	projectSave := maps.Clone(projectTarget)
	projectSave["revision"], projectSave["hidden"] = 0, []string{}
	projectSave["columns"] = []map[string]any{column}
	call(prefix+"savePersonal", projectSave, "default-ai-project-save")

	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901")})
	registration := deployment.WithPlugins(core, deployment.BuiltinPlugins(core))
	calls := 0
	expectedRow := "Column test role"
	runtime := &runtimeModule.Module{ResolveAgent: func(context.Context, string, string) (configuration.Agent, bool, error) {
		return configuration.Agent{ID: "test", Version: 1, Tools: []string{"project.task.list@1.0.0"}}, true, nil
	}, GenerateAgent: func(_ context.Context, _ configuration.Agent, instruction, data string, _ []attachment.Image, _ []tool.BaseTool) (string, error) {
		calls++
		var supplied map[string]any
		if err := json.Unmarshal([]byte(data), &supplied); err != nil || supplied["name"] != expectedRow || supplied["status"] == nil || supplied["grants"] != nil || supplied["description"] != nil || !strings.Contains(instruction, "Summarize this role") {
			t.Fatalf("unexpected model input %q, %v", data, err)
		}
		if expectedRow == "Column test role" && (len(supplied) != 3 || supplied["memberCount"] == nil) {
			t.Fatalf("expected exactly name, memberCount and status: %v", supplied)
		}
		return `{"value":"Role summary"}`, nil
	}}
	catalog := registry.New((app.CapabilityModules{Core: core, Runtime: runtime, Registration: registration}).Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(catalog)
	g := gateway.New(gateway.Options{Registry: catalog, Identity: iam, Pool: pool, Audit: audit.NewStore(pool)})
	runtime.AgentTools = g.AgentDefinitionsFor
	runtime.Invoke = func(ctx context.Context, name, version string, input contracts.Input, key string) (*contracts.Result, error) {
		return g.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input, IdempotencyKey: key})
	}
	principal, err := iam.PrincipalForTask(t.Context(), "tenant-a", rootAccount.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), principal)
	target["columnId"], target["revision"], target["recordId"] = "personal/summary", 1, role["id"]
	request := gateway.Request{Name: prefix + "generate", Version: "1.0.0", Origin: contracts.OriginHumanUI, Input: target}
	result, err := g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusSucceeded || result.Data.(map[string]any)["value"] != "Role summary" {
		t.Fatal(result, err)
	}
	request.Origin = contracts.OriginAgent
	result, err = g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusSucceeded || result.Data.(map[string]any)["value"] != "Role summary" || calls != 2 {
		t.Fatalf("the same authorized role column was unavailable to the agent: %+v, %v, %d", result, err, calls)
	}
	target["recordId"] = 999999
	result, err = g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" || calls != 2 {
		t.Fatal(result, err, calls)
	}

	expectedRow = "Default AI project"
	projectTarget["columnId"], projectTarget["revision"], projectTarget["recordId"] = "personal/summary", 1, project["id"]
	projectTarget["providerInput"] = map[string]any{"page": 1, "pageSize": 20, "keyword": "not on this page"}
	request.Input = projectTarget
	result, err = g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" || calls != 2 {
		t.Fatal(result, err, calls)
	}
	projectTarget["providerInput"] = map[string]any{"page": 1, "pageSize": 20, "keyword": expectedRow}
	result, err = g.Invoke(ctx, request)
	if err != nil || result.Status != contracts.StatusSucceeded || calls != 3 {
		t.Fatal(result, err, calls)
	}
}
