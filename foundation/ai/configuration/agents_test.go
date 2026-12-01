package configuration

import (
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
)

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
		}}, true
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
	if err := catalog.publish(draft, governance.AIConfiguration{}, lookup); contracts.Code(err) != "invalid" {
		t.Fatalf("write capability was accepted: %v", err)
	}
	if err := catalog.bind(slot, ""); err != nil || catalog.Bindings[slot] != "" || len(catalog.Agents) != 2 {
		t.Fatalf("clear binding removed a published version: %+v %v", catalog, err)
	}
}
