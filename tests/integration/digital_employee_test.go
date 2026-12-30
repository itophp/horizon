//go:build integration

package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/digitalemployees"
	"horizon/deployment"
	gencap "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/identity"
)

func TestDigitalEmployeePinnedAgentAndConcurrentDelivery(t *testing.T) {
	c, pool, _ := digitalEmployeeFixture(t)
	ctx := t.Context()
	employee := trialWrite(t, c, "employee.create", map[string]any{
		"name": "来信分办员", "role": "人事", "owner": "招聘组", "scope": "合成邮件",
	})
	const ref = "trial-mail-reader"
	publishAgent := func(revision int) {
		t.Helper()
		checkSucceeded(t, c.invoke(t, "ai.config.agent.publish", map[string]any{
			"baseRevision": revision, "id": ref, "instruction": fmt.Sprintf("Synthetic trial %d", revision),
			"modelProfile": "", "tools": []string{}, "maxIterations": 3,
		}, true))
	}
	duty := map[string]any{"employeeId": employee, "source": "mail", "goal": "分件复核", "criteria": "仅模拟", "agentRef": ref + "@1"}
	trialReject(t, c.invoke(t, "digitalEmployee.duty.publish", duty, true), "not_found")
	publishAgent(0)
	dutyID := trialWrite(t, c, "duty.publish", duty)
	publishAgent(1)
	trialWrite(t, c, "duty.enable", map[string]any{"id": dutyID})
	versions := decodeData[struct {
		Items []struct {
			AgentRef    string
			AgentLinked bool
			Version     int
		}
	}](t, c.invoke(t, "digitalEmployee.duty.list", map[string]any{"employeeId": employee}, true))
	if len(versions.Items) != 1 || !versions.Items[0].AgentLinked || versions.Items[0].AgentRef != ref+"@1" || versions.Items[0].Version != 1 {
		t.Fatalf("invalid reference or re-publication changed the duty: %+v", versions)
	}

	// Distinct invocation keys simulate overlapping independent deliveries of
	// the same source event. Only one observation may reach the work history.
	const n = 4
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, n)
	for i := range n {
		body, err := json.Marshal(map[string]any{
			"idempotencyKey": fmt.Sprintf("trial-race-%d", i),
			"input":          map[string]any{"id": dutyID, "eventKey": "M01", "objectRef": "msg-1", "sample": "H02", "observedAt": "2026-12-29T09:30"},
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://console.test/api/capabilities/digitalEmployee.signal.receive", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://console.test")
		req.Header.Set("X-CSRF-Token", c.csrf)
		req.AddCookie(c.cookie)
		go func() {
			<-start
			w := httptest.NewRecorder()
			c.handler.ServeHTTP(w, req)
			results <- w
		}()
	}
	close(start)
	var item int64
	for range n {
		received := decodeData[struct{ ID int64 }](t, <-results)
		if received.ID < 1 || (item != 0 && item != received.ID) {
			t.Fatal("duplicate item", received.ID, item)
		}
		item = received.ID
	}
	var records, processed, duplicates int
	if err := pool.QueryRow(ctx, `SELECT
	 (SELECT count(*) FROM digital_employee_records WHERE tenant_id='tenant-a' AND item_id=$1 AND action='split_review'),
	 count(*) FILTER (WHERE event_type='digitalEmployee.signal.received'),
	 count(*) FILTER (WHERE event_type='digitalEmployee.signal.duplicate')
	 FROM cap_outbox WHERE tenant_id='tenant-a'`, item).Scan(&records, &processed, &duplicates); err != nil || records != 1 || processed != 1 || duplicates != n-1 {
		t.Fatalf("unexpected concurrent results records=%d processing=%d duplicates=%d error=%v", records, processed, duplicates, err)
	}
}

func installDigitalEmployees(t *testing.T, client iamClient) {
	t.Helper()
	const plugin = "com.horizon.digitalemployees"
	checkSucceeded(t, client.invoke(t, "application.runtime.installation.install", map[string]any{"pluginId": plugin, "version": "1.1.0"}, true))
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
		t.Fatal("missing trial receipt", action)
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

func TestDigitalEmployeeTrial(t *testing.T) {
	c, pool, _ := digitalEmployeeFixture(t)
	ctx := t.Context()
	type values = map[string]any
	profile := values{"name": "小满", "role": "跟单员", "owner": "周主管", "scope": "A 厂"}
	id := trialWrite(t, c, "employee.create", profile)
	profile["id"], profile["revision"], profile["owner"] = id, 1, "林主管"
	trialWrite(t, c, "employee.update", profile)
	trialReject(t, c.invoke(t, "digitalEmployee.employee.update", profile, true), "conflict")
	got := decodeData[values](t, c.invoke(t, "digitalEmployee.employee.get", values{"id": id}, true))
	if got["owner"] != "林主管" || got["revision"] != float64(2) {
		t.Fatal(got)
	}
	dutyInput := values{"employeeId": id, "source": "order", "goal": "核实缺口", "criteria": "按最新净可发量计算"}
	order := trialWrite(t, c, "duty.publish", dutyInput)
	dutyInput["criteria"] = "不计入待检"
	v2 := trialWrite(t, c, "duty.publish", dutyInput)
	dutyInput["source"] = "mail"
	mail := trialWrite(t, c, "duty.publish", dutyInput)
	event := values{"id": order, "eventKey": "A1", "objectRef": "SO-217", "sample": "F01", "observedAt": "2026-12-29T09:00", "reviewAt": "2026-12-29T14:00"}
	send := func() *httptest.ResponseRecorder { return c.invoke(t, "digitalEmployee.signal.receive", event, true) }
	trialReject(t, send(), "conflict")
	trialWrite(t, c, "duty.enable", values{"id": order})
	trialReject(t, c.invoke(t, "digitalEmployee.duty.enable", values{"id": v2}, true), "conflict")
	trialWrite(t, c, "duty.enable", values{"id": mail})
	delete(event, "reviewAt")
	trialReject(t, send(), "invalid")
	event["reviewAt"] = "2026-12-29T00:59:59Z"
	early := send()
	trialReject(t, early, "invalid")
	if !bytes.Contains(early.Body.Bytes(), []byte("digitalEmployeeReviewTime")) {
		t.Fatalf("missing specific review time error: %s", early.Body.String())
	}
	event["reviewAt"] = "2026-12-29T01:00:00Z"
	item := trialWrite(t, c, "signal.receive", event)
	event["observedAt"] = "2026-12-29T01:00:00Z"
	if trialWrite(t, c, "signal.receive", event) != item {
		t.Fatal("replay changed item")
	}
	event["sample"] = "F02"
	trialReject(t, send(), "conflict")
	event["eventKey"], event["observedAt"], event["reviewAt"] = "A2", "2026-12-29T14:00:00+08:00", "2026-12-29T15:00"
	if trialWrite(t, c, "signal.receive", event) != item {
		t.Fatal("new observation split item")
	}
	event["eventKey"], event["observedAt"], event["sample"] = "A0", "2026-12-29T08:00", "F01"
	if trialWrite(t, c, "signal.receive", event) != item {
		t.Fatal("late event split item")
	}
	event["sample"] = "H01"
	trialReject(t, send(), "invalid")
	event["id"], event["eventKey"], event["objectRef"], event["reviewAt"] = mail, "A1", "msg-02", ""
	trialWrite(t, c, "signal.receive", event)
	list := func(kind string) []any {
		t.Helper()
		result := decodeData[values](t, c.invoke(t, "digitalEmployee."+kind+".list", values{"page": 1, "pageSize": 20}, true))
		items := result["items"].([]any)
		if result["total"] != float64(len(items)) {
			t.Fatal(result)
		}
		return items
	}
	duties := list("duty")
	if len(duties) != 3 || duties[1].(values)["version"] != float64(2) || duties[2].(values)["criteria"] != "按最新净可发量计算" || duties[2].(values)["agentLinked"] != false {
		t.Fatal(duties)
	}
	items := list("item")
	if len(items) != 2 || items[0].(values)["gap"] != float64(5) || items[1].(values)["action"] != "propose_intake" {
		t.Fatal(items)
	}
	records := list("record")
	if len(records) != 4 || records[1].(values)["reason"] != "late" || records[3].(values)["gap"] != float64(20) {
		t.Fatal(records)
	}
	var events int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type='digitalEmployee.signal.received'").Scan(&events); err != nil || events != 4 {
		t.Fatalf("outbox count %d, %v", events, err)
	}
	trialWrite(t, c, "duty.pause", values{"id": order})
	trialWrite(t, c, "duty.enable", values{"id": v2})
	event["id"], event["sample"], event["eventKey"], event["reviewAt"] = order, "F01", "after-pause", "2026-12-29T16:00"
	trialReject(t, send(), "conflict")
	trialReject(t, c.invoke(t, "digitalEmployee.item.reviewDue", values{"id": item, "eventKey": "A2"}, true), "forbidden")
}

func TestDigitalEmployeeAccess(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	ctx := t.Context()
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(ctx); err != nil {
		t.Fatal(err)
	}
	a := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	installDigitalEmployees(t, a)
	userID := createIAMGovernanceUser(t, a, "trial-observer")
	observer := loginTenantIAM(t, handler, "trial-observer", "tenant-a")
	list := func(c iamClient) *httptest.ResponseRecorder {
		return c.invoke(t, "digitalEmployee.employee.list", map[string]any{}, true)
	}
	trialReject(t, list(observer), "forbidden")
	employee := trialWrite(t, a, "employee.create", map[string]any{"name": "小满", "role": "跟单", "owner": "林", "scope": "A"})
	duty := trialWrite(t, a, "duty.publish", map[string]any{"employeeId": employee, "source": "order", "goal": "核查", "criteria": "库存"})
	trialWrite(t, a, "duty.enable", map[string]any{"id": duty})
	snapshot := map[string]any{"id": duty, "eventKey": "stock-A", "objectRef": "SO-217", "sample": "F03",
		"observedAt": "2025-01-01T10:00:00+08:00"}
	confirmed := trialWrite(t, a, "signal.receive", snapshot)
	snapshot["reviewAt"] = "2025-01-01T16:00:00+08:00"
	if trialWrite(t, a, "signal.receive", snapshot) != confirmed {
		t.Fatal("an unused review time changed the completed item")
	}
	data := decodeData[map[string]any](t, a.invoke(t, "digitalEmployee.item.list", map[string]any{}, true))
	if data["total"] != float64(1) {
		t.Fatal(data)
	}
	item := data["items"].([]any)[0].(map[string]any)
	if _, scheduled := item["reviewAt"]; scheduled || item["gap"] != float64(0) || item["action"] != "check_complete" {
		t.Fatalf("expected completed item without a deadline: %v", item)
	}
	if data := decodeData[map[string]any](t, a.invoke(t, "digitalEmployee.record.list", map[string]any{}, true)); data["total"] != float64(1) {
		t.Fatal("missing private record", data)
	}
	seedTenantRole(t, pool, "tenant-a", "trial-read", admin.ID, userID, []*genidentity.PermissionGrant{{Permission: "digitalEmployee.employee.list", Effect: "allow", Scope: "ALL"}})
	observer = loginTenantIAM(t, handler, "trial-observer", "tenant-a")
	if r := decodeData[map[string]any](t, list(observer)); r["total"] != float64(1) {
		t.Fatal(r)
	}
	trialReject(t, observer.invoke(t, "digitalEmployee.duty.publish", map[string]any{"employeeId": employee, "source": "order", "goal": "核查", "criteria": "库存"}, true), "forbidden")
	trialReject(t, observer.invoke(t, "digitalEmployee.record.list", map[string]any{}, true), "forbidden")
	trialReject(t, observer.invoke(t, "digitalEmployee.signal.receive", snapshot, true), "forbidden")
	other, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-b", "trial-other", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	b := loginTenantIAM(t, handler, other.Username, "tenant-b")
	installDigitalEmployees(t, b)
	if r := decodeData[map[string]any](t, list(b)); r["total"] != float64(0) {
		t.Fatal(r)
	}
	trialReject(t, b.invoke(t, "digitalEmployee.employee.get", map[string]any{"id": employee}, true), "not_found")
	trialReject(t, b.invoke(t, "digitalEmployee.duty.pause", map[string]any{"id": duty}, true), "not_found")
	trialReject(t, b.invoke(t, "digitalEmployee.signal.receive", snapshot, true), "not_found")
	trialReject(t, b.invoke(t, "digitalEmployee.duty.publish", map[string]any{"employeeId": employee, "source": "order", "goal": "核查", "criteria": "库存"}, true), "not_found")
	for _, action := range []string{"duty", "item", "record"} {
		res := decodeData[map[string]any](t, b.invoke(t, fmt.Sprintf("digitalEmployee.%s.list", action), map[string]any{}, true))
		if res["total"] != float64(0) {
			t.Fatal(res)
		}
	}
}
