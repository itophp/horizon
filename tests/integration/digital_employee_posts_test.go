//go:build integration

package tests

import (
	"testing"

	"horizon/applications/digitalemployees"
	"horizon/deployment"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

func TestDigitalEmployeeAgentPosts(t *testing.T) {
	type data = map[string]any
	ctx := t.Context()
	handler, pool, root := iamFixture(t)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(ctx); err != nil {
		t.Fatal(err)
	}
	c := loginTenantIAM(t, handler, root.Username, "tenant-a")
	installDigitalEmployees(t, c)
	const ref = "trial-order-analyst"
	checkSucceeded(t, c.invoke(t, "ai.config.agent.publish", data{"baseRevision": 0, "id": ref, "instruction": "Read synthetic snapshots", "modelProfile": "", "tools": []string{}, "maxIterations": 2}, true))
	cfg := data{"name": "跟单", "role": "交期核查", "scope": "合成订单", "criteria": "净可用量", "limits": "仅建议", "source": "order", "goal": "复查", "mode": "multi", "agents": []string{ref + "@1"}, "triggers": []string{"event", "interval", "review"}, "intervalMinutes": 1, "reviewMinutes": 2}
	trialReject(t, c.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	cfg["agents"] = []string{ref + "@1", ref + "@1"}
	trialReject(t, c.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	cfg["mode"], cfg["agents"] = "main", []string{ref + "@1"}
	post := trialWrite(t, c, "post.save", cfg)
	id := data{"id": post, "revision": 1}
	evt := data{"id": post, "revision": 1, "trigger": "event", "eventKey": "one", "objectRef": "order-A", "sample": "F01", "observedAt": "2026-01-01T02:00:00+08:00"}
	trialReject(t, c.invoke(t, "digitalEmployee.run.start", evt, true), "conflict")
	trialWrite(t, c, "post.enable", id)
	trialReject(t, c.invoke(t, "digitalEmployee.post.pause", id, true), "conflict")
	evt["revision"] = 2
	first := trialWrite(t, c, "run.start", evt)
	if trialWrite(t, c, "run.start", evt) != first {
		t.Fatal("same event was queued twice")
	}
	evt["sample"] = "F02"
	trialReject(t, c.invoke(t, "digitalEmployee.run.start", evt, true), "conflict")
	evt["sample"], evt["eventKey"] = "H01", "mail"
	trialReject(t, c.invoke(t, "digitalEmployee.run.start", evt, true), "invalid")
	evt["sample"], evt["eventKey"] = "F02", "same-instant"
	duplicate := trialWrite(t, c, "run.start", evt)
	q := db.New(pool)
	read := func(id int64) db.DigitalEmployeeRun {
		t.Helper()
		row, err := q.RunByID(ctx, db.RunByIDParams{TenantID: "tenant-a", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	if row := read(duplicate); row.State != "unchanged" || row.ReviewAt.Valid || row.NextScanAt.Valid {
		t.Fatal("duplicate observation scheduled")
	}
	if row := read(first); !row.ReviewAt.Valid || !row.NextScanAt.Valid || row.ActorID != root.ID {
		t.Fatal("initial delegation missing")
	}
	evt["eventKey"], evt["objectRef"] = "other", "order-B"
	another := trialWrite(t, c, "run.start", evt)
	evt["eventKey"], evt["objectRef"], evt["sample"], evt["observedAt"] = "final", "order-A", "F03", "2026-01-01T04:30:00+08:00"
	final := trialWrite(t, c, "run.start", evt)
	if read(first).ReviewAt.Valid || read(first).NextScanAt.Valid || read(final).ReviewAt.Valid || !read(another).ReviewAt.Valid {
		t.Fatal("review scope or completed-order exclusion failed")
	}
	// A running step must be fenced by its revision and the current observation.
	for _, run := range []int64{first, another, final} {
		if err := q.ClaimRun(ctx, db.ClaimRunParams{TenantID: "tenant-a", ID: run}); err != nil {
			t.Fatal(err)
		}
	}
	active := func(id int64) bool {
		ok, err := q.ActiveRun(ctx, db.ActiveRunParams{TenantID: "tenant-a", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if active(first) || !active(another) || !active(final) {
		t.Fatal("newer snapshot guard does not respect object boundaries")
	}
	trialWrite(t, c, "post.pause", data{"id": post, "revision": 2})
	if active(another) || active(final) || read(another).NextScanAt.Valid || read(another).ReviewAt.Valid {
		t.Fatal("pause left active work")
	}
	detail := decodeData[data](t, c.invoke(t, "digitalEmployee.run.get", data{"id": first}, true))
	if detail["hasDraft"] != false || len(detail["agents"].([]any)) != 0 || len(detail["planned"].([]any)) != 1 {
		t.Fatal("planned agents were reported as executed")
	}
	trialReject(t, c.invoke(t, "digitalEmployee.draft.get", data{"id": first}, true), "not_found")
	if err := q.CreateDraft(ctx, db.CreateDraftParams{TenantID: "tenant-a", RunID: first, Content: "isolated review fixture"}); err != nil {
		t.Fatal(err)
	}
	other, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-b", "outside-review", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	b := loginTenantIAM(t, handler, other.Username, "tenant-b")
	installDigitalEmployees(t, b)
	for action, record := range map[string]int64{"post.get": post, "run.get": first, "draft.get": first} {
		trialReject(t, b.invoke(t, "digitalEmployee."+action, data{"id": record}, true), "not_found")
	}
	approval := data{"id": first, "review": "approved", "note": "verified"}
	h := projectHarnessForPool(t, pool, root)
	manager := h.account(t, "employee-run-inspector", "digitalEmployee.run.get", "digitalEmployee.draft.review")
	h.ok(t, manager, "digitalEmployee.run.get", data{"id": first})
	response, invokeErr := h.call(t, manager, "digitalEmployee.draft.review", approval)
	rejected(t, response, invokeErr, "forbidden")
	for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent, contracts.OriginAPI, contracts.OriginWorkflow} {
		response, invokeErr = h.callWith(t, h.root, "digitalEmployee.run.advance", data{"id": first, "action": "finish"}, "advance-"+string(origin), origin)
		rejected(t, response, invokeErr, "forbidden")
	}
	trialReject(t, b.invoke(t, "digitalEmployee.draft.review", approval, true), "conflict")
	trialWrite(t, c, "draft.review", approval)
	trialReject(t, c.invoke(t, "digitalEmployee.draft.review", approval, true), "conflict")
}
