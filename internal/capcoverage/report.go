// Package capcoverage compares deployed action slots and observed channels with
// independent, versioned review fixtures. It never makes a grant decision.
package capcoverage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

type Action struct {
	Ref          string       `json:"ref"`
	Installation string       `json:"installation,omitempty"`
	Application  string       `json:"application,omitempty"`
	Entities     []string     `json:"entities"`
	Selected     []string     `json:"selectedSources"`
	Expected     *Expectation `json:"expected,omitempty"`
	Contract     string       `json:"contract"`
	Tool         string       `json:"tool"`
	Authority    string       `json:"authority"`
	ReadOnly     bool         `json:"readOnly"`
	Risk         string       `json:"risk"`
	Approval     string       `json:"approval"`
	Sources      []string     `json:"eligibleSources"`
	Restrictions []string     `json:"restrictions,omitempty"`
}

type Slot struct {
	Application string `json:"application"`
	ar.CapabilitySlot
	Reason string `json:"reason,omitempty"`
}

type WebCall struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Symbol  string `json:"symbol"`
	Path    string `json:"path"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type FrontendPlugin struct {
	ID         string   `json:"id"`
	Namespaces []string `json:"namespaces"`
}

type Finding struct {
	Where  string `json:"where"`
	Ref    string `json:"ref,omitempty"`
	Reason string `json:"reason"`
}

type Report struct {
	SchemaVersion int               `json:"schemaVersion"`
	Stage         string            `json:"stage"`
	Build         string            `json:"build"`
	Catalog       string            `json:"catalog"`
	Fixture       string            `json:"fixture"`
	Actions       []Action          `json:"actions"`
	Slots         []Slot            `json:"slots"`
	Mapped        int               `json:"mapped"`
	Web           []WebCall         `json:"web"`
	Frontend      []FrontendPlugin  `json:"frontend"`
	EntityNotes   map[string]string `json:"entityNotes,omitempty"`
	Findings      []Finding         `json:"findings"`
}

func Digest(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// CatalogDigest includes eligibility and search metadata that is intentionally
// absent from the public contract JSON. Only this digest goes into evidence.
// A vocabulary change must not allow trials from different builds to be paired.
func CatalogDigest(defs []contracts.Definition) (string, error) {
	type entry struct {
		Definition contracts.Definition
		Search     contracts.Discovery
		Choice     contracts.ChoiceProjection
		Workflow   string
	}
	all := make([]entry, 0, len(defs))
	for _, d := range contracts.SortedDefinitions(defs) {
		all = append(all, entry{d, d.Discovery, d.Choice, d.WorkflowHash})
	}
	return Digest(all)
}

// AnalyzeSlots runs on complete deployment definitions and on in-memory design
// candidates. The caller also runs Runtime assembly for mappings and schemas.
func AnalyzeSlots(app ar.ApplicationV3, definitions map[string]contracts.Definition) ([]Slot, error) {
	slots, err := ar.ProtocolCapabilitySlots(app)
	if err != nil {
		return nil, err
	}
	out := make([]Slot, 0, len(slots))
	for _, s := range slots {
		slot := Slot{Application: app.ID + "@" + app.Version, CapabilitySlot: s}
		d, ok := definitions[s.Ref.Name+"@"+s.Ref.Version]
		switch {
		case s.Ref.Name == "" || s.Ref.Version == "":
			slot.Reason = "unpinned"
		case !ok:
			slot.Reason = "unregistered"
		case !registry.Discoverable(d, contracts.OriginHumanUI):
			slot.Reason = "wrong_origin"
		case s.NeedsRead && !d.ReadOnly:
			slot.Reason = "write_as_read"
		}
		out = append(out, slot)
	}
	return out, nil
}

func (r *Report) Fail(where, ref, reason string) {
	r.Findings = append(r.Findings, Finding{Where: where, Ref: ref, Reason: reason})
}

func (r *Report) Analyze(defs []contracts.Definition, apps []ar.ApplicationV2) error {
	r.SchemaVersion = 1
	r.Stage = "static"
	r.Fixture = FixtureVersion
	r.Findings = []Finding{}
	byKey := map[string]contracts.Definition{}
	tools := map[string]string{}
	for _, d := range contracts.SortedDefinitions(defs) {
		if _, ok := byKey[d.Key()]; ok {
			r.Fail("registry", d.Key(), "duplicate_ref")
		}
		byKey[d.Key()] = d
		if name := tools[d.ToolName()]; name != "" && name != d.Name {
			r.Fail("registry", d.Key(), "tool_name_collision")
		}
		tools[d.ToolName()] = d.Name
		if err := d.Validate(); err != nil {
			r.Fail("registry", d.Key(), "invalid_definition")
		}
		contract, err := Digest(struct {
			Definition contracts.Definition
			Model      *contracts.Schema
			Choice     contracts.ChoiceProjection
		}{d, d.Input.ModelInput(), d.Choice})
		if err != nil {
			return err
		}
		a := Action{
			Ref: d.Key(), Tool: d.ToolName(), Authority: d.Authority(), ReadOnly: d.ReadOnly,
			Installation: d.Installation, Application: d.Application, Entities: d.EntityNames(),
			Risk: string(d.Risk), Approval: string(d.Approval), Contract: contract, Sources: []string{},
		}
		for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent} {
			if registry.Discoverable(d, origin) {
				a.Sources = append(a.Sources, string(origin))
			}
		}
		for _, tag := range d.Tags {
			if strings.HasPrefix(tag, "parent:") || slices.Contains([]string{"internal-only", "system-only", "durable-system", contracts.TagSessionRequired, contracts.ExplicitGrantTag, "platform-operator"}, tag) {
				a.Restrictions = append(a.Restrictions, tag)
			}
		}
		if d.Input.HasConfidentialFields() {
			a.Restrictions = append(a.Restrictions, "protected_input")
		}
		if d.Output.HasConfidentialFields() {
			a.Restrictions = append(a.Restrictions, "protected_output")
		}
		if len(d.SecureInputFields) > 0 {
			a.Restrictions = append(a.Restrictions, "secure_form")
		}
		if d.Input.ModelInput().HasConfidentialFields() {
			r.Fail("model", d.Key(), "unmasked_input")
		}
		r.Actions = append(r.Actions, a)
	}
	for _, app := range apps {
		if app.Protocol == nil {
			r.Fail(app.ID+"@"+app.Version, "", "missing_protocol")
			continue
		}
		slots, err := AnalyzeSlots(*app.Protocol, byKey)
		if err != nil {
			return err
		}
		for _, slot := range slots {
			if slot.Reason != "" {
				r.Fail(slot.Application+"/"+slot.Page+"/"+slot.Component+slot.Path, slot.Ref.Name+"@"+slot.Ref.Version, slot.Reason)
			} else {
				r.Mapped++
			}
		}
		r.Slots = append(r.Slots, slots...)
	}
	var err error
	r.Catalog, err = CatalogDigest(defs)
	if err != nil {
		return err
	}
	r.Build, err = Digest([]any{r.Catalog, r.Actions, apps})
	return err
}

// CheckRegistry distinguishes a resolvable pin from a version selected by
// source before tenant, resource, session or identity restrictions are applied.
func (r *Report) CheckRegistry(reg *registry.Registry, shared func(string) (string, bool), projections map[string]string) {
	r.EntityNotes = map[string]string{}
	for _, name := range reg.UndeclaredEntities() {
		if reason, ok := shared(name); ok {
			r.EntityNotes[name] = reason
		} else {
			r.Fail("entity", name, "undeclared_entity")
		}
	}
	caller := contracts.Caller{}
	for _, action := range r.Actions {
		caller.Grants = append(caller.Grants, action.Authority)
	}
	selected := map[string][]string{}
	for _, d := range reg.Discover(caller) {
		selected[d.Key()] = append(selected[d.Key()], string(contracts.OriginHumanUI))
	}
	for _, d := range reg.DiscoverAutomated(caller) {
		selected[d.Key()] = append(selected[d.Key()], string(contracts.OriginAgent))
	}
	for i := range r.Actions {
		action := &r.Actions[i]
		action.Selected = append([]string{}, selected[action.Ref]...)
		if len(action.Entities) > 0 {
			continue
		}
		if reason := projections[action.Ref]; reason != "" && action.ReadOnly {
			r.EntityNotes[action.Ref] = reason
		} else {
			r.Fail("entity", action.Ref, "missing_entity")
		}
	}
}

func (r *Report) CheckWeb(reg *registry.Registry, calls []WebCall) {
	for i, call := range calls {
		if call.Reason != "" && call.Reason != "unresolved" {
			continue
		}
		switch d, ok := reg.Resolve(call.Name, call.Version); {
		case call.Reason == "unresolved": // Never infer read-only from a wrapper name.
		case !ok:
			call.Reason = "unregistered"
		case !registry.Discoverable(d.Definition, contracts.OriginHumanUI):
			call.Reason = "wrong_origin"
		case call.Symbol == "runtimeRead" && !d.Definition.ReadOnly:
			call.Reason = "write_as_read"
		default:
			calls[i].Version = d.Definition.Version
			continue
		}
		calls[i].Reason = call.Reason
		r.Fail(fmt.Sprintf("%s:%d/%s", call.File, call.Line, call.Symbol), call.Name+"@"+call.Version, call.Reason)
	}
	r.Web = calls
}

// Difference includes both sides of the comparison, including unexpected
// versions that have no expected row.
func Difference(expected, observed map[string]bool) (missing, unexpected []string) {
	for _, ref := range slices.Sorted(maps.Keys(expected)) {
		if !observed[ref] {
			missing = append(missing, ref)
		}
	}
	for _, ref := range slices.Sorted(maps.Keys(observed)) {
		if !expected[ref] {
			unexpected = append(unexpected, ref)
		}
	}
	return
}
