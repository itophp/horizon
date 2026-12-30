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
		if issue := accessDifference(d); issue != "" {
			t.Errorf("%s: %s", d.Key(), issue)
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

// This invariant is independent of the TSV. Updating a review must never
// bless a hidden tool, a disappearing field or an approval difference.
func accessDifference(d c.Definition) string {
	protocol := accessreview.InteractionOrigin(d.Key())
	remote := d.Key() == "mcp.invocation.get@1.0.0" || d.Key() == "mcp.invocation.list@1.0.0"
	if d.IsInteractionProtocol() != (protocol != "") || slices.Contains(d.Tags, c.TagInteractionProtocol) != (protocol != "") ||
		slices.Contains(d.Tags, c.TagRemoteMCPRequired) != remote {
		return "unexpected interaction or credential boundary"
	}
	ui, agent := registry.Discoverable(d, c.OriginHumanUI), registry.Discoverable(d, c.OriginAgent)
	managed, workbench := configuration.ManagedToolAllowed(d), configuration.WorkbenchToolAllowed(d)
	if remote || protocol != "" {
		source := protocol
		if remote {
			source = c.OriginAgent
		}
		if !slices.Equal(d.AllowedOrigins, []c.Origin{source}) || ui != (source == c.OriginHumanUI) || agent != (source == c.OriginAgent) ||
			managed != (protocol == c.OriginAgent) || workbench != managed {
			return "changed protocol caller or tool surface"
		}
		return ""
	}
	private := slices.Contains(d.Tags, "internal-only") || slices.Contains(d.Tags, "system-only") || slices.Contains(d.Tags, "durable-system")
	if slices.Contains(d.AllowedOrigins, c.OriginHumanUI) != slices.Contains(d.AllowedOrigins, c.OriginAgent) ||
		d.AllowsOrigin(c.OriginHumanUI) != d.AllowsOrigin(c.OriginAgent) {
		return "different business invocation origins"
	}
	direct := !private && d.AllowsOrigin(c.OriginHumanUI)
	if ui != direct || agent != direct || (direct && slices.Contains(d.Tags, c.TagPrivateContext)) {
		return "business discovery differs from direct invocation"
	}
	callable := direct && d.Approval != c.ApprovalForbidden
	if managed != callable || workbench != callable {
		return "published tool eligibility differs from business access"
	}
	if !callable {
		return ""
	}
	caller := c.Caller{Grants: []string{d.Authority()}, RestrictAdmin: true}
	want := c.ApprovalAuto
	if d.Approval == c.ApprovalFourEyes || d.Risk == c.RiskCritical {
		want = c.ApprovalFourEyes
	}
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		if p := policy.Admit(d, caller, origin); !p.Allowed || p.Approval != want {
			return "wrong business decision for " + string(origin)
		}
	}
	if (d.Input.NeedsConfidentialInput(c.Input{}) || d.Output.HasConfidentialFields()) != d.RequiresSecureExchange() {
		return "wrong credential exchange"
	}
	if field := lostBusinessField("in", d.Input, d.Input.ModelInput()); field != "" {
		return "invalid model projection at " + field
	}
	return ""
}

// Check a single field independently of its children. One credential in a
// nested object must not hide the entire object or any business siblings.
func lostBusinessField(path string, schema, model *c.Schema) string {
	if schema == nil {
		return ""
	}
	if model == nil || len(schema.AnyOf) != len(model.AnyOf) {
		return path
	}
	for key, field := range schema.Properties {
		leaf := &c.Schema{Type: field.Type, Confidential: field.Confidential, BusinessData: field.BusinessData}
		secret := c.Object(map[string]*c.Schema{key: leaf}).HasConfidentialFields()
		visible := model.Properties[key]
		if secret != (visible == nil) || slices.Contains(model.Required, key) != (!secret && slices.Contains(schema.Required, key)) {
			return path + "." + key
		}
		if !secret {
			if issue := lostBusinessField(path+"."+key, field, visible); issue != "" {
				return issue
			}
		}
	}
	for i, alternative := range schema.AnyOf {
		if issue := lostBusinessField(path+"|"+strconv.Itoa(i), alternative, model.AnyOf[i]); issue != "" {
			return issue
		}
	}
	return lostBusinessField(path+"[]", schema.Items, model.Items)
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
	add(d.IsInteractionProtocol(), "interaction-protocol")
	add(d.RequiresSecureExchange(), "secure-exchange")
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
		if accessProjection(d) == plain || !registry.Discoverable(d, c.OriginAgent) || accessDifference(d) == "" {
			t.Fatal("catalog parity masked a model-only field omission")
		}
		d = e.Definition
		d.Tags = append(slices.Clone(d.Tags), c.TagPrivateContext)
		if !registry.Discoverable(d, c.OriginAgent) || !registry.Discoverable(d, c.OriginHumanUI) || accessProjection(d) == plain || accessDifference(d) == "" {
			t.Fatal("matching origins masked an Agent-only exclusion")
		}
		for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
			d = e.Definition.Normalized()
			d.AllowedOrigins = []c.Origin{origin}
			if len(d.Problems()) == 0 || accessDifference(d) == "" {
				t.Fatalf("business action restricted to %s", origin)
			}
		}
		for _, tag := range []string{c.TagInteractionProtocol, c.TagRemoteMCPRequired} {
			d = e.Definition
			d.Tags = append(slices.Clone(d.Tags), tag)
			if accessDifference(d) == "" {
				t.Fatalf("business action disguised as %s", tag)
			}
		}
		return
	}
	t.Fatal("project query missing")
}
