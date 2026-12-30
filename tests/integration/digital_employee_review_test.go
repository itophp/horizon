//go:build integration

package tests

import (
	"context"
	"testing"
	"time"

	"horizon/applications/digitalemployees"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/digitalemployeedb"
)

func TestDigitalEmployeeReviewPagesAcrossTenants(t *testing.T) {
	ctx := t.Context()
	handler, pool, root := iamFixture(t)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(ctx); err != nil {
		t.Fatal(err)
	}
	other, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-b", "review-other", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	// Every row ties on review_at. Leave all rows pending to simulate an
	// unavailable first tenant, including the final row of the full page.
	for _, owner := range []struct {
		tenant, username string
		count            int
	}{{"tenant-a", root.Username, 100}, {"tenant-b", other.Username, 1}} {
		client := loginTenantIAM(t, handler, owner.username, owner.tenant)
		installDigitalEmployees(t, client)
		employee := trialWrite(t, client, "employee.create", map[string]any{
			"name": "跟单试点", "role": "跟单员", "owner": "周主管", "scope": "合成快照",
		})
		duty := trialWrite(t, client, "duty.publish", map[string]any{
			"employeeId": employee, "source": "order", "goal": "交货核查", "criteria": "净可发量",
		})
		trialWrite(t, client, "duty.enable", map[string]any{"id": duty})
		if _, err := pool.Exec(ctx, `
			INSERT INTO digital_employee_items (tenant_id,duty_id,object_ref,event_key,sample,observed_at,review_at,action,reason,gap)
			SELECT $1,$2,'SO-'||n,'evt-'||n,'F01','2025-01-01T01:00:00Z','2025-01-01T07:00:00Z','follow_up','shortfall',20
			FROM generate_series(1,$3::int) n`, owner.tenant, duty, owner.count); err != nil {
			t.Fatal(err)
		}
	}
	q := digitalemployeedb.New(pool)
	start := digitalemployeedb.ListDueParams{PageSize: 100}
	first, err := q.ListDue(ctx, start)
	if err != nil || len(first) != 100 || first[99].TenantID != "tenant-a" {
		t.Fatalf("unexpected first review page: %d rows, %v", len(first), err)
	}
	last := first[len(first)-1]
	next, err := q.ListDue(ctx, digitalemployeedb.ListDueParams{PageSize: 100, AfterReviewAt: last.ReviewAt, AfterID: last.ID})
	if err != nil || len(next) != 1 || next[0].TenantID != "tenant-b" || next[0].ID <= last.ID || next[0].ReviewAt != last.ReviewAt {
		t.Fatalf("unexpected next review page: %+v, %v", next, err)
	}
	retry, err := q.ListDue(ctx, start)
	if err != nil || len(retry) != 100 || retry[0].ID != first[0].ID {
		t.Fatalf("first tenant was not retained for retry: %d rows, %v", len(retry), err)
	}
}

func TestDigitalEmployeeReview(t *testing.T) {
	client, pool, root := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, root)
	ctx := t.Context()
	q := digitalemployeedb.New(pool)
	employee := trialWrite(t, client, "employee.create", map[string]any{
		"name": "小满", "role": "跟单员", "owner": "周主管", "scope": "A 厂",
	})
	duty := trialWrite(t, client, "duty.publish", map[string]any{
		"employeeId": employee, "source": "order", "goal": "首批交货核查", "criteria": "使用净可发量",
	})
	trigger := func(action string) {
		t.Helper()
		trialWrite(t, client, "duty."+action, map[string]any{"id": duty})
	}
	trigger("enable")
	signal := func(key, sample, at string) int64 {
		t.Helper()
		return trialWrite(t, client, "signal.receive", map[string]any{
			"id": duty, "eventKey": key, "objectRef": "SO-217", "sample": sample,
			"observedAt": at, "reviewAt": "2025-01-01T15:00:00+08:00",
		})
	}
	item := signal("first", "F01", "2025-01-01T09:00:00+08:00")
	checkDue := func(key string) {
		t.Helper()
		rows, err := q.ListDue(ctx, digitalemployeedb.ListDueParams{PageSize: 100})
		if err != nil {
			t.Fatal(err)
		}
		if key == "" && len(rows) == 0 {
			return
		}
		if key == "" || len(rows) != 1 || rows[0].ID != item || rows[0].TenantID != "tenant-a" || rows[0].EventKey != key {
			t.Fatalf("expected pending observation %q, got %+v", key, rows)
		}
	}
	checkDue("first")

	const action = "digitalEmployee.item.reviewDue"
	system, err := identity.NewPrincipal(&genidentity.AccountRecord{Status: "active"}, "tenant-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	worker := projectActor{ctx: identity.WithPrincipal(ctx, system)}
	review := func(actor projectActor, key, attempt string) (*contracts.Result, error) {
		t.Helper()
		return h.callWith(t, actor, action, map[string]any{"id": item, "eventKey": key}, attempt, contracts.OriginEvent)
	}
	if _, err := review(h.root, "first", "review-human"); contracts.Code(err) != "forbidden" {
		t.Fatalf("human acting as timer: %v", err)
	}
	// The poll and the actual write belong to separate transactions. Both
	// must enforce a pause, even if the row was discovered just beforehand.
	trigger("pause")
	checkDue("")
	if result, err := review(worker, "first", "review-paused"); err != nil || len(result.EventIDs) != 1 {
		t.Fatalf("paused review: %+v, %v", result, err)
	}
	trigger("enable")
	checkDue("first")
	if got := signal("newer", "F02", "2025-01-01T14:00:00+08:00"); got != item {
		t.Fatalf("updated observation created a second item %d", got)
	}
	if result, err := review(worker, "first", "review-superseded"); err != nil || len(result.EventIDs) != 1 {
		t.Fatalf("superseded review: %+v, %v", result, err)
	}
	checkDue("newer")

	setApplication := func(op string) {
		t.Helper()
		const plugin = "com.horizon.digitalemployees"
		var revision int64
		if err := pool.QueryRow(ctx, "SELECT revision FROM runtime_installations WHERE tenant_id='tenant-a' AND plugin_id=$1", plugin).Scan(&revision); err != nil {
			t.Fatal(err)
		}
		result := invokeCapability(t, client, "application.runtime.application."+op, map[string]any{
			"input":          map[string]any{"pluginId": plugin, "applicationId": "digitalemployees", "revision": revision},
			"idempotencyKey": "review-application-" + op,
		})
		if result.Status != "succeeded" {
			t.Fatal(result)
		}
	}
	setApplication("disable")
	checkDue("")
	if _, err := review(worker, "newer", "review-disabled"); contracts.Code(err) != "unavailable" {
		t.Fatalf("disabled application unexpectedly callable: %v", err)
	}
	setApplication("enable")
	checkDue("newer")

	runDigitalEmployeeReview(t, h, item)
	checkDue("")
	if result, err := review(worker, "newer", "review-repeated-claim"); err != nil || len(result.EventIDs) != 1 {
		t.Fatalf("another claim of the same event: %+v, %v", result, err)
	}
	var skipped int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND event_type='digitalEmployee.item.reviewSkipped'").Scan(&skipped); err != nil || skipped != 3 {
		t.Fatalf("expected three distinct skipped attempts, got %d, %v", skipped, err)
	}
	var records, matching, events int
	if err := pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE item_id=$1 AND event_key='newer' AND sample='F02'
			AND action='review' AND reason='no_update' AND gap IS NULL),
			(SELECT count(*) FROM cap_outbox o JOIN cap_invocations v USING (tenant_id,invocation_id)
			 WHERE o.tenant_id='tenant-a' AND o.event_type='digitalEmployee.item.reviewed'
			 AND v.account_id=0 AND v.origin='event' AND v.status='succeeded' AND v.capability=$2)
		FROM digital_employee_records WHERE tenant_id='tenant-a' AND kind='review'`, item, action).Scan(&records, &matching, &events); err != nil {
		t.Fatal(err)
	}
	if records != 1 || matching != 1 || events != 1 {
		t.Fatalf("expected one current review and one system outbox event, got %d reviews, %d matching, %d events", records, matching, events)
	}
	// Completed snapshots do not enter the queue. A direct wake-up racing the
	// update must also leave the earlier review as the only no-progress record.
	if got := signal("confirmed", "F03", "2025-01-01T14:30:00+08:00"); got != item {
		t.Fatalf("confirmation split the order into a second item %d", got)
	}
	checkDue("")
	if _, err := review(worker, "confirmed", "review-complete"); err != nil {
		t.Fatal(err)
	}
	var confirmed bool
	if err := pool.QueryRow(ctx, `
		SELECT i.action='check_complete' AND i.gap=0 AND NOT i.reviewed AND i.review_at IS NULL
			AND EXISTS (SELECT 1 FROM digital_employee_records r WHERE r.tenant_id=i.tenant_id
				AND r.item_id=i.id AND r.event_key='confirmed' AND r.kind='signal' AND r.review_at IS NULL)
			AND (SELECT count(*) FROM digital_employee_records r
				WHERE r.tenant_id=i.tenant_id AND r.item_id=i.id AND r.kind='review')=1
		FROM digital_employee_items i WHERE i.tenant_id='tenant-a' AND i.id=$1`, item).Scan(&confirmed); err != nil || !confirmed {
		t.Fatalf("unexpected review after confirmation: confirmed=%v err=%v", confirmed, err)
	}
}

// Start the actual registered worker. Wait for a committed result rather
// than sleeping for a polling period, and stop it before replaying.
func runDigitalEmployeeReview(t *testing.T, h *projectHarness, item int64) {
	t.Helper()
	plugin := digitalemployees.Plugin{Module: digitalemployees.New(h.pool)}
	run := plugin.Workers()[0]
	wait, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		run(wait, h.gw, nil)
	}()
	defer func() {
		cancel()
		<-stopped
	}()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		var reviewed bool
		if err := h.pool.QueryRow(wait, "SELECT reviewed FROM digital_employee_items WHERE tenant_id='tenant-a' AND id=$1", item).Scan(&reviewed); err != nil {
			t.Fatal(err)
		}
		if reviewed {
			return
		}
		select {
		case <-wait.Done():
			t.Fatal("the real worker did not record a review before the deadline")
		case <-tick.C:
		}
	}
}
