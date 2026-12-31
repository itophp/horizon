package digitalemployees

import (
	"bytes"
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

func eligible(d contracts.Definition) bool {
	// A post has no browser session. Apply the same publishable catalog as
	// the workbench, excluding only operations that require its live session.
	return configuration.WorkbenchToolAllowed(d) && !d.RequiresSecureExchange() && !slices.Contains(d.Tags, contracts.TagSessionRequired)
}

// An all-tools profile can offer the current authorized catalog during setup.
// Saving and executing always resolve the exact versions allowed by the post.
func (m *Module) actions(ctx context.Context, q *dbgen.Queries, tenant string, refs, allowed []string) ([]contracts.Definition, error) {
	profiles, err := agentProfiles(ctx, q, tenant, refs)
	if err != nil {
		return nil, err
	}
	names := []string{}
	all := false
	for _, ref := range refs {
		a, ok := profiles[ref]
		if !ok || !postAgent(a) {
			return nil, contracts.Problem("forbidden")
		}
		names = append(names, a.Tools...)
		all = all || a.AllTools
	}
	gw := m.gw.Load()
	if gw == nil {
		return nil, contracts.Problem("unavailable")
	}
	var ds []contracts.Definition
	if all && allowed == nil {
		ds, _, err = gw.AgentVersions(ctx)
	} else {
		if all {
			names = slices.Clone(allowed)
		}
		slices.Sort(names)
		ds, err = gw.AgentDefinitionsFor(ctx, slices.Compact(names))
	}
	if err != nil {
		return nil, err
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	// An interactive grant may authorize this request without authorizing
	// future executions. Do not offer such an action as a delegated tool.
	can, err := p.PermanentAccess()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ds, func(d contracts.Definition) bool {
		return !eligible(d) || d.Authority() != "" && !can(d.Authority())
	}), nil
}

func eventsFor(gw *gateway.Gateway, d contracts.Definition) []string {
	if d.ReadOnly && d.ObjectKey != "" {
		return gw.SourceEvents(d)
	}
	return []string{}
}

func (m *Module) sourceList(ctx context.Context, tenant string, f postQuery) (map[string]any, error) {
	ds, err := m.actions(ctx, dbgen.New(m.Pool), tenant, f.Agents, nil)
	if err != nil {
		return nil, err
	}
	keyword := strings.ToLower(strings.TrimSpace(f.Keyword))
	if keyword != "" {
		ds = slices.DeleteFunc(ds, func(d contracts.Definition) bool {
			return !strings.Contains(strings.ToLower(d.Key()+" "+d.Title+" "+strings.Join(eventsFor(m.gw.Load(), d), " ")), keyword)
		})
	}
	total := len(ds)
	if f.PageSize > 0 {
		offset := min(int((f.Page-1)*f.PageSize), total)
		ds = ds[offset:min(offset+int(f.PageSize), total)]
	}
	items := make([]map[string]any, 0, len(ds))
	for _, d := range ds {
		input, err := json.Marshal(d.Input)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"ref": d.Key(), "title": d.Title, "readOnly": d.ReadOnly, "events": eventsFor(m.gw.Load(), d), "input": string(input)})
	}
	return map[string]any{"items": items, "total": total}, nil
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
	ds, err := m.actions(ctx, q, tenant, c.Agents, c.Allow)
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
	if configuring && len(c.Events) != 0 {
		events := eventsFor(m.gw.Load(), src)
		for _, event := range c.Events {
			if !slices.Contains(events, event) {
				return none, contracts.Invalid("enum", "events", "")
			}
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

// d is the exact read resolved by checkRunSource for this principal and
// post. Gateway independently enforces live authorization on every invocation.
func lookup(ctx context.Context, gw *gateway.Gateway, d contracts.Definition, c PostConfig, object, ref string, depth int) (any, contracts.Input, error) {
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
	data, err := normalizeObservation(r.Data)
	if err != nil {
		return nil, nil, err
	}
	return data, in, nil
}

// Gateway outputs can be typed structs, slices or scalar values. Preserve
// their JSON shape and numeric precision, including IDs larger than 2^53.
func normalizeObservation(output any) (any, error) {
	raw, err := json.Marshal(output)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var data any
	if err := decoder.Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}
