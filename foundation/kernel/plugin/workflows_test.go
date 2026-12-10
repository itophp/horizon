package plugin

import (
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/workflow/spec"
)

type workflowPlugin struct {
	testPlugin
	definitions []spec.Definition
}

func (p workflowPlugin) Workflows() []spec.Definition { return p.definitions }

func TestWorkflowExecutionMustUseTheContributingInstallation(t *testing.T) {
	flow := spec.Definition{Name: "sample", Version: "1.0.0"}
	owner := workflowPlugin{testPlugin: testPlugin{id: "owner"}, definitions: []spec.Definition{flow}}
	catalog := Catalog{}
	entry := registry.Entry{Definition: contracts.Definition{
		Name: "sample.action.run", Version: "1.0.0",
		Installation: "owner", Executor: "workflow:sample@1.0.0",
	}}
	entries := []registry.Entry{entry}
	if err := catalog.registerWorkflows(owner, "owner", entries); err != nil {
		t.Fatal(err)
	}
	if ref := "sample@1.0.0"; catalog.WorkflowInstallations[ref] != "owner" || entries[0].Definition.WorkflowHash != flow.Hash() {
		t.Fatalf("%s did not retain its installation and workflow digest", ref)
	}

	entry.Definition.Installation = "consumer"
	consumer := workflowPlugin{testPlugin: testPlugin{id: "consumer"}}
	err := catalog.registerWorkflows(consumer, "consumer", []registry.Entry{entry})
	if err == nil || !strings.Contains(err.Error(), entry.Definition.Key()) || !strings.Contains(err.Error(), "sample@1.0.0") {
		t.Fatalf("cross-installation executor lacked a precise rejection: %v", err)
	}
}
