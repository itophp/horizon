//go:build integration

package tests

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/metadata"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/kernel/plugin/plugintest"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/scaffold/testdata/recordview"
	"horizon/internal/scaffold/testdata/sample"
)

func TestScaffoldStartup(t *testing.T) {
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, isolatedIAMDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var schema string
	if err = pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(schema, "iam_") {
		t.Fatal("missing isolated schema")
	}
	local := func(name string) string { return pgx.Identifier{schema, name}.Sanitize() }
	p := sample.Plugin{Pool: pool}
	m := plugintest.Contract(t, p)
	tables, err := metadata.Load(deployment.SchemaSources(m)...)
	if err != nil {
		t.Fatal(err)
	}
	if issues := metadata.Errors(metadata.Validate(tables, m.Catalog.Entities)); len(issues) > 0 {
		t.Fatal(issues)
	}
	// A stale copy without owner_id cannot support the index.
	if _, err = pool.Exec(ctx, "CREATE TABLE scaffold_records (id bigint, tenant_id text)"); err != nil {
		t.Fatal(err)
	}
	if err = m.Start(ctx); err == nil {
		t.Fatal("incompatible migration reported success")
	}
	if _, err = pool.Exec(ctx, "DROP TABLE "+local("scaffold_records")); err != nil {
		t.Fatal(err)
	}
	m = plugintest.Contract(t, p)
	if err = m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO scaffold_records (tenant_id,owner_id,title) VALUES ('tenant-a',1,'preserved')"); err != nil {
		t.Fatal(err)
	}
	if err = m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	// Model a populated installation predating the owner index, then a
	// second startup with the entire migration already in place.
	if _, err = pool.Exec(ctx, "DROP INDEX "+local("scaffold_records_owner")); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"upgrade", "repeat"} {
		restarted := plugintest.Contract(t, p)
		if err = restarted.Start(ctx); err != nil {
			t.Fatal(phase, err)
		}
		var intact bool
		err = pool.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(tenant_id='tenant-a' AND owner_id=1 AND title='preserved')
			AND EXISTS (SELECT 1 FROM pg_index WHERE indexrelid=to_regclass($1) AND indisvalid AND indrelid=to_regclass($2))
			FROM scaffold_records`, local("scaffold_records_owner"), local("scaffold_records")).Scan(&intact)
		if err != nil || !intact {
			t.Fatal(phase, "expected a usable owner index and the original record", err)
		}
		if err = restarted.Stop(ctx); err != nil {
			t.Fatal(phase, err)
		}
	}
}

func TestScaffoldPluginChannels(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := t.Context()
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{PublicWorkspace: "tenant-a", EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir()})
	fixture := sample.Plugin{Pool: pool}
	readonly := recordview.Plugin{Module: recordview.New(pool)}
	manager := plugin.New(append(deployment.BuiltinPlugins(core).Plugins(), fixture, readonly)...)
	if err := manager.Register(ctx); err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := manager.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	registration := deployment.WithPlugins(core, manager)
	var dispatcher *gateway.Gateway
	registration.AttachGateway = append(registration.AttachGateway, func(g *gateway.Gateway) { dispatcher = g })
	handler, _ := transport.HandlerWithRegistration(app.System{}, core, registration, iam)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	for _, step := range []struct {
		verb  string
		input contracts.Input
	}{
		{"install", contracts.Input{"pluginId": "com.horizon.scaffoldsample", "version": "1.0.0"}},
		{"enable", contracts.Input{"pluginId": "com.horizon.scaffoldsample", "revision": 1}},
		{"install", contracts.Input{"pluginId": readonly.Manifest().ID, "version": readonly.Manifest().Version}},
		{"enable", contracts.Input{"pluginId": readonly.Manifest().ID, "revision": 1}},
	} {
		checkSucceeded(t, owner.invoke(t, "application.runtime.installation."+step.verb, step.input, true))
	}
	checkSucceeded(t, owner.invoke(t, "application.runtime.page.resolve", contracts.Input{"applicationId": "scaffoldsample", "pageId": "scaffoldsample.list"}, true))
	principal, err := iam.Authenticate(ctx, owner.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx = identity.WithPrincipal(ctx, principal)
	remote := connectMCP(t, handler, owner)
	reader := decodeData[genidentity.AccountRecord](t, owner.invoke(t, "identity.account.create", map[string]any{"username": "sample-reader", "fullName": "Sample reader", "initialStatus": "active", "password": "TestOnly!2026Secure"}, true))
	seedTenantRole(t, pool, "tenant-a", "sample-reader", root.ID, reader.ID, []*genidentity.PermissionGrant{
		{Permission: "scaffoldsample.record.get", Effect: "allow", Scope: "OWN"},
		{Permission: "scaffoldsample.record.list", Effect: "allow", Scope: "OWN"},
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	limited := loginTenantIAM(t, handler, reader.Username, "tenant-a")
	subject, err := iam.Authenticate(t.Context(), limited.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	readerCtx := identity.WithPrincipal(t.Context(), subject)
	readerTools := channelAgentTools(t, readerCtx, dispatcher, gateway.TaskReference{RunID: 102, TenantID: subject.TenantID, AccountID: subject.Account.ID, IdentityBindingID: subject.IdentityBindingID})
	readerRemote := connectMCP(t, handler, limited)
	if readerTools["scaffoldsample_record_create"] != nil || readerTools["example_record_list"] != nil {
		t.Fatal("unauthorized tools reached the restricted user")
	}
	checkStatus(t, limited.invoke(t, "scaffoldsample.record.create", contracts.Input{"title": "forbidden"}, true), http.StatusForbidden)
	assertUnknownTool(t, readerCtx, readerRemote, "scaffoldsample_record_create")
	tools := channelAgentTools(t, ctx, dispatcher, gateway.TaskReference{RunID: 101, TenantID: principal.TenantID, AccountID: principal.Account.ID, IdentityBindingID: principal.IdentityBindingID})
	t.Run("generated_read_view", func(t *testing.T) {
		page := contracts.Input{"applicationId": "recordview", "pageId": "recordview.list"}
		checkSucceeded(t, owner.invoke(t, "application.runtime.page.resolve", page, true))
		denied := invokeCapability(t, limited, "application.runtime.page.resolve", map[string]any{"input": page})
		if denied.ErrorCode != "not_found" || denied.Data != nil {
			t.Fatal("restricted user received read view", denied.Status, denied.ErrorCode)
		}
		checkStatus(t, limited.invoke(t, "example.record.list", contracts.Input{}, true), http.StatusForbidden)
		assertUnknownTool(t, readerCtx, readerRemote, "example_record_list")
		checkSucceeded(t, owner.invoke(t, "example.record.create", contracts.Input{"title": "visible"}, true))
		if _, err := pool.Exec(ctx, `INSERT INTO example_records(tenant_id,created_by,title) VALUES('tenant-b',$1,'foreign')`, root.ID); err != nil {
			t.Fatal(err)
		}
		read := contracts.Input{"applicationId": page["applicationId"], "pageId": page["pageId"], "providerId": "records", "input": contracts.Input{}}
		if result := invokeCapability(t, limited, "application.runtime.data.read", map[string]any{"input": read}); result.ErrorCode != "not_found" || result.Data != nil {
			t.Fatal("restricted user received provider data", result.Status, result.ErrorCode)
		}
		visible := func(channel string, data any) {
			t.Helper()
			values, ok := data.(map[string]any)
			rows, okRows := values["records"].([]any)
			if !ok || !okRows || len(rows) != 1 || rows[0].(map[string]any)["title"] != "visible" {
				t.Fatal(channel, "unexpected records for tenant")
			}
		}
		visible("runtime", invokeCapability(t, owner, "application.runtime.data.read", map[string]any{"input": read}).Data)
		for channel, result := range map[string]contracts.Result{
			"agent": agentCall(t, ctx, tools, "example_record_list", contracts.Input{}),
			"mcp":   remoteCall(t, ctx, remote, "example_record_list", contracts.Input{}, "sample-view"),
		} {
			if result.Status != contracts.StatusSucceeded {
				t.Fatal(channel, result.ErrorCode)
			}
			visible(channel, result.Data)
		}
	})
	// Use the same owner ID in another tenant so a missing tenant predicate
	// would be observable from both direct lookups and the first page.
	var foreignID int64
	if err = pool.QueryRow(ctx, "INSERT INTO scaffold_records(tenant_id,owner_id,title) VALUES ('tenant-b',$1,'foreign') RETURNING id", root.ID).Scan(&foreignID); err != nil {
		t.Fatal(err)
	}
	for i, channel := range []string{"web", "agent", "mcp"} {
		caller := func(ctx context.Context, actor iamClient, index map[string]tool.InvokableTool, client *sdk.ClientSession) func(string, contracts.Input) contracts.Result {
			return func(verb string, input contracts.Input) contracts.Result {
				t.Helper()
				name := "scaffoldsample_record_" + verb
				body := map[string]any{"input": input, "version": "1.0.0"}
				var key string
				if verb == "create" {
					key = "sample-" + channel
					body["idempotencyKey"] = key
				}
				switch channel {
				case "agent":
					return agentCall(t, ctx, index, name, input)
				case "mcp":
					return remoteCall(t, ctx, client, name, input, key)
				default:
					response := actor.request(t, "POST", "/api/capabilities/scaffoldsample.record."+verb, body, true)
					checkStatus(t, response, http.StatusOK)
					return decodeBody[contracts.Result](t, response)
				}
			}
		}
		invoke := caller(ctx, owner, tools, remote)
		readAsLimited := caller(readerCtx, limited, readerTools, readerRemote)
		in := contracts.Input{"title": channel}
		created := invoke("create", in)
		if created.Status != contracts.StatusSucceeded || len(created.EventIDs) != 1 {
			t.Fatalf("%s: %s / %s", channel, created.Status, created.ErrorCode)
		}
		if replay := invoke("create", in); !replay.Replayed || replay.InvocationID != created.InvocationID {
			t.Fatal("missing replay", channel)
		}
		key := contracts.Input{"id": rowID(t, &created)}
		if detail := invoke("get", key); detail.Status != contracts.StatusSucceeded || detail.Data.(map[string]any)["title"] != channel {
			t.Fatal("detail", channel)
		}
		if list := invoke("list", contracts.Input{"limit": 20}); list.Status != contracts.StatusSucceeded || len(list.Data.(map[string]any)["items"].([]any)) != i+1 {
			t.Fatal("list", channel)
		}
		for boundary, result := range map[string]contracts.Result{
			"owner":  readAsLimited("get", key),
			"tenant": invoke("get", contracts.Input{"id": foreignID}),
		} {
			if result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" || result.Data != nil || len(result.EventIDs) != 0 {
				t.Fatal(channel, boundary, "scope leaked", result.Status, result.ErrorCode)
			}
		}
		if list := readAsLimited("list", contracts.Input{"limit": 20}); list.Status != contracts.StatusSucceeded || len(list.Data.(map[string]any)["items"].([]any)) != 0 {
			t.Fatal(channel, "another owner's records reached the reader list", list.Status, list.ErrorCode)
		}
	}
	if _, err = pool.Exec(ctx, `ALTER TABLE cap_invocations ADD CONSTRAINT sample_receipt_fault CHECK (idempotency_key<>'sample-fault' OR status<>'succeeded')`); err != nil {
		t.Fatal(err)
	}
	_, err = dispatcher.Invoke(ctx, gateway.Request{Name: "scaffoldsample.record.create", Version: "1.0.0", Input: contracts.Input{"title": "rollback"}, Origin: contracts.OriginHumanUI, IdempotencyKey: "sample-fault"})
	if err == nil {
		t.Fatal("expected failure")
	}
	var records, events int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM scaffold_records WHERE tenant_id='tenant-a'),(SELECT count(*) FROM cap_outbox WHERE event_type='scaffoldsample.record.created')`).Scan(&records, &events); err != nil || records != 3 || events != 3 {
		t.Fatalf("records=%d events=%d error=%v", records, events, err)
	}
}
