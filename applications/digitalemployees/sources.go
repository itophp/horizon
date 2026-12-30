package digitalemployees

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"horizon/foundation/ai/configuration"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func postPrincipal(ctx context.Context, name string) (*identity.Principal, error) {
	meta, ok := gateway.CurrentInvocation(ctx)
	if name == prefix+"task.complete" {
		p, err := identity.Current(ctx)
		if err != nil || !ok || meta.Capability != name || meta.Origin != contracts.OriginCapability || meta.ParentCapability != prefix+"draft.review@"+version || meta.ModelContext || !p.Can(prefix+"draft.review") || !p.Can(name) {
			return nil, contracts.Problem("forbidden")
		}
		return p, nil
	}
	if !ok || !meta.ModelContext {
		return trialPrincipal(ctx, name)
	}
	if meta.Capability != name || (meta.Origin != contracts.OriginAgent && meta.Origin != contracts.OriginApproval) {
		return nil, contracts.Problem("forbidden")
	}
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID == 0 || p.MachineCredentialID() != "" || !p.Can(name) || !p.Can("assistant:use") {
		return nil, contracts.Problem("forbidden")
	}
	switch name {
	case prefix + "agent.list", prefix + "source.list":
		return p, nil
	case prefix + "post.create":
		if p.Can(prefix+"post.save") && p.Can(prefix+"agent.list") && p.Can(prefix+"source.list") {
			return p, nil
		}
	}
	return nil, contracts.Problem("forbidden")
}

func eligible(d contracts.Definition) bool {
	return !strings.HasPrefix(d.Name, prefix) && configuration.WorkbenchToolAllowed(d) && !d.RequiresWorkbenchForm() && !slices.Contains(d.Tags, contracts.TagSessionRequired)
}

// The roster is untrusted, including when supplied by a model. Only pinned
// tools from real tenant profiles can be selected, never the entire registry.
func (m *Module) actions(ctx context.Context, q *dbgen.Queries, tenant string, refs []string) ([]contracts.Definition, error) {
	profiles, err := agentProfiles(ctx, q, tenant, refs)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, ref := range refs {
		a, ok := profiles[ref]
		if !ok || !postAgent(a) {
			return nil, contracts.Problem("forbidden")
		}
		names = append(names, a.Tools...)
	}
	slices.Sort(names)
	gw := m.gw.Load()
	if gw == nil {
		return nil, contracts.Problem("unavailable")
	}
	ds, err := gw.AgentDefinitionsFor(ctx, slices.Compact(names))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ds, func(d contracts.Definition) bool { return !eligible(d) }), nil
}

func eventsFor(gw *gateway.Gateway, d contracts.Definition) []string {
	if id := d.Input.Properties["id"]; d.ReadOnly && id != nil && (id.Type == "integer" || id.Type == "string") {
		return gw.SourceEvents(d)
	}
	return []string{}
}

func (m *Module) sourceList(ctx context.Context, tenant string, agents []string) (map[string]any, error) {
	ds, err := m.actions(ctx, dbgen.New(m.Pool), tenant, agents)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(ds))
	for _, d := range ds {
		input, err := json.Marshal(d.Input)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"ref": d.Key(), "title": d.Title, "readOnly": d.ReadOnly, "events": eventsFor(m.gw.Load(), d), "input": string(input)})
	}
	return map[string]any{"items": items}, nil
}

func (c PostConfig) permits(ref string) bool {
	return slices.Contains(c.Allow, ref) && !slices.Contains(c.Deny, ref)
}

// A fixed parameter cannot be omitted or replaced by a model. Event lookup
// binds the same object id for subsequent reads of the selected source.
func (c PostConfig) permitsInput(d contracts.Definition, in contracts.Input) bool {
	if !c.permits(d.Key()) {
		return false
	}
	fixed := c.Constraints[d.Key()]
	if d.Key() == c.Source {
		fixed = c.Parameters
	}
	for k, v := range fixed {
		got, ok := in[k]
		if !ok || contracts.Digest(contracts.Input{"v": got}) != contracts.Digest(contracts.Input{"v": v}) {
			return false
		}
	}
	return true
}

func (m *Module) checkSources(ctx context.Context, q *dbgen.Queries, tenant string, c PostConfig, configuring bool) (contracts.Definition, error) {
	var none contracts.Definition
	if !c.permits(c.Source) {
		return none, contracts.Invalid("enum", "source", "")
	}
	ds, err := m.actions(ctx, q, tenant, c.Agents)
	if err != nil {
		return none, err
	}
	byRef := map[string]contracts.Definition{}
	for _, d := range ds {
		byRef[d.Key()] = d
	}
	src, ok := byRef[c.Source]
	if !ok || !src.ReadOnly {
		return none, contracts.Problem("forbidden")
	}
	for _, ref := range c.Allow {
		if _, ok := byRef[ref]; !ok && configuring && c.permits(ref) {
			return none, contracts.Problem("forbidden")
		}
	}
	for ref, params := range c.Constraints {
		if !c.permits(ref) || ref == c.Source {
			return none, contracts.Invalid("enum", "constraints", "")
		}
		if _, ok := byRef[ref]; !ok && !configuring {
			continue
		}
		for k, v := range params {
			s := byRef[ref].Input.Properties[k]
			if s == nil || s.ValidateValue(v) != nil {
				return none, contracts.Invalid("format", "constraints", k)
			}
		}
	}
	events := eventsFor(m.gw.Load(), src)
	for _, event := range c.Events {
		if !slices.Contains(events, event) {
			return none, contracts.Invalid("enum", "events", "")
		}
	}
	// For an event-only lookup the object id is supplied by the outbox.
	input := src.Input
	if len(c.Events) > 0 && !slices.Contains(c.Triggers, "manual") && !slices.Contains(c.Triggers, "interval") {
		schema := *input
		schema.Required = slices.DeleteFunc(slices.Clone(input.Required), func(s string) bool { return s == "id" })
		input = &schema
	}
	if err := input.Validate(c.Parameters); err != nil {
		return none, err
	}
	return src, nil
}

func lookupInput(c PostConfig, d contracts.Definition, object string) (contracts.Input, error) {
	in := maps.Clone(c.Parameters)
	if in == nil {
		in = map[string]any{}
	}
	if object != "" {
		prop := d.Input.Properties["id"]
		if prop == nil {
			return nil, contracts.Problem("conflict")
		}
		var id any = object
		if prop.Type == "integer" {
			n, err := strconv.ParseInt(object, 10, 64)
			if err != nil {
				return nil, contracts.Invalid("format", "id", "")
			}
			id = n
		}
		in["id"] = id
		if !c.permitsInput(d, in) {
			return nil, contracts.Problem("forbidden")
		}
	}
	return in, d.Input.Validate(in)
}

func lookup(ctx context.Context, gw *gateway.Gateway, c PostConfig, object, ref string, depth int) (map[string]any, contracts.Input, error) {
	defs, err := gw.AgentDefinitionsFor(ctx, []string{c.Source})
	if err != nil {
		return nil, nil, err
	}
	if len(defs) != 1 || !defs[0].ReadOnly || !eligible(defs[0]) || !c.permits(c.Source) {
		return nil, nil, contracts.Problem("forbidden")
	}
	d := defs[0]
	in, err := lookupInput(c, d, object)
	if err != nil {
		return nil, nil, err
	}
	r, err := gw.Invoke(ctx, gateway.Request{Name: d.Name, Version: d.Version, Input: in, Origin: contracts.OriginAgent, CorrelationID: ref, CausationID: ref, TriggerDepth: depth})
	if err != nil {
		return nil, nil, err
	}
	if r.Status != contracts.StatusSucceeded {
		return nil, nil, r.Problem()
	}
	raw, err := json.Marshal(r.Data)
	if err != nil {
		return nil, nil, err
	}
	var data map[string]any
	if err = json.Unmarshal(raw, &data); err != nil {
		return nil, nil, err
	}
	return data, in, nil
}
