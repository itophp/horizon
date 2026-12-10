package contracts

import (
	"regexp"
	"slices"
	"strings"
)

var workflowExecutorRef = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}@[a-zA-Z0-9][a-zA-Z0-9_.-]{0,15}$`)
var workflowExecutorHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

// TagCreatesOwnedResource declares a Workflow whose writes create a resource
// owned by the initiating account. There is no existing resource selector.
const TagCreatesOwnedResource = "creates-owned-resource"

// WorkflowExecutorRef distinguishes a capability with a Workflow implementation
// from one with a Go handler. Validation requires the reference to be pinned.
func (d Definition) WorkflowExecutorRef() (string, bool) {
	return strings.CutPrefix(d.Executor, "workflow:")
}

// HasResolvedWorkflow reports whether assembly pinned a workflow definition.
func (d Definition) HasResolvedWorkflow() bool {
	ref, owned := d.WorkflowExecutorRef()
	return owned && workflowExecutorRef.MatchString(ref) && workflowExecutorHash.MatchString(d.WorkflowHash)
}

func (d Definition) workflowExecutorProblems() []string {
	ref, owned := d.WorkflowExecutorRef()
	createsOwn := slices.Contains(d.Tags, TagCreatesOwnedResource)
	if !owned {
		if createsOwn {
			return []string{"creates-owned-resource requires a workflow executor"}
		}
		return nil
	}
	var problems []string
	if !workflowExecutorRef.MatchString(ref) {
		problems = append(problems, "executor must reference an exact workflow name and version")
	}
	if d.Layer != LayerOrchestration {
		problems = append(problems, "workflow executor requires layer orchestration")
	}
	if d.Permission == "" {
		problems = append(problems, "workflow executor requires a permission policy")
	}
	if d.Output == nil || d.Output.Type != "object" {
		problems = append(problems, "workflow executor requires an object output schema")
	}
	if d.AllowsAnonymous() {
		problems = append(problems, "workflow executor does not support anonymous origin")
	}
	if d.MachineCallable {
		problems = append(problems, "workflow executor does not support machineCallable")
	}
	if slices.Contains(d.Tags, "system-only") || slices.Contains(d.Tags, "durable-system") {
		problems = append(problems, "workflow executor requires a durable user identity")
	}
	if len(d.RowFilterAttributes) != 0 {
		problems = append(problems, "workflow executor does not support rowFilterAttributes")
	}
	if d.TransientResult {
		problems = append(problems, "workflow executor does not support transientResult")
	}
	if len(d.SecureInputFields) != 0 {
		problems = append(problems, "workflow executor does not support secureInputFields")
	}
	if d.Input.HasConfidentialFields() || d.Output.HasConfidentialFields() {
		problems = append(problems, "workflow executor requires persistable input and output fields")
	}
	if createsOwn && (d.ReadOnly || d.ResourceAttributeID != "" || d.DelegationResourceID != "" || slices.Contains(d.Tags, OrganizationScopedTag)) {
		problems = append(problems, "creates-owned-resource requires an account-owned write without an existing resource selector")
	}
	return problems
}
