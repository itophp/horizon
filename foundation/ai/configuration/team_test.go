package configuration

import (
	"encoding/json"
	"slices"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
)

func TestAgentTeamCatalogPinsAssignmentsAndPreservesSoloAgents(t *testing.T) {
	const raw = `{"agents":[{"id":"review","version":1,"instruction":"Review","modelProfile":"","tools":[],"maxIterations":3}],"bindings":{}}`
	catalog, err := readAgents(governance.AIConfiguration{Overrides: map[string]json.RawMessage{agentCatalogKey: json.RawMessage(raw)}})
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := json.Marshal(catalog); err != nil || string(saved) != raw {
		t.Fatalf("a solo Agent changed its serialized form: %s %v", saved, err)
	}
	publish := func(a Agent) {
		t.Helper()
		a.Instruction, a.MaxIterations = "test", 3
		if err := catalog.publish(a, governance.AIConfiguration{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	publish(Agent{ID: "research"})
	publish(Agent{ID: "plan"})
	team := Agent{ID: "lead", Collaboration: "workflow", TokenBudget: 15000, SubAgents: []SubAgent{
		{Ref: "review@1", Description: "Review findings", DependsOn: []string{"research@1", "plan@1"}},
		{Ref: "research@1", Description: "Research"},
		{Ref: "plan@1", Description: "Plan"},
	}}
	publish(team)
	team.SubAgents[0].Description = "Changed draft"
	team.SubAgents[0].DependsOn[0] = "plan@1"
	publish(Agent{ID: "plan"})
	payload, err := json.Marshal(catalog.Agents[3])
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := agentSchema().ValidateValue(decoded); err != nil {
		t.Fatal(err)
	}
	if agent := catalog.Agents[3]; agent.TokenBudget != 15000 || agent.SubAgents[2].Ref != "plan@1" || agent.SubAgents[0].Description != "Review findings" ||
		!slices.Equal(agent.SubAgents[0].DependsOn, []string{"research@1", "plan@1"}) {
		t.Fatalf("team assignment changed with the latest version: %+v", agent)
	}
	if !slices.ContainsFunc(catalog.workbenchOptions(), func(o PublishedAgentOption) bool {
		return o.Ref == "lead@1" && o.Collaboration == "workflow"
	}) {
		t.Fatal("workbench cannot identify the selected team")
	}
	team.Collaboration = "dynamic"
	team.SubAgents = team.SubAgents[1:]
	publish(team)
	if catalog.Agents[3].Collaboration != "workflow" || catalog.Agents[5].Collaboration != "dynamic" {
		t.Fatal("updating a team changed its previous version")
	}
}

func TestAgentTeamRejectsInvalidAssignments(t *testing.T) {
	catalog := AgentCatalog{Agents: []Agent{
		{ID: "lead", Version: 1}, {ID: "first", Name: "Review", Version: 1},
		{ID: "second", Version: 1}, {ID: "duplicate", Name: "review", Version: 1},
		{ID: "nested", Version: 1, SubAgents: []SubAgent{{Ref: "first@1"}}},
	}}
	member := SubAgent{Ref: "first@1", Description: "Review"}
	for _, test := range []struct {
		mode    string
		members []SubAgent
		reason  string
	}{
		{"workflow", nil, "agent_team_required"},
		{"", []SubAgent{member}, "required"},
		{"dynamic", []SubAgent{{Ref: "first@2"}}, "agent_member_missing"},
		{"dynamic", []SubAgent{{Ref: "lead@1"}}, "agent_member_nested"},
		{"dynamic", []SubAgent{{Ref: "nested@1"}}, "agent_member_nested"},
		{"dynamic", []SubAgent{member, member}, "agent_member_duplicate"},
		{"dynamic", []SubAgent{member, {Ref: "duplicate@1", Description: "Repeat"}}, "agent_member_duplicate"},
		{"dynamic", []SubAgent{{Ref: "first@1", Description: " "}}, "agent_member_description"},
		{"dynamic", []SubAgent{member, {Ref: "second@1", Description: "Check", DependsOn: []string{"first@1"}}}, "agent_member_dependency"},
		{"workflow", []SubAgent{{Ref: "first@1", Description: "Check", DependsOn: []string{"second@1"}}}, "agent_member_dependency"},
		{"workflow", []SubAgent{member, {Ref: "second@1", Description: "Check", DependsOn: []string{"first@1", "first@1"}}}, "agent_member_dependency"},
		{"workflow", []SubAgent{{Ref: "first@1", Description: "Check", DependsOn: []string{"first@1"}}}, "agent_member_cycle"},
		{"workflow", []SubAgent{
			{Ref: "first@1", Description: "Check", DependsOn: []string{"second@1"}},
			{Ref: "second@1", Description: "Check", DependsOn: []string{"first@1"}},
		}, "agent_member_cycle"},
	} {
		parent := Agent{ID: "lead", Instruction: "Lead", MaxIterations: 3, Collaboration: test.mode, SubAgents: test.members}
		err := catalog.publish(parent, governance.AIConfiguration{}, nil)
		if issue := contracts.IssueOf(err); issue == nil || issue.Reason != test.reason || len(catalog.Agents) != 5 {
			t.Fatalf("expected %q, got %v", test.reason, err)
		}
	}
}

func TestAgentTeamRequiresTwoExplicitWorkbenchWriteGrants(t *testing.T) {
	const write = "fixture.create@1.0.0"
	lookup := func(name, version string) (registry.Entry, bool) {
		d := contracts.Definition{Name: name, Version: version, Layer: contracts.LayerAtomic,
			Risk: contracts.RiskHigh, Approval: contracts.ApprovalConfirm,
			Idempotency: contracts.Idempotency{Required: true}, Tags: []string{contracts.TagWorkbenchWrite}}
		if name == "fixture.read" {
			d.ReadOnly, d.Risk, d.Approval = true, contracts.RiskLow, contracts.ApprovalAuto
		}
		return registry.Entry{Definition: d}, true
	}
	for _, pair := range [][2]string{{write, write}, {"", write}, {write, ""}, {write, "fixture.create@2.0.0"}, {"fixture.read@1.0.0", "fixture.read@1.0.0"}} {
		agent := func(id, ref string) Agent {
			a := Agent{ID: id, Instruction: "Task", MaxIterations: 2, AllTools: ref == ""}
			if ref != "" {
				a.Tools = []string{ref}
			}
			return a
		}
		catalog := AgentCatalog{}
		if err := catalog.publish(agent("member", pair[0]), governance.AIConfiguration{}, lookup); err != nil {
			t.Fatal(err)
		}
		parent := agent("lead", pair[1])
		parent.Collaboration = "dynamic"
		parent.SubAgents = []SubAgent{{Ref: "member@1", Description: "Prepare an action", AllowWrites: true}}
		err := catalog.publish(parent, governance.AIConfiguration{}, lookup)
		if pair == [2]string{write, write} {
			if err != nil {
				t.Fatal(err)
			}
		} else if issue := contracts.IssueOf(err); issue == nil || issue.Reason != "agent_member_write" {
			t.Fatalf("unexpected write policy for %v: %v", pair, err)
		}
	}
}
