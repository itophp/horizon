package deployment

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"horizon/foundation/ai/configuration"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/policy"
	"horizon/foundation/runtime/app"
	"horizon/internal/accessreview"
)

// This is reviewed evidence of registered access, never runtime authorization.
// Compare exact versions, including pinned older ones. Do not derive expected
// exclusions from the very tags/origins under test.
func TestAIAccessCatalog(t *testing.T) {
	got := map[string]string{}
	for _, e := range (app.CapabilityModules{Registration: Register(nil)}).Entries() {
		d := e.Definition.Normalized()
		if _, seen := got[d.Key()]; seen {
			t.Fatalf("duplicate capability %s", d.Key())
		}
		got[d.Key()] = accessProjection(d)
		if registry.Discoverable(d, c.OriginHumanUI) && !d.AllowsOrigin(c.OriginAgent) {
			switch d.Name {
			case "ai.task.choose", "ai.task.cancel", "ai.job.start", "ai.job.retry", "application.runtime.definition.receipt":
				// Interactive control or proof of the original design request.
			default:
				t.Errorf("new human-only action %s", d.Key())
			}
		}
		if d.AllowsOrigin(c.OriginAgent) && d.AllowsOrigin(c.OriginHumanUI) && registry.Discoverable(d, c.OriginHumanUI) {
			if !registry.Discoverable(d, c.OriginAgent) {
				t.Errorf("business action hidden from Agent: %s", d.Key())
			}
			caller := c.Caller{Grants: []string{d.Authority()}, RestrictAdmin: true}
			human, agent := policy.Admit(d, caller, c.OriginHumanUI), policy.Admit(d, caller, c.OriginAgent)
			if len(d.SecureInputFields) == 0 && human != agent {
				t.Errorf("approval differs for %s", d.Key())
			}
			if !d.Output.HasConfidentialFields() && (!d.Input.NeedsConfidentialInput(c.Input{}) || len(d.SecureInputFields) > 0) && agent.Allowed && !slices.Contains(d.Tags, c.TagRemoteMCPRequired) && (!configuration.ManagedToolAllowed(d) || !configuration.WorkbenchToolAllowed(d)) {
				t.Errorf("published Agent missing shared action %s", d.Key())
			}
		}
		if d.Authority() != "" {
			for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
				if policy.Admit(d, c.Caller{RestrictAdmin: true}, origin).Allowed {
					t.Errorf("%s allowed without authority via %s", d.Key(), origin)
				}
			}
		}
	}
	accessreview.Check(t, "..", "catalog", got)
}

func accessProjection(d c.Definition) string {
	d = d.Normalized()
	has := func(tag string) bool { return slices.Contains(d.Tags, tag) }
	actor := c.Caller{RestrictAdmin: true, Grants: []string{d.Authority()}}
	decision := func(origin c.Origin) string {
		if !d.AllowsOrigin(origin) {
			return "-"
		}
		p := policy.Admit(d, actor, origin)
		if !p.Allowed {
			return "deny"
		}
		return string(p.Approval)
	}
	options := []string{}
	add := func(ok bool, label string) {
		if ok {
			options = append(options, label)
		}
	}
	add(d.AllowsAnonymous(), "anonymous")
	for _, tag := range []string{"internal-only", "system-only", "durable-system", c.TagPrivateContext, c.TagRemoteMCPRequired, c.TagSessionRequired, c.TagWorkbenchWrite, c.TagAssistantWrite, c.TagSeparatePrincipalApproval} {
		add(has(tag), tag)
	}
	add(d.Input.HasConfidentialFields(), "protected-input")
	add(d.Input.NeedsConfidentialInput(c.Input{}), "required-protected-input")
	add(d.Output.HasConfidentialFields(), "protected-output")
	add(d.TransientResult, "transient")
	add(d.RequiresWorkbenchForm(), "secure-form")
	add(!d.ReadOnly && !d.Idempotency.Required, "no-required-key")
	add(len(options) == 0, "-")
	yes := func(b bool) string {
		if b {
			return "Y"
		}
		return "-"
	}
	managed := configuration.ManagedToolAllowed(d)
	workbench := configuration.WorkbenchToolAllowed(d)
	assistant := managed
	mode := "write"
	if d.ReadOnly {
		mode = "read"
	}
	return strings.Join([]string{mode, string(d.AuthorizationMode()), d.Authority(), string(d.Risk), string(d.Approval),
		decision(c.OriginHumanUI), decision(c.OriginAgent), yes(registry.Discoverable(d, c.OriginHumanUI)), yes(registry.Discoverable(d, c.OriginAgent)),
		yes(managed), yes(workbench), yes(assistant), string(d.Layer), string(d.Normalized().Kind), strings.Join(options, ","), fieldBoundaries(d)}, "\t")
}

// Record paths, never values. A second protected field must remain visible to
// review even when the capability already has a protected field.
func fieldBoundaries(d c.Definition) string {
	paths := []string{}
	var visit func(string, *c.Schema, *c.Schema)
	visit = func(path string, s, model *c.Schema) {
		if s == nil {
			return
		}
		if s.BusinessData {
			paths = append(paths, path+"(business)")
		}
		if model == nil || s.Confidential {
			if s.UIOnly {
				path += "(UI)"
			}
			paths = append(paths, path)
			return
		}
		for key, field := range s.Properties {
			visit(path+"."+key, field, model.Properties[key])
		}
		visit(path+"[]", s.Items, model.Items)
		for i, alt := range s.AnyOf {
			visit(path+"|"+strconv.Itoa(i), alt, model.AnyOf[i])
		}
	}
	visit("in", d.Input, d.Input.ModelInput())
	visit("out", d.Output, d.Output.ModelInput())
	for side, fields := range map[string][]c.FieldAccess{"in": d.InputAccess, "out": d.OutputAccess} {
		for _, f := range fields {
			paths = append(paths, side+"."+f.Path+"="+f.Permission)
		}
	}
	for _, key := range d.SecureInputFields {
		paths = append(paths, "form."+key)
	}
	if len(paths) == 0 {
		return "-"
	}
	slices.Sort(paths)
	return strings.Join(paths, ",")
}

func TestAIAccessHiddenDifference(t *testing.T) {
	for _, e := range (app.CapabilityModules{Registration: Register(nil)}).Entries() {
		d := e.Definition
		if d.Name != "project.list" {
			continue
		}
		if !registry.Discoverable(d, c.OriginAgent) || !registry.Discoverable(d, c.OriginHumanUI) {
			t.Fatal("missing shared project query")
		}
		plain := accessProjection(d)
		input := *d.Input
		input.Properties = maps.Clone(d.Input.Properties)
		page := *input.Properties["page"]
		page.UIOnly = true
		input.Properties["page"] = &page
		d.Input = &input
		if accessProjection(d) == plain || !registry.Discoverable(d, c.OriginAgent) {
			t.Fatal("catalog parity masked a model-only field omission")
		}
		d = e.Definition
		d.Tags = append(slices.Clone(d.Tags), c.TagPrivateContext)
		if !d.AllowsOrigin(c.OriginAgent) || !d.AllowsOrigin(c.OriginHumanUI) || registry.Discoverable(d, c.OriginAgent) || accessProjection(d) == plain {
			t.Fatal("matching origins masked an Agent-only exclusion")
		}
		return
	}
	t.Fatal("project query missing")
}
