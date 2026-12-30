package projects

import (
	"sync"

	ar "horizon/foundation/kernel/applicationruntime"
)

const (
	requirementElement = "project-requirements"
	workspaceRead      = "project.requirement.workspaceGet"
)

var registerRequirementComponent = sync.OnceFunc(func() {
	ar.RegisterUIContracts(ar.UIContract{
		Name: requirementElement, Version: "1.0", Category: "element",
		Description: "Plan-scoped requirements, editable grid and linked process views.",
		PropsSchema: `{"type":"object","additionalProperties":false}`,
		Slots:       []string{}, Events: []string{"plans", "load", "save", "confirm"}, Binding: "data",
		ReadOnly: "Do not load private requirements or send actions in preview.",
		Example:  `{"type":"component","component":{"id":"requirements","kind":"project-requirements","version":"1.0","props":{}}}`,
	})
})

var registerStoryLibrary = sync.OnceFunc(func() {
	ar.RegisterUIContracts(ar.UIContract{
		Name: "project-story-library", Version: "1.0", Category: "element",
		Description: "Project stories, requirements and linked processes.",
		PropsSchema: `{"type":"object","properties":{"view":{"type":"string","enum":["stories","flows"]}},"additionalProperties":false}`,
		Slots:       []string{}, Events: []string{"load", "save"}, Binding: "data",
		ReadOnly: "No access to project data during preview.",
		Example:  `{"type":"component","component":{"id":"stories","kind":"project-story-library","version":"1.0","props":{"view":"stories"}}}`,
	})
})

func storyLibrary(id, view string) ar.Node {
	registerStoryLibrary()
	props := map[string]any{}
	if view != "" {
		props["view"] = view
	}
	return componentLayout(id+"-panel", &ar.ComponentSpec{
		ID: id, Kind: "project-story-library", Version: "1.0", Data: "$project", Props: props,
		Events: []ar.EventBinding{
			{Event: "load", Action: "invoke", Target: libraryRead + "@1.0.0", Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("projectId", "route.id")}}},
			{Event: "save", Action: "invoke", Target: librarySave + "@1.0.0", IdempotencyKey: importKey(), Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("projectId", "route.id"), ar.Bind("expectedRevision", "event.expectedRevision"), ar.Bind("document", "event.document")}}},
		},
	})
}

func requirementWorkspace() ar.Node {
	registerRequirementComponent()
	action := func(event, name string, write bool, keys ...string) ar.EventBinding {
		fields := []ar.Mapping{ar.Bind("projectId", "route.id")}
		for _, key := range keys {
			fields = append(fields, ar.Bind(key, "event."+key))
		}
		binding := ar.EventBinding{Event: event, Action: "invoke", Target: "project.requirement." + name + "@1.0.0", Payload: ar.Expression{Kind: "object", Fields: fields}}
		if write {
			binding.IdempotencyKey = importKey()
		}
		return binding
	}
	return componentLayout("project-requirements-panel", &ar.ComponentSpec{
		ID: requirementElement, Kind: requirementElement, Version: "1.0", Data: "$project", Props: map[string]any{},
		Events: []ar.EventBinding{
			action("plans", "planSearch", false, "query"),
			action("load", "workspaceGet", false, "planId"),
			action("save", "batchApply", true, "planId", "expectedRevision", "document"),
			action("confirm", "baselineConfirm", true, "planId", "expectedRevision"),
		},
	})
}
