package capcoverage

import (
	"context"
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

func TestSlotEvidence(t *testing.T) {
	app := ar.ApplicationV3{ID: "demo", Version: "1.0.0", Providers: []ar.Provider{{ID: "bad", Capability: ar.Ref("item.write")}},
		Pages: []ar.PageV3{{ID: "list", Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{Children: []ar.Node{{Type: "component", Component: &ar.ComponentSpec{ID: "panel", Props: map[string]any{"detailCapability": "item.get", "detailVersion": "2.0.0"}, Events: []ar.EventBinding{{Action: "invoke", Target: "item.write", Reauthenticate: &ar.Reauthentication{Capability: ar.Ref("item.proof")}}}}}}}}}}}
	defs := map[string]contracts.Definition{"item.write@1.0.0": {Name: "item.write"}, "item.proof@1.0.0": {Name: "item.proof", ReadOnly: true}}
	slots, err := AnalyzeSlots(app, defs)
	if err != nil || len(slots) != 4 {
		t.Fatal(err, slots)
	}
	seen := map[string]bool{}
	for _, s := range slots {
		if s.Component != "bad" && (s.Page != "list" || s.Component != "panel") {
			t.Fatal(s)
		}
		seen[s.Reason] = true
	}
	for _, want := range []string{"write_as_read", "unregistered", "unpinned", ""} {
		if !seen[want] {
			t.Fatal(want, slots)
		}
	}
}

func TestWebCallReadAndVersionBoundary(t *testing.T) {
	d := contracts.Definition{Layer: contracts.LayerAtomic, Name: "example.record.write", Version: "1.0.0", Title: "Write", Description: "Write a test record",
		Domain: "example", Entity: "example_record", Permission: "example:write", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		Idempotency: contracts.Idempotency{Required: true}, SuccessEvents: []string{"example.record.written"}, Executor: "go:test", Input: contracts.Object(nil)}
	reg := registry.New([]registry.Entry{{Definition: d, Handler: contracts.Handler{Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
		panic("static analysis must not execute any handler")
	}}}})
	if err := reg.Err(); err != nil {
		t.Fatal(err)
	}
	r := Report{}
	r.CheckWeb(reg, []WebCall{
		{Symbol: "runtimeRead", Name: d.Name, Version: d.Version},
		{Symbol: "runtimeExecute", Name: d.Name, Version: "1.0.1"},
		{Symbol: "fetch", Reason: "unresolved"},
		{Symbol: "invoke", Name: d.Name},
	})
	if len(r.Findings) != 3 || r.Web[0].Reason != "write_as_read" || r.Web[1].Reason != "unregistered" || r.Web[2].Reason != "unresolved" || r.Web[3].Version != d.Version {
		t.Fatalf("incorrect channel verdicts %+v", r)
	}
}

func TestWrongVersionAndUnexpectedOpening(t *testing.T) {
	missing, unexpected := Difference(map[string]bool{"a@1": true}, map[string]bool{"a@2": true, "private@1": true})
	if !slices.Equal(missing, []string{"a@1"}) || !slices.Equal(unexpected, []string{"a@2", "private@1"}) {
		t.Fatal(missing, unexpected)
	}
	r := Report{Actions: []Action{{Ref: "a@1", Contract: "new"}, {Ref: "b@1"}}}
	r.CheckFixture(Fixture{"a@1": {Contract: "old"}, "retired@1": {}})
	if len(r.Findings) != 3 {
		t.Fatal(r.Findings)
	}
}

func TestCurrentSourcesAndEntityReview(t *testing.T) {
	definition := func(version string, origins []contracts.Origin) registry.Entry {
		return registry.Entry{Definition: contracts.Definition{
			Layer: contracts.LayerAtomic, Name: "item.query", Version: version, Title: "Item listing", Description: "Read visible items", Domain: "records",
			Entity: "unreviewed", Permission: "records:read", ReadOnly: true, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, AllowedOrigins: origins, Input: contracts.Object(nil), Output: contracts.Object(nil), Executor: "go:item",
		}, Handler: contracts.Handler{Execute: func(context.Context, contracts.Input) (contracts.Output, error) { panic("must not run") }}}
	}
	reg := registry.New([]registry.Entry{
		definition("1.0.0", []contracts.Origin{contracts.OriginAgent, contracts.OriginHumanUI}),
		definition("1.1.0", []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}),
	})
	if err := reg.Err(); err != nil {
		t.Fatal(err)
	}
	var r Report
	if err := r.Analyze(reg.All(), nil); err != nil {
		t.Fatal(err)
	}
	r.CheckRegistry(reg, func(string) (string, bool) { return "", false }, nil)
	if len(r.Findings) != 1 || r.Findings[0].Reason != "undeclared_entity" || len(r.Actions[0].Selected) != 0 || !slices.Equal(r.Actions[1].Selected, []string{"human-ui", "agent"}) {
		t.Fatal(r.Actions, r.Findings)
	}
	r.CheckFixture(Fixture{
		r.Actions[0].Ref: {Admin: "WA", Reader: "-", Contract: r.Actions[0].Contract, Reason: "pinned"},
		r.Actions[1].Ref: {Admin: "WA", Reader: "-", Contract: r.Actions[1].Contract, Reason: "current"},
	})
	if len(r.Findings) != 2 || r.Findings[1].Reason != "ineligible_source" || r.Actions[1].Expected.Reason != "current" {
		t.Fatal(r.Findings)
	}
}

func TestCatalogDigestTracksPrivateRetrievalInputs(t *testing.T) {
	first := contracts.Definition{Name: "item.get", Version: "1.0.0"}
	second := contracts.Definition{Name: "item.list", Version: "1.0.0"}
	hash := func(defs ...contracts.Definition) string {
		t.Helper()
		d, err := CatalogDigest(defs)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	baseline := hash(first, second)
	if baseline != hash(second, first) {
		t.Fatal("registration order changed the digest")
	}
	for _, change := range []func(*contracts.Definition){
		func(d *contracts.Definition) { d.Discovery.Keywords = []string{"new synonym"} },
		func(d *contracts.Definition) { d.Choice.Target = "item.create" },
		func(d *contracts.Definition) { d.WorkflowHash = "next" },
	} {
		copy := first
		change(&copy)
		if baseline == hash(copy, second) {
			t.Fatal("trials from different catalogs cannot share evidence")
		}
	}
}

func TestCredentialOutputNeedsSecureDeliveryInsteadOfToolExclusion(t *testing.T) {
	for _, tc := range []struct {
		secured  bool
		channels string
		want     int
	}{{false, "WA", 1}, {true, "WA", 0}, {true, "WAM", 1}} {
		a := Action{Ref: "issue@1", Selected: []string{"human-ui", "agent"}, Restrictions: []string{"protected_output"}}
		if tc.secured {
			a.Restrictions = append(a.Restrictions, "secure_form")
		}
		r := Report{Actions: []Action{a}}
		r.CheckFixture(Fixture{a.Ref: {Admin: tc.channels}})
		if len(r.Findings) != tc.want {
			t.Fatalf("credential delivery %+v: %v", tc, r.Findings)
		}
	}
}
