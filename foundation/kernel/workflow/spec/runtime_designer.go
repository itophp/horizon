package spec

import "horizon/foundation/kernel/capability/contracts"

// RuntimeDesigner returns the original interactive authoring workflow. Runs pinned to the
// previous prompt remain available through RuntimeDesigners.
func RuntimeDesigner() Definition {
	return runtimeDesigner("1.1.0", "Set layoutVersion to 1.1 on new pages and on pages whose layout changes. Inspect the exact grid@1.1 or stack@1.1 layout contract before selecting properties. Use a grid for columns and a stack for a row or column of siblings. For a Space group, emit a stack with gap. Put gap on their common layout, padding on the container owning the edge, and use the declared spacing scale for base and breakpoint values. A layout contains one component or child layouts. Specify a gap, including zero, for multiple child layouts. Let hidden items collapse and verify wrapped controls fit their container.")
}

func RuntimeDesigners() []Definition {
	return []Definition{
		runtimeDesigner("1.0.0", "Use nestable Grid Layout nodes; a Layout may contain exactly one Component or multiple child Layouts, never both."),
		RuntimeDesigner(), ControlledRuntimeDesigner(), RuntimeCreator(),
	}
}

func runtimeDesigner(version, layoutRules string) Definition {
	return Definition{
		Name: "application-runtime-designer", Version: version, ResultStep: "design", FreshContext: true,
		Input: contracts.Object(map[string]*contracts.Schema{"applicationId": contracts.Str(1, 100), "request": contracts.Str(1, 4000)}, "applicationId", "request"),
		Steps: []Step{{ID: "design", Agent: &Agent{Instruction: "Design an ApplicationRuntime Schema v3 change for the supplied applicationId. Before proposing, state a compact design brief: user task, data providers, primary identifying fields and supporting information, primary versus secondary actions, Layout/Data/Component mapping, and empty/error/loading/narrow-screen review cases. " + layoutRules + " Data nodes reference only authorized read providers and components reference only registered kind@version contracts. Preserve the deployed semantic tokens and shell; never author arbitrary CSS, custom views, scripts, SQL, code URLs, permissions or capability implementations. Group filters separately from commands, prioritize identifying columns, keep settings and pagination secondary, and avoid decorative cards or invented statistics. After proposing, validate and inspect the diff; report unsupported design needs. Tool validation proves structure, not rendered visual quality: explicitly mark browser, keyboard, responsive and theme checks as unverified without actual evidence. Discover authorized contracts with definition.contracts: list names by kind, then inspect an exact name (capabilities use name@version). If applicationId is new, create a disabled V3 protocol candidate with definition.create, using only registered contracts. Otherwise inspect its current summary, then inspect only the relevant page or provider; forms are component properties, not a separate legacy section. Preserve immutable identity and deployment ownership, then use stable-ID changes to propose the user's request. Reuse trusted deployed translation keys or declare new local labels as $app:key with matching en and zhCN message resources; never invent global translation keys. Do not publish or claim publication: the proposal requires human review. If unsupported or missing evidence, explain the limitation instead of inventing contracts. Return the actual candidate version and diagnostics from tools.", Tools: []string{"application.runtime.definition.contracts@1.0.0", "application.runtime.definition.create@1.0.0", "application.runtime.definition.list@1.0.0", "application.runtime.definition.inspect@1.0.0", "application.runtime.definition.propose@1.0.0", "application.runtime.definition.validate@1.0.0", "application.runtime.definition.diff@1.0.0"}, MaxIterations: 8}, Input: map[string]Mapping{"applicationId": {From: "input", Field: "applicationId"}, "request": {From: "input", Field: "request"}}}},
	}
}
