package orchestration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

func TestOwnedResultRejectsUncoveredAndIncompatibleBranch(t *testing.T) {
	choice := contracts.Object(map[string]*contracts.Schema{"choice": {Type: "boolean"}}, "choice")
	number := contracts.Object(map[string]*contracts.Schema{"id": {Type: "integer"}}, "id")
	read := func(name string, output *contracts.Schema) registry.Entry {
		return registry.Entry{
			Definition: contracts.Definition{
				Name: name, Version: "1", Layer: contracts.LayerAtomic, Entity: "record", ReadOnly: true,
				Authorization: contracts.AuthorizationAuthenticated,
				Input:         contracts.Object(nil), Output: output, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
			},
			Handler: contracts.Handler{Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
				return contracts.Output{}, nil
			}},
		}
	}
	flow := Definition{Name: "owned-branch", Version: "1", Input: contracts.Object(nil),
		Steps: []Step{
			{ID: "choose", Capability: "test.choose", Version: "1"},
			{ID: "first", Capability: "test.read", Version: "1", When: &When{From: "choose", Field: "choice", Equals: true}},
			{ID: "other", Capability: "test.read", Version: "1", When: &When{From: "choose", Field: "choice", Equals: false}},
		},
		ResultAlternatives: map[string][]Mapping{"id": {{From: "first", Field: "id"}, {From: "other", Field: "id"}}},
	}
	owner := contracts.Definition{
		Name: "test.branch", Version: "1", Layer: contracts.LayerOrchestration, Entity: "record", ReadOnly: true,
		Input: flow.Input, Output: number, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, Permission: "test:read",
		Executor: "workflow:owned-branch@1", WorkflowHash: flow.Hash(),
	}
	r := registry.New([]registry.Entry{read("test.choose", choice), read("test.read", number), {Definition: owner}})
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	if err := flow.ValidateCapability(owner, r, nil); err != nil {
		t.Fatal(err)
	}
	data, events, err := ownedResult(flow, map[string]any{"other": map[string]any{"id": json.Number("9007199254740993")}})
	if err != nil || len(events) != 0 || data["id"] != json.Number("9007199254740993") {
		t.Fatalf("selected output: %v %v %v", data, events, err)
	}
	if _, _, err := ownedResult(flow, map[string]any{}); err == nil {
		t.Fatal("missing completed branch accepted")
	}
	flow.ResultAlternatives["id"][1].Field = "missing"
	if err := flow.ValidateCapability(owner, r, nil); err == nil || !strings.Contains(err.Error(), "result.id") {
		t.Fatalf("incompatible output error: %v", err)
	}
	flow.ResultAlternatives["id"] = flow.ResultAlternatives["id"][:1]
	if err := flow.ValidateCapability(owner, r, nil); err == nil || !strings.Contains(err.Error(), "each arm") {
		t.Fatalf("incomplete coverage error: %v", err)
	}
}

func TestWorkflowManifestRetainsLegacyRunKindsAndOwnedInput(t *testing.T) {
	d := Definition{Name: "owned", Version: "1"}
	for _, tc := range []struct {
		run    manifest
		expect runKind
	}{
		{manifest{}, runStandalone},
		{manifest{PlanResult: "native"}, runReplacement},
		{manifest{PlanResult: "graph:result"}, runReplacement},
		{manifest{RunKind: runCapabilityOwned}, runCapabilityOwned},
	} {
		tc.run.Format = 1
		tc.run.Definition = d
		tc.run.Hash = d.Hash()
		tc.run.Input = map[string]any{"id": json.Number("9007199254740993")}
		raw, err := json.Marshal(tc.run)
		if err != nil {
			t.Fatal(err)
		}
		m, err := loadManifest(raw)
		if err != nil || m.kind() != tc.expect {
			t.Fatalf("manifest: %v %v", m, err)
		}
		if tc.expect == runCapabilityOwned && m.Input["id"] != tc.run.Input["id"] {
			t.Fatalf("owned manifest rounded id %v", m.Input)
		}
	}
}
