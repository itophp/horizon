package configuration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestAgentToolCatalogReturnsEveryEligibleCapabilityWithPermissionGroups(t *testing.T) {
	definitions := make([]contracts.Definition, 36)
	for index := range definitions {
		definitions[index] = contracts.Definition{
			Name: fmt.Sprintf("ai.usage.read%d", index), Version: "1.0.0",
			Domain: "aiUsage", Layer: contracts.LayerAtomic, Risk: contracts.RiskLow,
			Approval: contracts.ApprovalAuto, ReadOnly: index != 0,
		}
	}
	lookup := func(name, version string) (registry.Entry, bool) {
		for _, definition := range definitions {
			if definition.Name == name && definition.Version == version {
				return registry.Entry{Definition: definition}, true
			}
		}
		return registry.Entry{}, false
	}
	search := func(ctx context.Context) []map[string]any {
		t.Helper()
		result, err := searchAgentTools(ctx, contracts.Input{"toolSearch": map[string]any{"keyword": "usage"}}, lookup,
			func(context.Context, []string) ([]contracts.Definition, error) { return definitions, nil },
			&identity.Service{})
		if err != nil {
			t.Fatal(err)
		}
		return result.Data.(map[string]any)["agentToolOptions"].([]map[string]any)
	}
	options := search(t.Context())
	if len(options) != len(definitions) || options[0]["name"] != "ai.usage.read0" || options[0]["write"] != true {
		t.Fatalf("catalog dropped eligible capabilities: %+v", options)
	}
	if options[0]["application"] != "ai" || options[0]["module"] != "usage" || options[1]["write"] != false {
		t.Fatalf("unexpected permission group: %+v", options[0])
	}
	if scoped := search(gateway.WithRemoteTargets(t.Context(), []string{definitions[35].Key()})); len(scoped) != 1 || scoped[0]["name"] != definitions[35].Name {
		t.Fatalf("scoped credential read other options: %+v", scoped)
	}
}

func TestAgentCatalogAcceptsLargerExplicitToolSelection(t *testing.T) {
	lookup := func(name, version string) (registry.Entry, bool) {
		return registry.Entry{Definition: contracts.Definition{
			Name: name, Version: version, Layer: contracts.LayerAtomic, ReadOnly: true,
			Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		}}, true
	}
	refs := make([]string, agentToolLimit+1)
	for index := range refs {
		refs[index] = fmt.Sprintf("fixture.record.read%d@1.0.0", index)
	}
	catalog := AgentCatalog{}
	agent := Agent{Name: "Large selection", Instruction: "Read the records", Tools: refs[:agentToolLimit], MaxIterations: 2}
	if err := catalog.publish(agent, governance.AIConfiguration{}, lookup); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Agents[0].Tools) != agentToolLimit {
		t.Fatalf("lost selected capabilities: got %d", len(catalog.Agents[0].Tools))
	}
	agent.Tools = refs
	if err := catalog.publish(agent, governance.AIConfiguration{}, lookup); contracts.Code(err) != "invalid" {
		t.Fatalf("accepted an oversized capability selection: %v", err)
	}
}

func TestPublishedAgentsShareTheGatewayCatalogAndKeepCredentialBoundaries(t *testing.T) {
	write := contracts.Definition{
		Name: "fixture.record.create", Version: "1.0.0", Layer: contracts.LayerAtomic,
		Risk: contracts.RiskMedium, Approval: contracts.ApprovalAuto,
		Idempotency: contracts.Idempotency{Required: true},
	}
	password := contracts.Object(map[string]*contracts.Schema{"password": contracts.Str(12, 128)}, "password")
	for _, change := range []func(*contracts.Definition){
		func(d *contracts.Definition) { d.Layer = contracts.LayerOrchestration },
		func(d *contracts.Definition) { d.Risk, d.Approval = contracts.RiskHigh, contracts.ApprovalConfirm },
		func(d *contracts.Definition) { d.Risk, d.Approval = contracts.RiskCritical, contracts.ApprovalFourEyes },
		func(d *contracts.Definition) { d.Output = contracts.BusinessField(contracts.Text()) },
		func(d *contracts.Definition) { d.Input = contracts.Object(password.Properties) },
		func(d *contracts.Definition) {
			d.Input, d.Output, d.Risk = password, contracts.Object(nil), contracts.RiskHigh
		},
		func(d *contracts.Definition) { d.Input, d.SecureInputFields = password, []string{"password"} },
		func(d *contracts.Definition) { d.Input = password },
		func(d *contracts.Definition) { d.Output = password },
		func(d *contracts.Definition) { d.Input, d.Output, d.TransientResult = password, password, true },
		func(d *contracts.Definition) {
			d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
		},
	} {
		candidate := write
		change(&candidate)
		if !registry.Publishable(candidate) || !ManagedToolAllowed(candidate) || !WorkbenchToolAllowed(candidate) {
			t.Errorf("eligible action unavailable: %+v", candidate)
		}
	}
	for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent} {
		candidate := write
		candidate.AllowedOrigins = []contracts.Origin{origin}
		if !slices.Contains(candidate.Problems(), "business actions must share human and Agent origins") {
			t.Fatalf("one-sided business contract was not rejected: %v", origin)
		}
	}
	for _, change := range []func(*contracts.Definition){
		func(d *contracts.Definition) { d.Tags = []string{"internal-only"} },
		func(d *contracts.Definition) { d.Approval = contracts.ApprovalForbidden },
		func(d *contracts.Definition) { d.Tags = []string{contracts.TagRemoteMCPRequired} },
		func(d *contracts.Definition) {
			d.Tags = []string{contracts.TagInteractionProtocol}
			d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI}
		},
	} {
		candidate := write
		change(&candidate)
		if registry.Publishable(candidate) || ManagedToolAllowed(candidate) || WorkbenchToolAllowed(candidate) {
			t.Errorf("ineligible action entered the published catalog: %+v", candidate)
		}
	}
}

func TestAgentInstructionAcceptsLongTextAndRemainsRequired(t *testing.T) {
	var publish, read *contracts.Schema
	for _, entry := range Entries(nil, nil, nil, nil) {
		switch entry.Definition.Name {
		case "ai.config.agent.publish":
			publish = entry.Definition.Input
		case "ai.config.read":
			read = entry.Definition.Output.Properties["agents"].Items
		}
	}
	instruction := strings.Repeat("指令", 2500)
	input := contracts.Input{
		"name": "Assistant", "instruction": instruction, "modelProfile": "",
		"tools": []any{}, "maxIterations": 5, "baseRevision": 0,
	}
	if err := publish.Validate(input); err != nil {
		t.Errorf("publish long instruction: %v", err)
	}
	if err := read.ValidateValue(map[string]any{
		"id": "assistant", "version": 1, "instruction": instruction,
		"modelProfile": "", "tools": []any{}, "maxIterations": 5,
	}); err != nil {
		t.Errorf("read long instruction: %v", err)
	}
	input["instruction"] = ""
	if err := publish.Validate(input); err == nil {
		t.Error("accepted empty instruction")
	}
	delete(input, "instruction")
	if err := publish.Validate(input); err == nil {
		t.Error("accepted missing instruction")
	}
}

func TestAgentCatalogGeneratesIDAndKeepsItAcrossVersions(t *testing.T) {
	catalog, err := readAgents(governance.AIConfiguration{})
	if err != nil {
		t.Fatal(err)
	}
	draft := Agent{Name: "  Review Agent  ", AllTools: true, Instruction: "Review the tasks", MaxIterations: 4}
	if err := catalog.publish(draft, governance.AIConfiguration{}, nil); err != nil {
		t.Fatal(err)
	}
	created := catalog.Agents[0]
	if !strings.HasPrefix(created.ID, "agent-") || created.Name != "Review Agent" || !created.AllTools || created.Version != 1 {
		t.Fatalf("unexpected generated Agent: %+v", created)
	}
	draft.ID, draft.Name = created.ID, "Follow-up Agent"
	draft.AllTools = false
	if err := catalog.publish(draft, governance.AIConfiguration{}, nil); err != nil {
		t.Fatal(err)
	}
	if catalog.Agents[1].Ref() != created.ID+"@2" || !catalog.Agents[0].AllTools || catalog.Agents[1].AllTools {
		t.Fatalf("publishing changed the previous version or tool mode: %+v", catalog)
	}
	draft.ID = "caller-created"
	if err := catalog.publish(draft, governance.AIConfiguration{}, nil); contracts.Code(err) != "not_found" {
		t.Fatalf("a named Agent accepted an unknown ID: %v", err)
	}
	draft.ID, draft.AllTools, draft.Tools = created.ID, true, []string{"fixture.record.read@1.0.0"}
	if err := catalog.publish(draft, governance.AIConfiguration{}, nil); contracts.Code(err) != "invalid" {
		t.Fatalf("all-tools mode accepted a conflicting explicit allowlist: %v", err)
	}
}

func TestAgentCatalogPublishesAndBindsExactVersions(t *testing.T) {
	catalog, err := readAgents(governance.AIConfiguration{})
	if err != nil {
		t.Fatal(err)
	}
	const tool = "fixture.record.read@1.0.0"
	const slot = "component:fixture.analysis"
	lookup := func(name, version string) (registry.Entry, bool) {
		return registry.Entry{Definition: contracts.Definition{
			Name: name, Version: version, Layer: contracts.LayerAtomic, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
			ReadOnly: name == "fixture.record.read",
		}}, version == "1.0.0"
	}
	draft := Agent{ID: "analysis", Instruction: "First instructions", Tools: []string{tool}, MaxIterations: 4}
	if err := catalog.publish(draft, governance.AIConfiguration{}, lookup); err != nil {
		t.Fatal(err)
	}
	if err := catalog.bind(slot, "analysis@1"); err != nil {
		t.Fatal(err)
	}
	draft.Instruction = "New instructions"
	if err := catalog.publish(draft, governance.AIConfiguration{}, lookup); err != nil {
		t.Fatal(err)
	}
	if catalog.Bindings[slot] != "analysis@1" || catalog.Agents[0].Instruction != "First instructions" || catalog.Agents[1].Ref() != "analysis@2" {
		t.Fatalf("publish changed the original binding or version: %+v", catalog)
	}
	if err := catalog.bind(slot, "analysis@3"); contracts.Code(err) != "not_found" {
		t.Fatalf("unpublished version: %v", err)
	}
	draft.Tools = []string{"fixture.record.write@1.0.0"}
	if err := catalog.publish(draft, governance.AIConfiguration{}, lookup); err != nil || catalog.Bindings[slot] != "analysis@1" {
		t.Fatalf("publishing a write changed the bound version: %+v %v", catalog, err)
	}
	draft.Tools = []string{"fixture.record.write@2.0.0"}
	if err := catalog.publish(draft, governance.AIConfiguration{}, lookup); contracts.Code(err) != "invalid" {
		t.Fatalf("unavailable write version was accepted: %v", err)
	}
	if err := catalog.bind(slot, ""); err != nil || catalog.Bindings[slot] != "" || len(catalog.Agents) != 3 {
		t.Fatalf("clear binding removed a published version: %+v %v", catalog, err)
	}
}
