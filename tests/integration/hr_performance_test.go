//go:build integration

package tests

import (
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestHRPerformance(t *testing.T) {
	f := newHire(t)
	const indicator, template = "hr.indicator.", "hr.performanceTemplate."
	def := func(name, direction string) hrObj {
		return hrObj{"name": name, "scope": "Assembly", "ownerId": f.manager, "source": "Quality register", "window": "Current review period", "unit": "%", "direction": direction,
			"target": "0", "scoring": "Check the approved bands", "lowerLimit": "0", "upperLimit": "100", "weightBps": 3333, "evidence": "Signed report"}
	}
	reject := func(actor projectActor, name string, payload hrObj, code string) {
		t.Helper()
		if _, err := f.call(t, actor, name, payload); c.Code(err) != code {
			t.Fatalf("%s should return %s: %v", name, code, err)
		}
	}
	first := hrObj{"definition": def("Defects", "lower")}
	a := f.run(t, indicator+"create", first)
	b := f.run(t, indicator+"create", hrObj{"definition": def("Accepted units", "higher")})
	get := func(kind string, id any) hrObj {
		t.Helper()
		return f.run(t, kind+"get", hrObj{"id": id})
	}
	original := get(indicator, a["id"])
	if original["owner"] != "Production Lead" || original["target"] != "0" || original["weight"] != "33.33%" {
		t.Fatal(original)
	}
	one, two := original["versionId"], get(indicator, b["id"])["versionId"]
	row := func(id any, weight int) hrObj { return hrObj{"versionId": id, "weightBps": weight} }
	draft := func(cycle string, lines ...any) hrObj {
		return hrObj{"definition": hrObj{"name": "Production review", "scope": "Operators", "cycle": cycle, "indicators": lines}}
	}
	create := draft("monthly", row(one, 3333), row(two, 6666))
	reject(f.root, template+"create", draft("weekly", row(one, 10000)), "invalid")
	reject(f.root, template+"create", draft("monthly", row(one, 10001)), "invalid")
	reject(f.root, template+"create", draft("annual", row(one, 5000), row(one, 5000)), "invalid")
	draft1 := f.run(t, template+"create", create)
	reject(f.root, template+"activate", draft1, "invalid")
	reject(f.root, indicator+"get", hrObj{"id": draft1["id"]}, "not_found")
	revise := func(base hrObj, payload hrObj) hrObj {
		return hrObj{"id": base["id"], "revision": base["revision"], "definition": payload["definition"]}
	}
	revised := revise(draft1, draft("quarterly", row(one, 3333), row(two, 6667)))
	draft2 := f.run(t, template+"update", revised)
	reject(f.root, template+"update", revised, "conflict")
	reject(f.root, template+"activate", draft1, "conflict")

	reader := f.account(t, "review-reader", template+"get", template+"list")
	f.ok(t, reader, template+"get", hrObj{"id": draft2["id"]})
	reject(reader, template+"activate", draft2, "forbidden")
	reject(reader, indicator+"get", hrObj{"id": a["id"]}, "forbidden")
	noSelection := f.account(t, "review-no-lookup", template+"create", indicator+"create")
	reject(noSelection, template+"create", create, "forbidden")
	reject(noSelection, indicator+"create", first, "forbidden")
	activation := f.account(t, "review-activate", template+"activate")
	var active hrObj
	for attempt := range 2 {
		r, err := f.callWith(t, activation, template+"activate", draft2, "activate-template", c.OriginHumanUI)
		if err != nil || r.Replayed != (attempt == 1) {
			t.Fatalf("activate %d: %v %+v", attempt, err, r)
		}
		active = decodePayload[hrObj](t, r.Data)
	}
	reject(activation, template+"activate", active, "conflict")

	f.run(t, indicator+"update", revise(a, hrObj{"definition": def("Quality gate", "milestone")}))
	latest := get(indicator, a["id"])
	if latest["revision"] != float64(2) || latest["versionId"] == one {
		t.Fatal(latest)
	}
	reject(f.root, template+"create", draft("annual", row(one, 1), row(latest["versionId"], 9999)), "invalid")
	opts := f.run(t, indicator+"options", hrObj{"ids": []any{one}})["items"].([]any)
	if len(opts) != 1 || opts[0].(hrObj)["label"] != "Defects" {
		t.Fatal(opts)
	}
	if choices := f.run(t, indicator+"options", hrObj{"search": "Defects"})["items"].([]any); len(choices) != 0 {
		t.Fatal(choices)
	}
	list := f.run(t, indicator+"list", hrObj{"filters": []any{hrObj{"key": "keyword", "condition": "contains", "value": "Quality"}}})
	if list["total"] != float64(1) || list["items"].([]any)[0].(hrObj)["ownerId"] != nil {
		t.Fatal(list)
	}
	annual := f.run(t, template+"update", revise(active, draft("annual", row(two, 10000))))
	next := get(template, active["id"])
	if next["activeRevision"] != active["revision"] || next["status"] != "draft" || len(next["versions"].([]any)) != 4 {
		t.Fatal(next)
	}
	history := f.run(t, template+"get", hrObj{"id": active["id"], "viewRevision": "3"})
	if history["status"] != "active" || history["cycle"] != "quarterly" || history["totalWeight"] != "100%" || history["indicators"].([]any)[0].(hrObj)["name"] != "Defects" {
		t.Fatal(history)
	}
	if _, err := f.callWith(t, f.root, template+"get", hrObj{"id": active["id"]}, "model", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatal("model read a template", err)
	}
	// Two operators cannot both activate the same saved weights, even
	// under distinct idempotency keys. Only successful releases emit events.
	results := make(chan error, 2)
	for _, key := range []string{"annual-one", "annual-two"} {
		go func() {
			_, err := f.callWith(t, activation, template+"activate", annual, key, c.OriginHumanUI)
			results <- err
		}()
	}
	left, right := <-results, <-results
	if !(left == nil && c.Code(right) == "conflict" || right == nil && c.Code(left) == "conflict") {
		t.Fatal("concurrent release", left, right)
	}
	var count int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM cap_outbox
 WHERE tenant_id='tenant-a' AND event_type='hr.performanceTemplate.activated' AND aggregate_id=$1`, annual["id"]).Scan(&count); err != nil || count != 2 {
		t.Fatal("release events", count, err)
	}
	if prior := f.run(t, template+"get", hrObj{"id": annual["id"], "viewRevision": "3"}); prior["status"] != "superseded" || prior["activeRevision"] != float64(5) {
		t.Fatal("previous release", prior)
	}
	foreign := f.foreignHR(t)
	reject(foreign, indicator+"get", hrObj{"id": a["id"]}, "not_found")
	reject(foreign, template+"get", hrObj{"id": active["id"]}, "not_found")
	reject(foreign, template+"create", create, "invalid")
	reject(foreign, template+"activate", draft2, "not_found")
	if rows := decodePayload[hrObj](t, f.ok(t, foreign, indicator+"options", hrObj{"ids": []any{one}}).Data)["items"].([]any); len(rows) != 0 {
		t.Fatal("cross-tenant indicator options")
	}
}
