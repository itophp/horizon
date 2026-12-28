package deployment

import (
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	workflow "horizon/foundation/kernel/workflow/spec"
)

func TestProjectWorkflowRequiresOrderedMembershipReads(t *testing.T) {
	for _, step := range []workflow.Step{
		{Capability: "project.owner.transfer", Constants: map[string]any{"projectId": 3, "accountId": 5}},
		{Capability: "project.plan.create", Constants: map[string]any{"projectId": 3, "planType": "milestone", "title": "Q1", "content": "Plan", "ownerId": 5}},
		{Capability: "project.task.assign", Constants: map[string]any{"id": 7, "assigneeId": 5}},
	} {
		t.Run(step.Capability, func(t *testing.T) {
			step.ID, step.Version = "work", "1.0.0"
			d := workflow.Definition{Name: "project-membership-order", Version: "1.0.0", Input: contracts.Object(map[string]*contracts.Schema{}), Steps: []workflow.Step{
				{ID: "remove", Capability: "project.member.remove", Version: "1.0.0", Constants: map[string]any{"projectId": 3, "accountId": 5}}, step,
			}}
			if err := ValidateWorkflow(d); err == nil || !strings.Contains(err.Error(), "unordered resource conflict") {
				t.Fatalf("expected membership conflict, got %v", err)
			}
			d.Steps[0].DependsOn = []string{"work"}
			if err := ValidateWorkflow(d); err != nil {
				t.Fatal(err)
			}
		})
	}
}
