//go:build integration

package tests

import (
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/digitalemployees"
	"horizon/deployment"
	gencap "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func installDigitalEmployees(t *testing.T, client iamClient) {
	t.Helper()
	const plugin = "com.horizon.digitalemployees"
	checkSucceeded(t, client.invoke(t, "application.runtime.installation.install", map[string]any{"pluginId": plugin, "version": "1.2.0"}, true))
	inst := decodeData[map[string]any](t, client.invoke(t, "application.runtime.installation.get", map[string]any{"pluginId": plugin}, true))
	revision := inst["installation"].(map[string]any)["revision"]
	checkSucceeded(t, client.invoke(t, "application.runtime.installation.enable", map[string]any{"pluginId": plugin, "revision": revision}, true))
}

func digitalEmployeeFixture(t *testing.T) (iamClient, *pgxpool.Pool, *genidentity.AccountRecord) {
	t.Helper()
	handler, pool, root := iamFixture(t)
	plugin := digitalemployees.Plugin{Module: digitalemployees.New(pool)}
	for range 2 {
		if err := plugin.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	client := loginTenantIAM(t, handler, root.Username, "tenant-a")
	installDigitalEmployees(t, client)
	return client, pool, root
}

func trialWrite(t *testing.T, client iamClient, action string, in map[string]any) int64 {
	t.Helper()
	result := decodeData[struct{ ID int64 }](t, client.invoke(t, "digitalEmployee."+action, in, true))
	if result.ID <= 0 {
		t.Fatal("missing digital employee receipt", action)
	}
	return result.ID
}

func trialReject(t *testing.T, response *httptest.ResponseRecorder, want string) {
	t.Helper()
	if response.Code == 403 && want == "forbidden" {
		return
	}
	res := decodeBody[gencap.CapabilityResult](t, response)
	if res.Status != "failed" || res.ErrorCode != want {
		t.Fatalf("expected %s, got %s", want, response.Body.String())
	}
}

func TestDigitalEmployeeRetiredEntrypoints(t *testing.T) {
	_, pool, root := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, root)
	for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent, contracts.OriginEvent, contracts.OriginAPI, contracts.OriginWorkflow} {
		for _, suffix := range []string{"signal.receive", "item.reviewDue", "automation.file", "employee.create", "duty.publish", "aiva.ask"} {
			result, err := h.callWith(t, h.root, "digitalEmployee."+suffix, map[string]any{}, suffix+"-"+string(origin), origin)
			rejected(t, result, err, "not_found")
		}
		result, err := h.callWith(t, h.root, "digitalEmployee.run.advance", map[string]any{"id": 1, "action": "claim"}, "claim-"+string(origin), origin)
		rejected(t, result, err, "forbidden")
		result, err = h.callWith(t, h.root, "digitalEmployee.task.complete", map[string]any{"id": 1, "review": "approved"}, "complete-"+string(origin), origin)
		rejected(t, result, err, "forbidden")
	}
}

func TestDigitalEmployeeAccess(t *testing.T) {
	type data = map[string]any
	handler, pool, admin := iamFixture(t)
	ctx := t.Context()
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(ctx); err != nil {
		t.Fatal(err)
	}
	a := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	installDigitalEmployees(t, a)
	userID := createIAMGovernanceUser(t, a, "post-observer")
	observer := loginTenantIAM(t, handler, "post-observer", "tenant-a")
	list := func(c iamClient) *httptest.ResponseRecorder {
		return c.invoke(t, "digitalEmployee.post.list", data{}, true)
	}
	trialReject(t, list(observer), "forbidden")

	const source = "project.list@1.0.0"
	checkSucceeded(t, a.invoke(t, "ai.config.agent.publish", data{
		"baseRevision": 0, "id": "project-reader", "instruction": "Read current projects", "modelProfile": "",
		"tools": []string{source}, "maxIterations": 2,
	}, true))
	cfg := data{
		"name": t.Name(), "role": "Project reviewer", "scope": "My projects", "goal": "Summarize active projects",
		"criteria": "Active status", "limits": "Read only", "source": source, "mode": "main",
		"agents": []string{"project-reader@1"}, "triggers": []string{"manual"}, "events": []string{},
		"allow": []string{source}, "deny": []string{},
	}
	id := trialWrite(t, a, "post.save", cfg)
	target := data{"id": id, "revision": 1}
	seedTenantRole(t, pool, "tenant-a", "post-read", admin.ID, userID, []*genidentity.PermissionGrant{{Permission: "digitalEmployee.post.list", Effect: "allow", Scope: "ALL"}})
	observer = loginTenantIAM(t, handler, "post-observer", "tenant-a")
	if result := decodeData[data](t, list(observer)); result["total"] != float64(1) {
		t.Fatalf("observer lost list permission: %v", result)
	}
	trialReject(t, observer.invoke(t, "digitalEmployee.post.get", data{"id": id}, true), "forbidden")
	trialReject(t, observer.invoke(t, "digitalEmployee.post.save", cfg, true), "forbidden")
	trialReject(t, observer.invoke(t, "digitalEmployee.post.remove", target, true), "forbidden")
	trialReject(t, observer.invoke(t, "digitalEmployee.post.enable", target, true), "forbidden")
	trialReject(t, observer.invoke(t, "digitalEmployee.run.list", data{}, true), "forbidden")
	other, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-b", "other-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	b := loginTenantIAM(t, handler, other.Username, "tenant-b")
	installDigitalEmployees(t, b)
	if result := decodeData[data](t, list(b)); result["total"] != float64(0) {
		t.Fatal("other tenant saw post")
	}
	trialReject(t, b.invoke(t, "digitalEmployee.post.get", data{"id": id}, true), "not_found")
	for _, action := range []string{"enable", "pause", "remove"} {
		trialReject(t, b.invoke(t, "digitalEmployee.post."+action, target, true), "not_found")
	}
	trialReject(t, b.invoke(t, "digitalEmployee.run.start", data{"id": id, "revision": 1, "trigger": "test"}, true), "not_found")
	if result := decodeData[data](t, a.invoke(t, "digitalEmployee.post.get", data{"id": id}, true)); result["enabled"] != false || result["revision"] != float64(1) {
		t.Fatal("unauthorized access changed post")
	}
}
