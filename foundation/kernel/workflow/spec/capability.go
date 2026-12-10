package spec

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

// ValidateCapability checks a workflow as the registered implementation of a
// specific capability. Runtime authorization still uses the invoking principal.
func (d Definition) ValidateCapability(target contracts.Definition, r *registry.Registry, graphs []GraphDefinition) error {
	ref := d.Name + "@" + d.Version
	if err := d.validateCapability(target.Normalized(), r, graphs); err != nil {
		return fmt.Errorf("capability %s workflow %s: %w", target.Key(), ref, err)
	}
	return nil
}

func (d Definition) validateCapability(target contracts.Definition, r *registry.Registry, graphs []GraphDefinition) error {
	if err := d.ValidateWithGraphs(r, graphs); err != nil {
		return err
	}
	if target.Output == nil || target.Output.Type != "object" || len(target.Output.AnyOf) != 0 || d.ResultStep != "" {
		return fmt.Errorf("result requires a capability object Output and cannot use resultStep")
	}
	if target.Input.HasConfidentialFields() || target.Output.HasConfidentialFields() {
		return fmt.Errorf("input and output cannot declare confidential fields in a durable capability workflow")
	}
	if target.DelegationResourceID != "" || slices.Contains(target.Tags, "system-only") || slices.Contains(target.Tags, "durable-system") {
		return fmt.Errorf("workflow execution cannot use dedicated system or machine delegation authority")
	}
	if !sameSchema(d.Input, target.Input) {
		return fmt.Errorf("input schema differs from capability Input")
	}
	outputs := make(map[string]contracts.Definition, len(d.Steps))
	steps := make(map[string]Step, len(d.Steps))
	for _, step := range d.Steps {
		if step.Agent != nil || step.Graph != nil || step.Compensation != nil ||
			step.CallMode != "" && step.CallMode != "resolve_active_plan" {
			return fmt.Errorf("step %s uses a node or call mode unsupported by capability workflows", step.ID)
		}
		entry, _ := r.Resolve(step.Capability, step.Version)
		child := entry.Definition
		if child.Key() == target.Key() {
			return fmt.Errorf("step %s references its owning capability", step.ID)
		}
		if _, nested := child.WorkflowExecutorRef(); nested {
			return fmt.Errorf("step %s references nested asynchronous capability %s", step.ID, child.Key())
		}
		if child.Layer != contracts.LayerAtomic {
			return fmt.Errorf("step %s requires an atomic capability", step.ID)
		}
		if child.TransientResult || child.Input.HasConfidentialFields() || child.Output.HasConfidentialFields() ||
			slices.Contains(child.Tags, "system-only") || slices.Contains(child.Tags, "durable-system") {
			return fmt.Errorf("step %s cannot persist this capability's inputs or results", step.ID)
		}
		if err := checkCapabilityStep(target, child, step); err != nil {
			return fmt.Errorf("step %s: %w", step.ID, err)
		}
		if slices.Contains(child.Tags, "internal-only") && !child.ReadOnly && entry.Handler.ExecuteTx == nil {
			return fmt.Errorf("step %s: a private write must use a transactional handler", step.ID)
		}
		outputs[step.ID] = child
		steps[step.ID] = step
	}
	for _, step := range d.Steps {
		if err := d.validateStepInputs(step, outputs[step.ID].Input, outputs); err != nil {
			return fmt.Errorf("step %s input: %w", step.ID, err)
		}
	}
	unconditional := make(map[string]bool, len(steps))
	var isUnconditional func(string) bool
	isUnconditional = func(id string) bool {
		if result, checked := unconditional[id]; checked {
			return result
		}
		step := steps[id]
		result := step.When == nil && allDependencies(step, isUnconditional)
		unconditional[id] = result
		return result
	}
	for id := range steps {
		isUnconditional(id)
	}
	fields := maps.Clone(d.Result)
	if fields == nil {
		fields = make(map[string]Mapping)
	}
	for field, mapping := range d.Result {
		if !unconditional[mapping.From] {
			return fmt.Errorf("result.%s must use a guaranteed step or declare branch alternatives", field)
		}
		if err := validateResultMapping(field, target.Output, mapping, outputs); err != nil {
			return err
		}
	}
	for field, alternatives := range d.ResultAlternatives {
		if _, exists := fields[field]; exists {
			return fmt.Errorf("result.%s declares both a mapping and branch alternatives", field)
		}
		if !coversBranch(alternatives, d.Branches(), steps, unconditional) {
			return fmt.Errorf("result.%s alternatives must cover each arm of one guaranteed branch", field)
		}
		for _, mapping := range alternatives {
			if err := validateResultMapping(field, target.Output, mapping, outputs); err != nil {
				return err
			}
		}
		fields[field] = alternatives[0]
	}
	for _, field := range target.Output.Required {
		if _, ok := fields[field]; !ok {
			return fmt.Errorf("result.%s is required by capability Output", field)
		}
	}
	return d.validateCapabilityEvents(target, outputs, unconditional)
}

func checkCapabilityStep(target, child contracts.Definition, step Step) error {
	if target.ReadOnly && !child.ReadOnly {
		return fmt.Errorf("read-only capability cannot run a write")
	}
	for _, entity := range child.Reads {
		if !slices.Contains(target.Reads, entity) {
			return fmt.Errorf("reads undeclared resource %s", entity)
		}
	}
	for _, entity := range child.Writes {
		if !slices.Contains(target.Writes, entity) {
			return fmt.Errorf("writes undeclared resource %s", entity)
		}
	}
	for _, event := range child.SuccessEvents {
		if slices.Contains(target.SuccessEvents, event) {
			return fmt.Errorf("child owns success event %s already declared by the parent", event)
		}
	}
	if !slices.Contains(child.Tags, "internal-only") {
		if !child.ReadOnly && slices.Contains(target.Tags, contracts.TagCreatesOwnedResource) {
			return fmt.Errorf("account-owned creation requires a private write step for %s", child.Key())
		}
		if !child.AllowsOrigin(contracts.OriginWorkflow) {
			return fmt.Errorf("capability %s does not allow workflow origin", child.Key())
		}
		return nil
	}
	if !slices.Contains(child.Tags, "parent:"+target.Key()) || !child.AllowsOrigin(contracts.OriginCapability) ||
		child.Permission != "" || child.Installation != target.Installation || child.Application != target.Application ||
		child.Entity != target.Entity || child.DelegationResourceID != "" || child.Approval != contracts.ApprovalAuto || child.Risk != contracts.RiskLow {
		return fmt.Errorf("private capability %s must share its exact owner's installation, application and entity and use automatic low-risk admission", child.Key())
	}
	ownerResource, childResource := target.ResourceAttributeID, child.ResourceAttributeID
	if ownerResource != "" || childResource != "" {
		if ownerResource == "" || childResource == "" || step.Input[childResource] != (Mapping{From: "input", Field: ownerResource}) {
			return fmt.Errorf("private capability %s must preserve the owner's resource selector", child.Key())
		}
	}
	return nil
}

func (d Definition) validateStepInputs(step Step, input *contracts.Schema, outputs map[string]contracts.Definition) error {
	for field, value := range step.Constants {
		if _, mapped := step.Input[field]; mapped {
			return fmt.Errorf("%s declares both a constant and a mapping", field)
		}
		property := input.Properties[field]
		if property == nil || property.ValidateValue(value) != nil {
			return fmt.Errorf("%s constant must match the declared input field", field)
		}
	}
	for field, mapping := range step.Input {
		source := d.Input
		if mapping.From != "input" {
			source = outputs[mapping.From].Output
		}
		if source == nil || !schemaFits(source.Properties[mapping.Field], input.Properties[field]) {
			return fmt.Errorf("%s mapping %s.%s is incompatible", field, mapping.From, mapping.Field)
		}
		if slices.Contains(input.Required, field) && (!slices.Contains(source.Required, mapping.Field) ||
			projectedField(outputs[mapping.From], mapping.Field)) {
			return fmt.Errorf("%s maps a source field that is not guaranteed", field)
		}
	}
	for _, field := range input.Required {
		_, mapped := step.Input[field]
		_, constant := step.Constants[field]
		if !mapped && !constant {
			return fmt.Errorf("%s is required", field)
		}
	}
	return nil
}

func allDependencies(step Step, allowed func(string) bool) bool {
	for _, dep := range step.DependsOn {
		if !allowed(dep) {
			return false
		}
	}
	for _, mapping := range step.Input {
		if mapping.From != "input" && !allowed(mapping.From) {
			return false
		}
	}
	return true
}

func coversBranch(alternatives []Mapping, branches []BranchGroup, steps map[string]Step, unconditional map[string]bool) bool {
	sources := make(map[string]bool, len(alternatives))
	for _, mapping := range alternatives {
		if sources[mapping.From] {
			return false
		}
		sources[mapping.From] = true
	}
	for _, branch := range branches {
		if !unconditional[branch.From] || len(branch.Cases) != len(sources) {
			continue
		}
		if slices.IndexFunc(branch.Cases, func(c BranchCase) bool {
			return !sources[c.Step] || !allDependencies(steps[c.Step], func(id string) bool { return unconditional[id] })
		}) == -1 {
			return true
		}
	}
	return false
}

func validateResultMapping(field string, target *contracts.Schema, mapping Mapping, outputs map[string]contracts.Definition) error {
	child := outputs[mapping.From]
	if child.Output == nil || !schemaFits(child.Output.Properties[mapping.Field], target.Properties[field]) {
		return fmt.Errorf("result.%s mapping %s.%s is incompatible with capability Output", field, mapping.From, mapping.Field)
	}
	if projectedField(child, mapping.Field) || slices.Contains(target.Required, field) && !slices.Contains(child.Output.Required, mapping.Field) {
		return fmt.Errorf("result.%s maps an output field that is not guaranteed", field)
	}
	return nil
}

func (d Definition) validateCapabilityEvents(target contracts.Definition, outputs map[string]contracts.Definition, unconditional map[string]bool) error {
	if len(d.SuccessEvents) == 0 && !target.ReadOnly {
		return fmt.Errorf("successEvents must emit at least one declared event for a write")
	}
	seen := make(map[string]bool, len(d.SuccessEvents))
	for _, event := range d.SuccessEvents {
		if seen[event.Type] || !slices.Contains(target.SuccessEvents, event.Type) {
			return fmt.Errorf("successEvents.%s is duplicate or undeclared", event.Type)
		}
		seen[event.Type] = true
		schema := eventSource(event.AggregateID, outputs, unconditional)
		if schema == nil || schema.Type != "string" && schema.Type != "integer" {
			return fmt.Errorf("successEvents.%s.aggregateId must map a required string or integer field of a guaranteed step", event.Type)
		}
		for field, mapping := range event.Payload {
			if eventSource(mapping, outputs, unconditional) == nil {
				return fmt.Errorf("successEvents.%s.payload.%s must map a required, public field of a guaranteed step", event.Type, field)
			}
		}
	}
	for _, event := range target.SuccessEvents {
		if !seen[event] {
			return fmt.Errorf("successEvents.%s is required by capability", event)
		}
	}
	return nil
}

func eventSource(mapping Mapping, outputs map[string]contracts.Definition, unconditional map[string]bool) *contracts.Schema {
	child := outputs[mapping.From]
	if !unconditional[mapping.From] || child.Output == nil ||
		!slices.Contains(child.Output.Required, mapping.Field) || projectedField(child, mapping.Field) {
		return nil
	}
	return child.Output.Properties[mapping.Field]
}

func projectedField(definition contracts.Definition, field string) bool {
	return slices.ContainsFunc(definition.OutputAccess, func(rule contracts.FieldAccess) bool {
		return rule.Path == field || strings.HasPrefix(rule.Path, field+".")
	})
}

func sameSchema(source, target *contracts.Schema) bool {
	return contracts.Digest(contracts.Input{"schema": source}) == contracts.Digest(contracts.Input{"schema": target})
}

// schemaFits checks that every value accepted by the source is accepted by
// the destination, ignoring descriptive metadata.
func schemaFits(source, target *contracts.Schema) bool {
	if source == nil || target == nil {
		return false
	}
	if len(source.AnyOf) > 0 {
		return !slices.ContainsFunc(source.AnyOf, func(branch *contracts.Schema) bool { return !schemaFits(branch, target) })
	}
	if len(target.AnyOf) > 0 {
		return slices.ContainsFunc(target.AnyOf, func(branch *contracts.Schema) bool { return schemaFits(source, branch) })
	}
	if source.Type != target.Type && !(source.Type == "integer" && target.Type == "number") {
		return false
	}
	switch target.Type {
	case "object":
		if source.AdditionalProperties && !target.AdditionalProperties {
			return false
		}
		for _, field := range target.Required {
			if !slices.Contains(source.Required, field) {
				return false
			}
		}
		for field, property := range target.Properties {
			src := source.Properties[field]
			if src != nil && !schemaFits(src, property) || src == nil && source.AdditionalProperties {
				return false
			}
		}
		for field := range source.Properties {
			if _, ok := target.Properties[field]; !ok && !target.AdditionalProperties {
				return false
			}
		}
		return true
	case "array":
		return schemaFits(source.Items, target.Items) && boundsFit(source.MinItems, source.MaxItems, target.MinItems, target.MaxItems)
	case "integer", "number":
		return boundsFit(source.Minimum, source.Maximum, target.Minimum, target.Maximum)
	case "string":
		if len(source.Enum) > 0 {
			return !slices.ContainsFunc(source.Enum, func(value string) bool {
				return source.ValidateValue(value) == nil && target.ValidateValue(value) != nil
			})
		}
		return len(target.Enum) == 0 && (target.Format != "date" || source.Format == "date") &&
			boundsFit(source.MinLength, source.MaxLength, target.MinLength, target.MaxLength)
	case "boolean":
		return true
	default:
		return false
	}
}

func boundsFit[T int | float64](sourceMin, sourceMax, targetMin, targetMax *T) bool {
	return (targetMin == nil || sourceMin != nil && *sourceMin >= *targetMin) &&
		(targetMax == nil || sourceMax != nil && *sourceMax <= *targetMax)
}
