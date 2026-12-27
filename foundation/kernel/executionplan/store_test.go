package executionplan

import (
	"encoding/json"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func TestDecodePinnedPlanFailsClosed(t *testing.T) {
	d := contracts.Definition{Name: "example.record.list", Version: "1.0.0", Input: contracts.Object(nil)}
	original := contracts.DefaultExecutionBinding(d)
	raw, _ := json.Marshal(original)
	got, err := Decode(raw, d)
	if err != nil || got != original {
		t.Fatal(got, err)
	}
	for _, mutate := range []func(*contracts.ExecutionBinding){
		func(b *contracts.ExecutionBinding) { b.Plan.Mode = "workflow" },
		func(b *contracts.ExecutionBinding) { b.Plan.CapabilityID = "other" },
		func(b *contracts.ExecutionBinding) { b.Plan.CapabilityVersion = "2.0.0" },
		func(b *contracts.ExecutionBinding) { b.Plan.ImplementationRef = "other" },
		func(b *contracts.ExecutionBinding) { b.Plan.Status = "draft" },
		func(b *contracts.ExecutionBinding) { b.Plan.Version = 0 },
	} {
		b := original
		mutate(&b)
		raw, _ := json.Marshal(b)
		if _, err = Decode(raw, d); err == nil {
			t.Fatal("invalid pinned plan accepted", b)
		}
	}
	for _, raw := range [][]byte{nil, []byte(`{}`), []byte(`null`)} {
		if _, err = Decode(raw, d); err == nil {
			t.Fatal("missing plan accepted")
		}
	}
	hash := ContractHash(d)
	d.Input = contracts.Object(map[string]*contracts.Schema{"required": {Type: "string"}}, "required")
	if hash == ContractHash(d) {
		t.Fatal("schema change did not invalidate plan")
	}
}

func TestOwnedWorkflowPlanIsOnlyExecutableAsItsDeploymentDefault(t *testing.T) {
	d := contracts.Definition{
		Name: "example.record.list", Version: "1.0.0",
		Executor: "workflow:list-records@2.0.0", WorkflowHash: strings.Repeat("a", 64),
	}
	binding := contracts.DefaultExecutionBinding(d)
	row := dbgen.CapExecutionPlan{
		PlanID: binding.Plan.PlanID, Version: 1, Capability: d.Name, CapabilityVersion: d.Version,
		Mode: "workflow", ImplementationRef: binding.Plan.ImplementationRef, WorkflowHash: d.WorkflowHash, Status: "published",
	}
	if !Executable(row, d) || Plan(row) != binding.Plan {
		t.Fatalf("unexpected default %+v", Plan(row))
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := Decode(raw, d); err != nil || decoded != binding {
		t.Fatalf("pinned owned plan did not round-trip: %+v %v", decoded, err)
	}
	drift := d
	drift.WorkflowHash = strings.Repeat("b", 64)
	if _, err := Decode(raw, drift); err == nil || Executable(row, drift) {
		t.Fatal("changed workflow digest accepted for a published capability")
	}
	row.TenantID = "another-tenant"
	if Executable(row, d) {
		t.Fatal("tenant workflow plan selected for a capability with no native handler")
	}
	binding.Plan.OwnedWorkflow = false
	raw, err = json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(raw, d); err == nil {
		t.Fatal("legacy workflow plan interpreted as an owned workflow")
	}
}

func TestExistingDefaultCheckedBeforeBindingSelection(t *testing.T) {
	d := contracts.Definition{Name: "example.record.list", Version: "1.0.0"}
	for _, executor := range []string{"go:example.record.list", "workflow:list-records@2.0.0"} {
		d.Executor = executor
		if _, workflow := d.WorkflowExecutorRef(); workflow {
			d.WorkflowHash = strings.Repeat("a", 64)
		}
		plan := contracts.DefaultExecutionBinding(d).Plan
		stored := dbgen.CapExecutionPlan{
			PlanID: plan.PlanID, Version: 1, Capability: d.Name, CapabilityVersion: d.Version,
			Mode: plan.Mode, ImplementationRef: plan.ImplementationRef, Status: plan.Status,
			WorkflowHash: plan.WorkflowHash, ContractHash: ContractHash(d),
		}
		if err := checkDefaultPlan(stored, plan, d); err != nil {
			t.Fatal(err)
		}
		stored.ContractHash = "changed"
		if err := checkDefaultPlan(stored, plan, d); (err != nil) != plan.OwnedWorkflow {
			t.Fatalf("default contract check changed for %s: %v", executor, err)
		}
		stored.ImplementationRef = "other@1.0.0"
		if err := checkDefaultPlan(stored, plan, d); err == nil {
			t.Fatal("drifted implementation accepted")
		}
	}
}
