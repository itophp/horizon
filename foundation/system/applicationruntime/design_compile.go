package applicationruntime

import (
	"context"
	"encoding/json"
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	orchestration "horizon/foundation/kernel/workflow"
	"horizon/foundation/kernel/workflow/spec"
	"horizon/foundation/system/identity"
	"horizon/internal/capcoverage"
	"horizon/internal/layoutschema"
	"horizon/internal/repository/dbgen"
)

type designLabel struct {
	En   string `json:"en"`
	ZhCN string `json:"zhCN"`
}
type designSource struct {
	Target string `json:"target"`
	From   string `json:"from"`
	Source string `json:"source"`
	Field  string `json:"field"`
	Value  string `json:"value"`
}
type fieldLabel struct {
	Field string      `json:"field"`
	Label designLabel `json:"label"`
}
type designIntent struct {
	Operation     string         `json:"operation"`
	PageID        string         `json:"pageId"`
	Provider      string         `json:"provider"`
	CapabilityRef string         `json:"capabilityRef"`
	Inputs        []designSource `json:"inputs"`
	Fields        []string       `json:"fields"`
	Label         designLabel    `json:"label"`
	Labels        []fieldLabel   `json:"labels"`
	Reason        string         `json:"reason"`
}

func (m *Module) compileEntry() registry.Entry {
	input := contracts.Object(map[string]*contracts.Schema{
		"intent": spec.RuntimeDesignIntent(), "applicationId": contracts.Str(1, 100), "baseVersion": contracts.Str(1, 50),
		"revision": contracts.Int(1, 1<<53), "slug": contracts.Str(1, 50),
	}, "intent")
	output := contracts.Object(map[string]*contracts.Schema{
		"changes": {Type: "array", Items: definitionChangeInput()}, "definition": contracts.Str(1, 1<<20),
	})
	return designAction("compile", "Compile an authorized workflow intent against an exact application revision.", []contracts.Origin{contracts.OriginWorkflow}, input, output, m.compileDesign)
}

func (m *Module) compileDesign(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(m.Pool)
	target, err := orchestration.CheckDesignStep(ctx, q, p, "compile")
	if err != nil {
		return contracts.Output{}, err
	}
	base, err := m.designBase(ctx, q, p, target, in)
	if err != nil {
		return contracts.Output{}, err
	}
	bindings, err := m.designBindings(ctx, q, p)
	if err != nil {
		return contracts.Output{}, err
	}
	var args struct {
		Intent designIntent
		Slug   string
	}
	if err = contracts.Bind(in, &args); err != nil {
		return contracts.Output{}, err
	}
	c := designer{bindings: bindings, entities: map[string]contracts.Entity{}}
	for _, entity := range m.Entities {
		c.entities[entity.Name] = entity
	}
	candidate, changes, err := c.build(base, args.Slug, args.Intent)
	if err != nil {
		return contracts.Output{}, err
	}
	if err = ar.RequireCurrentPageLayouts(base.Protocol, candidate.Protocol); err != nil {
		return contracts.Output{}, err
	}
	if err = m.checkDesignSlots(candidate, bindings); err != nil {
		return contracts.Output{}, err
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(raw) > 1<<20 {
		return contracts.Output{}, contracts.Invalid("maxBytes", "definition", "1048576")
	}
	if target == "create" {
		if layoutschema.ValidateApplication(raw) != nil {
			return contracts.Output{}, contracts.Invalid("page_layout_schema", "definition.protocol.pages", "")
		}
	} else {
		for _, change := range changes {
			if change.Section == "pages" && layoutschema.ValidatePage([]byte(change.Value)) != nil {
				return contracts.Output{}, contracts.Invalid("page_layout_schema", "changes.pages", "")
			}
		}
	}
	verified, err := m.validateCandidate(ctx, q, p, candidate)
	if err != nil {
		return contracts.Output{}, err
	}
	normalized, err := json.Marshal(verified)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(normalized) > 1<<20 {
		return contracts.Output{}, contracts.Invalid("maxBytes", "definition", "1048576")
	}
	data := map[string]any{}
	save := contracts.Input{}
	if target == "create" {
		// The placeholder is used only to assemble the in-memory preview.
		// The save step creates its own identity, source and version.
		candidate.ID, candidate.Protocol.ID, candidate.ApplicationVersion = "", "", ""
		raw, err = json.Marshal(candidate)
		if err != nil {
			return contracts.Output{}, err
		}
		data["definition"] = string(raw)
		save["slug"], save["definition"] = args.Slug, string(raw)
	} else {
		if err = unchangedOutsidePlan(base, verified, changes); err != nil {
			return contracts.Output{}, err
		}
		data["changes"] = changes
		save["applicationId"], save["revision"], save["baseVersion"], save["changes"] = base.ID, in["revision"], in["baseVersion"], changes
	}
	if err = orchestration.CheckDesignBudget(ctx, data, save); err != nil {
		return contracts.Output{}, err
	}
	return projection(data)
}

func (m *Module) checkDesignSlots(app ar.ApplicationV2, bindings map[string]contracts.Definition) error {
	slots, err := capcoverage.AnalyzeSlots(*app.Protocol, m.Definitions)
	if err != nil {
		return err
	}
	for _, slot := range slots {
		ref := slot.Ref.Name + "@" + slot.Ref.Version
		if slot.Reason != "" {
			return contracts.Invalid("runtime_design_reference", "capabilityRef", "")
		}
		if _, ok := bindings[ref]; !ok && m.Definitions[ref].Installation != "" {
			return contracts.Problem("forbidden")
		}
	}
	return nil
}

func unchangedOutsidePlan(base, candidate ar.ApplicationV2, changes []ar.DefinitionChange) error {
	planned := map[string]bool{}
	for _, change := range changes {
		id := change.ID
		if change.Section == "messages" {
			id = base.ID + "_local:" + id[len("$app:"):]
		}
		planned[change.Section+"/"+id] = true
	}
	for _, impact := range ar.DefinitionImpacts(base, candidate) {
		if impact.Change == "removed" || !planned[impact.Section+"/"+impact.ID] {
			return contracts.Invalid("runtime_design_scope", "changes", "")
		}
	}
	for _, page := range base.Protocol.Pages {
		for _, updated := range candidate.Protocol.Pages {
			if page.ID != updated.ID {
				continue
			}
			refs := ar.ProtocolPageCapabilityRefs(updated)
			for _, ref := range ar.ProtocolPageCapabilityRefs(page) {
				if !slices.Contains(refs, ref) {
					return contracts.Invalid("runtime_design_scope", "changes", "")
				}
			}
		}
	}
	return nil
}
