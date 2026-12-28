package spec

import "horizon/foundation/kernel/capability/contracts"

const runtimeDefinitions = "application.runtime.definition."

func RuntimeDesignIntent() *contracts.Schema {
	label := contracts.Object(map[string]*contracts.Schema{
		"zhCN": contracts.Str(1, 120), "en": contracts.Str(1, 120),
	}, "zhCN", "en")
	array := func(item *contracts.Schema, min, max int) *contracts.Schema {
		return &contracts.Schema{Type: "array", Items: item, MinItems: &min, MaxItems: &max}
	}
	field := contracts.Str(1, 100)
	source := contracts.Object(map[string]*contracts.Schema{
		"target": field, "from": contracts.Enum("provider", "constant"), "source": field, "field": field,
		"value": contracts.Str(1, 200),
	}, "target", "from")
	return contracts.Object(map[string]*contracts.Schema{
		"operation": contracts.Enum("add_read_view", "add_form", "clarify", "needs_capability"),
		"pageId":    field, "provider": field, "capabilityRef": contracts.Str(1, 200),
		"inputs": array(source, 0, 100), "fields": array(field, 1, 100), "label": label,
		"labels": array(contracts.Object(map[string]*contracts.Schema{"field": field, "label": label}, "field", "label"), 1, 100),
		"reason": contracts.Enum("ambiguous_scope", "ambiguous_target", "missing_read", "missing_write", "missing_template", "unsupported_layout", "missing_workflow"),
	}, "operation")
}

func ControlledRuntimeDesigner() Definition {
	return runtimeDesign("application-runtime-designer", "1.2.0", "propose")
}

func RuntimeCreator() Definition {
	return runtimeDesign("application-runtime-creator", "1.0.0", "create")
}

// RuntimeDesignTarget recognizes only these exact, immutable authoring flows.
func RuntimeDesignTarget(d Definition) string {
	switch d.Name + "@" + d.Version {
	case "application-runtime-designer@1.2.0":
		if d.Hash() == ControlledRuntimeDesigner().Hash() {
			return "propose"
		}
	case "application-runtime-creator@1.0.0":
		if d.Hash() == RuntimeCreator().Hash() {
			return "create"
		}
	}
	return ""
}

func runtimeDesign(name, version, target string) Definition {
	fields := map[string]*contracts.Schema{"request": contracts.Str(1, 4000)}
	required := []string{"request"}
	design := map[string]Mapping{"request": {From: "input", Field: "request"}}
	compile := map[string]Mapping{"intent": {From: "design", Field: "intent"}}
	save := map[string]Mapping{}
	tools := []string{runtimeDefinitions + "contracts@1.0.0"}
	goal := "Create a disabled application with a single server-paged read view. Supply the page ID, a provider ID and labels for every field."
	bind := func(key string, schema *contracts.Schema) {
		fields[key] = schema
		required = append(required, key)
		link := Mapping{From: "input", Field: key}
		design[key], compile[key], save[key] = link, link, link
	}
	if target == "propose" {
		goal = "Inspect the exact parent and relevant page and providers. Add one independent read view or, only when explicitly requested, one manual form to this page. Preserve every existing action."
		tools = append(tools, runtimeDefinitions+"list@1.0.0", runtimeDefinitions+"inspect@1.0.0")
		bind("applicationId", contracts.Str(1, 100))
		bind("baseVersion", contracts.Str(1, 50))
		bind("revision", contracts.Int(1, 1<<53))
		save["changes"] = Mapping{From: "compile", Field: "changes"}
	} else {
		bind("slug", contracts.Str(1, 50))
		save["definition"] = Mapping{From: "compile", Field: "definition"}
	}
	return Definition{Name: name, Version: version, FreshContext: true, Input: contracts.Object(fields, required...), Steps: []Step{
		{ID: "design", Input: design, Agent: &Agent{Tools: tools, MaxIterations: 8, StrictOutput: true,
			Output:      contracts.Object(map[string]*contracts.Schema{"intent": RuntimeDesignIntent()}, "intent"),
			Instruction: goal + " Read authorized metadata using definition.contracts with kind capability, query, offset, exact name@version or fragment. Return only one JSON object {\"intent\":{...}}. The intent has operation add_read_view or add_form, pageId, provider (for lists), capabilityRef (exact name@version), inputs [{target,from:provider,source,field} or {target,from:constant,value}], fields [names], label {en,zhCN}, and labels [{field,label:{en,zhCN}}]. A form has only manually entered fields and no provider or inputs. Never infer IDs, scope or a write from a read. For ambiguity return only operation clarify and reason ambiguous_scope or ambiguous_target. For a gap return only operation needs_capability and reason missing_read, missing_write, missing_template, unsupported_layout or missing_workflow. Do not emit scripts, credentials, application identity, authorization decisions, receipts or publication instructions."}},
		{ID: "compile", Capability: runtimeDefinitions + "compile", Version: "1.0.0", Input: compile},
		{ID: "save", Capability: runtimeDefinitions + target, Version: "1.0.0", Input: save},
		{ID: "validate", Capability: runtimeDefinitions + "validate", Version: "1.0.0", Input: map[string]Mapping{
			"applicationId": {From: "save", Field: "applicationId"}, "version": {From: "save", Field: "version"},
		}},
	}}
}
