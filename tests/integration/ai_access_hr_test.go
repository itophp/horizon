//go:build integration && hrintegration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"horizon/deployment"
	"horizon/foundation/kernel/approval"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

// A replacement onboarding link is a normal HR action. Only the one-use
// guest credential travels through the originating browser session.
func TestAIAccessHRSupplementExchange(t *testing.T) {
	f := newHire(t)
	draft := f.run(t, "hr.onboarding.create", hrObj{"profile": f.profile()})
	iam := identity.New(f.pool, false)
	core := governance.New(f.pool, iam, governance.Options{
		EncryptionKey:   []byte("01234567890123456789012345678901"),
		PublicWorkspace: "tenant-a", StorageRoot: t.TempDir(),
	})
	plugins := deployment.BuiltinPlugins(core)
	if err := iam.ConfigurePluginPermissions(plugins.Catalog); err != nil {
		t.Fatal(err)
	}
	registration := deployment.WithPlugins(core, plugins)
	var dispatcher *gateway.Gateway
	registration.AttachGateway = append(registration.AttachGateway, func(g *gateway.Gateway) { dispatcher = g })
	handler, _ := transport.HandlerWithRegistration(app.System{}, core, registration, iam)
	owner := loginTenantIAM(t, handler, f.rootAccount.Username, "tenant-a")
	p, err := iam.Authenticate(t.Context(), owner.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(identity.WithInteractiveTenant(t.Context(), p.TenantID), p)
	old, next := newSupplementToken(), newSupplementToken()
	manual := checkIAMInvocation(t, owner.invoke(t, hrSupplementLink, hrObj{
		"id": draft["id"], "revision": draft["revision"], "supplementToken": old,
	}, true))
	input := c.Input{"id": draft["id"], "revision": manual["revision"]}
	task := gateway.TaskReference{TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID, RunID: p.Account.ID}
	index := channelAgentTools(t, ctx, dispatcher, task)
	const tool = "hr_onboarding_issueSupplement"
	pending := agentCall(t, ctx, index, tool, input)
	if pending.Status != c.StatusAwaitingApproval || pending.ErrorCode != "secure_input_pending" || pending.ApprovalID <= 0 || pending.Data != nil {
		t.Fatalf("expected secure exchange, got %s %s", pending.Status, pending.ErrorCode)
	}
	card, err := approval.NewStore(f.pool).Get(ctx, p.TenantID, pending.ApprovalID)
	if err != nil {
		t.Fatal(err)
	}
	if fields, secure := dispatcher.SecureApprovalFields(card, p); !secure || !reflect.DeepEqual(fields, []string{"supplementToken"}) {
		t.Fatalf("unexpected guest credential fields: %v", fields)
	}
	checkLink := func(token string, valid bool) {
		t.Helper()
		result, err := dispatcher.InvokeAnonymous(ctx, hrSupplementRead, "1.0.0", c.Input{"token": token}, "", "")
		if valid {
			succeeded(t, result, err)
		} else {
			rejected(t, result, err, "not_found")
		}
	}
	path := fmt.Sprintf("/api/capabilities/approvals/%d/decisions", pending.ApprovalID)
	values := hrObj{"approve": true, "secureInput": map[string]string{"supplementToken": next}}
	other := loginTenantIAM(t, handler, f.rootAccount.Username, p.TenantID)
	checkStatus(t, other.request(t, http.MethodPost, path, values, true), http.StatusForbidden)
	checkLink(old, true)
	checkLink(next, false)
	confirmed := owner.request(t, http.MethodPost, path, values, true)
	checkStatus(t, confirmed, http.StatusOK)
	result := decodeBody[c.Result](t, confirmed)
	if result.Status != c.StatusSucceeded || result.InvocationID != pending.InvocationID || strings.Contains(confirmed.Body.String(), next) {
		t.Fatalf("link not issued by original invocation: %s %s", result.Status, result.ErrorCode)
	}
	row := decodePayload[hrObj](t, result.Data)
	if row["id"] != draft["id"] || row["revision"] != manual["revision"].(float64)+1 || row["supplementExpiresAt"] == nil {
		t.Fatal("secure completion did not update the requested onboarding case")
	}
	checkStatus(t, owner.request(t, http.MethodPost, path, values, true), http.StatusConflict)
	checkLink(old, false)
	checkLink(next, true)
	var count int
	var exposed bool
	err = f.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM cap_outbox WHERE tenant_id=$1 AND aggregate_id=$2 AND event_type='hr.onboarding.supplementIssued'),
		EXISTS (SELECT 1 FROM cap_invocations i LEFT JOIN cap_approvals a ON a.tenant_id=i.tenant_id AND a.id=i.approval_id
			WHERE i.tenant_id=$1 AND i.capability=$3 AND (strpos(concat(i.input,i.result,a.arguments),$4)>0 OR strpos(concat(i.input,i.result,a.arguments),$5)>0))`,
		p.TenantID, draft["id"], hrSupplementLink, old, next).Scan(&count, &exposed)
	if err != nil || count != 2 || exposed {
		t.Fatalf("unexpected replacement events or plaintext guest token: %d %t %v", count, exposed, err)
	}
}

// Exercise an actual application, its approval workflow and its SQL filters.
// Compare the complete projections and search by a real, newly approved employee number.
func TestAIAccessHRScopeAndApproval(t *testing.T) {
	f := newHire(t)
	ready := f.approve(t)
	f.remote.detail.Status = 6
	blocked := f.confirm(t, ready, "access-revoked")
	if blocked.Status != c.StatusFailed || blocked.Issue == nil || blocked.Issue.Reason != "hrApprovalRequired" {
		t.Fatal("business approval was not revalidated")
	}
	f.remote.detail.Status = 2
	confirmed := f.confirm(t, ready, "access-confirmed")
	if confirmed.Status != c.StatusSucceeded || f.writer.creates != 0 {
		t.Fatal("invalid arrival or external effect")
	}

	list := func(actor projectActor, origin c.Origin, input hrObj) hrObj {
		t.Helper()
		result, err := f.callWith(t, actor, "hr.onboarding.list", input, "", origin)
		if err != nil {
			t.Fatal(err)
		}
		return decodePayload[hrObj](t, result.Data)
	}
	query := hrObj{"id": ready["id"]}
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		if got := list(f.root, origin, query); got["total"] != float64(1) {
			t.Fatalf("missing permitted case via %s", origin)
		}
	}
	foreign := f.foreignHR(t)
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		if got := list(foreign, origin, query); got["total"] != float64(0) || len(got["items"].([]any)) != 0 {
			t.Fatalf("cross-tenant case visible via %s", origin)
		}
	}
	ui := list(f.root, c.OriginHumanUI, query)
	agent := list(f.root, c.OriginAgent, query)
	row := ui["items"].([]any)[0].(hrObj)
	if row["caseNo"] != ready["id"] || row["employeeNo"] == "" || row["supplement"] == nil || ui["registration"] == nil {
		t.Fatal("incomplete human control")
	}
	search := hrObj{"search": row["employeeNo"]}
	humanSearch := list(f.root, c.OriginHumanUI, search)
	if humanSearch["total"] != float64(1) || !reflect.DeepEqual(humanSearch, list(f.root, c.OriginAgent, search)) || !reflect.DeepEqual(ui, agent) {
		t.Fatal("different employee number search, records or fields")
	}
	// Exercise the same seven real queries through the tool adapter, including
	// employee data produced by this approval. No prebuilt result rows.
	index := channelAgentTools(t, f.root.ctx, f.gw, gateway.TaskReference{TenantID: "tenant-a", AccountID: f.root.id, RunID: f.root.id})
	for name, input := range map[string]c.Input{
		"hr.onboarding.list": {"id": ready["id"]}, "hr.employee.list": {"view": "staff"},
		"hr.probation.list": {}, "hr.agreement.list": {}, "hr.reminder.list": {}, "hr.report.monthly": {}, "hr.service.list": {},
	} {
		manual := f.ok(t, f.root, name, input)
		model := agentCall(t, f.root.ctx, index, strings.ReplaceAll(name, ".", "_"), input)
		if model.Status != c.StatusSucceeded || !reflect.DeepEqual(decodePayload[any](t, manual.Data), model.Data) {
			t.Errorf("%s human and Agent results differ, status %s %s", name, model.Status, model.ErrorCode)
		}
	}
}

// Reproduce a real list that used to become a failed tool result after the
// authorized Gateway read had already succeeded.
func TestAIAccessHROnboardingVolume(t *testing.T) {
	f := newHire(t)
	a := f.root
	index := channelAgentTools(t, a.ctx, f.gw, gateway.TaskReference{TenantID: "tenant-a", AccountID: a.id, RunID: a.id})
	const count = 40
	for range count {
		f.run(t, "hr.onboarding.create", hrObj{"profile": hrObj{}})
	}
	in := c.Input{}
	human := f.ok(t, a, "hr.onboarding.list", in)
	direct, err := f.callWith(t, a, "hr.onboarding.list", in, "", c.OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	want := decodePayload[hrObj](t, human.Data)
	raw, err := json.Marshal(want)
	if err != nil || len(raw) <= 12000 || want["total"] != float64(count) {
		t.Fatalf("unexpected onboarding list: bytes=%d rows=%v err=%v", len(raw), want["total"], err)
	}
	model := agentCall(t, a.ctx, index, "hr_onboarding_list", in)
	if direct.Status != c.StatusSucceeded || model.Status != c.StatusSucceeded || model.ErrorCode != "" ||
		model.InvocationID == "" || !reflect.DeepEqual(decodePayload[hrObj](t, direct.Data), want) ||
		!reflect.DeepEqual(decodePayload[hrObj](t, model.Data), want) {
		t.Fatalf("large onboarding result differs: gateway=%s tool=%s code=%s", direct.Status, model.Status, model.ErrorCode)
	}
	t.Logf("onboarding rows=%d bytes=%d, identical results across UI, Gateway and Agent tool", count, len(raw))
}
