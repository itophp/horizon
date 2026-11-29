//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"horizon/deployment"
	"horizon/deployment/database"
	gencapability "horizon/foundation/gen/capability"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestAnonymousCapabilityHTTP(t *testing.T) {
	_, pool, _ := iamFixture(t)
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey:   []byte("01234567890123456789012345678901"),
		StorageRoot:     t.TempDir(),
		PublicWorkspace: "tenant-a",
	})
	registration := deployment.WithPlugins(core, deployment.BuiltinPlugins(core))
	var dispatcher *gateway.Gateway
	registration.AttachGateway = append(registration.AttachGateway, func(g *gateway.Gateway) { dispatcher = g })

	definition := contracts.Definition{
		Name: "example.visitor.preview", Version: "1.0.0", Title: "Visitor preview",
		Domain: "example", Entity: "example_record", Layer: contracts.LayerAtomic,
		AllowedOrigins: []contracts.Origin{contracts.OriginAnonymous}, ReadOnly: true,
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, Executor: "go:test",
		Input: contracts.Object(nil),
		Output: contracts.Object(map[string]*contracts.Schema{
			"workspace": contracts.Str(1, 80), "private": contracts.Str(1, 80),
		}, "workspace"),
		OutputAccess: []contracts.FieldAccess{{Path: "private", Permission: "access:manage"}},
	}
	read := registry.Entry{Definition: definition, Handler: contracts.Handler{Execute: func(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
		p, err := identity.Current(ctx)
		if err != nil || !p.IsAnonymous() || p.Account.IsAdmin || p.Can("access:manage") {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		if _, err = dispatcher.Invoke(ctx, gateway.Request{Name: "settings.effective.read"}); err == nil {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		return contracts.Output{Data: map[string]any{"workspace": p.TenantID, "private": "restricted"}}, nil
	}}}
	write := definition
	write.Name, write.Title, write.ReadOnly = "example.visitor.submit", "Visitor submission", false
	write.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+capability+version+key"}
	write.Input = contracts.Object(map[string]*contracts.Schema{"title": contracts.Str(1, 80)}, "title")
	write.Loggable = []string{"title"}
	write.SuccessEvents = []string{"example.visitor.submitted"}
	registration.Entries = append(registration.Entries, read, registry.Entry{
		Definition: write,
		Handler: contracts.Handler{ExecuteTx: func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
			p, err := identity.Current(ctx)
			if err != nil {
				return contracts.Output{}, err
			}
			title, _ := in["title"].(string)
			if _, err = tx.Exec(ctx, "INSERT INTO example_records (tenant_id,title,created_by) VALUES ($1,$2,0)", p.TenantID, title); err != nil {
				return contracts.Output{}, err
			}
			data := map[string]any{"workspace": p.TenantID, "private": title}
			if title == "invalid output" {
				data["undeclared"] = title
			}
			return contracts.Output{Data: data, Summary: title, Events: []contracts.Event{{
				Type: write.SuccessEvents[0], AggregateType: "example_record", AggregateID: "visitor",
			}}}, nil
		}},
	})
	handler, _ := transport.HandlerWithRegistration(app.System{}, core, registration, iam)
	visitor := iamClient{handler: handler}
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	public := "/api/public/capabilities/"

	checkStatus(t, visitor.request(t, "POST", public+"settings.effective.read",
		map[string]any{"version": "1.0.0", "input": map[string]any{}}, false), http.StatusNotFound)
	checkStatus(t, visitor.request(t, "GET", "/api/capabilities", nil, false), http.StatusUnauthorized)
	checkStatus(t, visitor.request(t, "POST", public+definition.Name,
		map[string]any{"input": map[string]any{}}, false), http.StatusBadRequest)
	checkStatus(t, visitor.request(t, "POST", public+definition.Name,
		map[string]any{"version": "2.0.0", "input": map[string]any{}}, false), http.StatusNotFound)
	payload := map[string]any{"version": definition.Version, "input": map[string]any{}, "tenantId": "other-workspace"}
	checkStatus(t, owner.request(t, "POST", "/api/capabilities/"+definition.Name, payload, true), http.StatusForbidden)
	for _, client := range []iamClient{visitor, owner} {
		response := client.request(t, "POST", public+definition.Name, payload, false)
		checkStatus(t, response, http.StatusOK)
		if data := decodeData[map[string]any](t, response); len(data) != 1 || data["workspace"] != "tenant-a" {
			t.Fatalf("anonymous read must use the deployment workspace and project public fields: %v", data)
		}
	}

	submit := func(title, key string, status int) gencapability.CapabilityResult {
		t.Helper()
		body, err := json.Marshal(map[string]any{"version": write.Version, "input": map[string]any{"title": title}})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, public+write.Name, strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json")
		if key != "" {
			request.Header.Set("Idempotency-Key", key)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		checkStatus(t, response, status)
		if status != http.StatusOK {
			return gencapability.CapabilityResult{}
		}
		return decodeBody[gencapability.CapabilityResult](t, response)
	}
	const key = "71ac4c9f-0cfb-42b9-9113-74706e97d689"
	submit("public submission", "", http.StatusBadRequest)
	submit("public submission", "invalid-key", http.StatusBadRequest)
	first := submit("public submission", key, http.StatusOK)
	second := submit("public submission", key, http.StatusOK)
	if first.Status != "succeeded" || len(first.EventIds) != 1 || !second.Replayed ||
		second.InvocationID != first.InvocationID || second.Data != nil {
		t.Fatalf("anonymous submission must execute once and replay without response data: first=%+v second=%+v", first, second)
	}
	submit("different submission", key, http.StatusConflict)
	badOutput := submit("invalid output", "7469fe36-b5d8-42c7-9e86-ca594530f613", http.StatusOK)
	if badOutput.Status != "failed" || badOutput.Data != nil {
		t.Fatalf("an undeclared response field must abort the submission: %+v", badOutput)
	}
	var records, outbox int
	var origin string
	var privateAuditData bool
	if err := pool.QueryRow(t.Context(), `SELECT
	    (SELECT count(*) FROM example_records WHERE created_by=0 AND tenant_id='tenant-a'),
	    (SELECT count(*) FROM cap_outbox WHERE event_type='example.visitor.submitted' AND tenant_id='tenant-a'),
	    origin, input <> '{}'::jsonb OR result->'data' <> 'null'::jsonb OR result->>'summary' <> ''
	    FROM cap_invocations WHERE invocation_id=$1 AND account_id=0`, first.InvocationID).
		Scan(&records, &outbox, &origin, &privateAuditData); err != nil || records != 1 || outbox != 1 ||
		origin != "anonymous" || privateAuditData {
		t.Fatalf("expected one atomic submission with a redacted guest trace: records=%d outbox=%d origin=%s privateData=%t err=%v",
			records, outbox, origin, privateAuditData, err)
	}

	if _, err := pool.Exec(t.Context(), "UPDATE iam_tenants SET status='inactive' WHERE id='tenant-a'"); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, visitor.request(t, "POST", public+definition.Name, payload, false), http.StatusNotFound)
}

func TestAnonymousOriginOnInitializedDatabase(t *testing.T) {
	_, pool, _ := iamFixture(t)
	if _, err := pool.Exec(t.Context(), `ALTER TABLE cap_invocations DROP CONSTRAINT cap_invocations_origin_check,
	    ADD CONSTRAINT cap_invocations_origin_check CHECK (origin IN ('human-ui','agent','workflow','api','event','approval','capability','automation'))`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		created, err := database.Initialize(t.Context(), pool.Config().ConnString(), database.Options{})
		if err != nil || created {
			t.Fatalf("existing database must upgrade in place: created=%t err=%v", created, err)
		}
	}
	var upgraded bool
	if err := pool.QueryRow(t.Context(), `SELECT strpos(pg_get_constraintdef(oid), '''anonymous''') > 0 FROM pg_constraint
	    WHERE conrelid='cap_invocations'::regclass AND conname='cap_invocations_origin_check'`).Scan(&upgraded); err != nil || !upgraded {
		t.Fatalf("origin constraint did not upgrade: upgraded=%t err=%v", upgraded, err)
	}
}
