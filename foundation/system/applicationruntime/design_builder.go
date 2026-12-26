package applicationruntime

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

// designer has no gateway, repository or model. Only pre-authorized, fixed
// references are supplied. New declaration IDs are stable across retries.
type designer struct {
	bindings map[string]contracts.Definition
	entities map[string]contracts.Entity
}

var designID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,79}$`)
var designField = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,79}$`)

func designIssue(reason string) error {
	return contracts.Invalid("runtime_design_"+reason, "intent", "")
}

func (c designer) build(base ar.ApplicationV2, slug string, intent designIntent) (ar.ApplicationV2, []ar.DefinitionChange, error) {
	var empty ar.ApplicationV2
	switch intent.Operation {
	case "clarify", "needs_capability":
		if intent.Operation == "clarify" && slices.Contains([]string{"ambiguous_scope", "ambiguous_target"}, intent.Reason) ||
			intent.Operation == "needs_capability" && slices.Contains([]string{"missing_read", "missing_write", "missing_template", "unsupported_layout", "missing_workflow"}, intent.Reason) {
			return empty, nil, designIssue(intent.Reason)
		}
		return empty, nil, designIssue("intent")
	case "add_read_view", "add_form":
	default:
		return empty, nil, designIssue("intent")
	}
	if intent.Reason != "" || !designID.MatchString(intent.PageID) || len(intent.Fields) == 0 || !validLabel(intent.Label) {
		return empty, nil, designIssue("intent")
	}
	d, ok := c.bindings[intent.CapabilityRef]
	if !ok || d.Key() != intent.CapabilityRef || d.ReadOnly != (intent.Operation == "add_read_view") {
		return empty, nil, designIssue("reference")
	}
	creating := base.Protocol == nil
	var page ar.PageV3
	if creating {
		if !slugPattern.MatchString(slug) || !d.ReadOnly {
			return empty, nil, designIssue("intent")
		}
		page = ar.PageV3{SchemaVersion: "3.0", ID: intent.PageID, Route: "/apps/" + slug, Permission: d.Authority()}
	} else {
		pageIndex := slices.IndexFunc(base.Protocol.Pages, func(v ar.PageV3) bool { return v.ID == intent.PageID })
		if pageIndex < 0 {
			return empty, nil, designIssue("page")
		}
		page = ar.Canonical(base.Protocol.Pages[pageIndex])
		if page.Root.Layout == nil {
			return empty, nil, designIssue("unsupported_layout")
		}
	}
	id := "design" + contracts.Digest(contracts.Input{"intent": intent})[:16]
	labels := map[string]string{}
	title := "$app:" + id + ".title"
	messages := []ar.LocaleMessage{{Key: title, En: intent.Label.En, ZhCN: intent.Label.ZhCN}}
	for _, entry := range intent.Labels {
		if !slices.Contains(intent.Fields, entry.Field) || labels[entry.Field] != "" || !validLabel(entry.Label) {
			return empty, nil, designIssue("labels")
		}
		key := "$app:" + id + ".field." + entry.Field
		labels[entry.Field] = key
		messages = append(messages, ar.LocaleMessage{Key: key, En: entry.Label.En, ZhCN: entry.Label.ZhCN})
	}
	seen := map[string]bool{}
	for _, field := range intent.Fields {
		if seen[field] || !designField.MatchString(field) || field == "constructor" || field == "prototype" {
			return empty, nil, designIssue("field")
		}
		seen[field] = true
		if labels[field] == "" && !creating && d.ReadOnly {
			labels[field] = columnLabel(page.Root.Layout, intent.Provider, field)
		}
		if labels[field] == "" {
			return empty, nil, designIssue("labels")
		}
	}
	section := ar.LayoutSpec{ID: id + "Section", Kind: "stack", Props: ar.LayoutProps{Width: "full"}}
	var component ar.ComponentSpec
	var provider ar.Provider
	var err error
	if d.ReadOnly {
		provider, component, err = c.readView(base.Protocol, page, intent, d, id, title, labels)
		section.Data = []ar.DataSpec{{ID: id, Provider: provider.ID}}
	} else {
		component, err = c.form(intent, d, id, title, labels)
	}
	if err != nil {
		return empty, nil, err
	}
	if !creating {
		// This sibling must not make the original page require a new grant.
		// Runtime already treats underscore bindings as optional page data.
		visible := ar.Condition("in", ar.Literal(strconv.Quote(d.Authority())), ar.Path("context.permissions"))
		section.Visible = &visible
		if d.ReadOnly {
			section.Data[0].ID = "_" + id
			section.Data[0].EnabledWhen = &visible
			component.Data = "$_" + id
		}
	}
	section.Children = []ar.Node{{Type: "component", Component: &component}}
	newNode := ar.Node{Type: "layout", Layout: &section}
	page.LayoutVersion = ar.CurrentLayoutVersion
	if creating {
		page.Root, page.TitleKey = newNode, title
		// This identity exists only for in-memory validation. create allocates
		// the final app ID and binds the local keys before persisting a version.
		app := ar.ApplicationV2{SchemaVersion: "3.0", RuntimeCompatibility: "3.0", Source: runtimeHost, ID: "app_" + strings.Repeat("0", 32), Version: "0.1.0", PluginVersion: "1.0.0", ApplicationVersion: "0.1.0.1", Permission: d.Authority(), LabelKey: title, Route: page.Route, Messages: messages,
			Navigation: []ar.Navigation{{PageID: page.ID, LabelKey: title, Icon: "boxes"}}}
		app.Protocol = &ar.ApplicationV3{SchemaVersion: app.SchemaVersion, RuntimeCompatibility: app.RuntimeCompatibility, ID: app.ID, Source: app.Source, Version: app.Version, LabelKey: title, Permission: app.Permission, Route: app.Route, Pages: []ar.PageV3{page}, Providers: []ar.Provider{provider}, Navigation: app.Navigation}
		return ar.Canonical(app), nil, nil
	}
	if hasDesignID(page.Root.Layout, id) || slices.ContainsFunc(base.Messages, func(v ar.LocaleMessage) bool { return strings.HasPrefix(v.Key, base.ID+"_local:"+id+".") }) {
		return empty, nil, contracts.Problem("conflict")
	}
	// The old subtree is retained whole, including actions, data scope,
	// breakpoints and tabs. The new section has its own paging parameters.
	page.Root = ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: id + "Root", Kind: "stack", Props: ar.LayoutProps{Gap: "16px", Width: "full", Direction: "column"}, Children: []ar.Node{page.Root, newNode}}}
	var changes []ar.DefinitionChange
	add := func(section, key string, value any) error {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		changes = append(changes, ar.DefinitionChange{Section: section, ID: key, Operation: "upsert", Value: string(raw)})
		return nil
	}
	if d.ReadOnly {
		if slices.ContainsFunc(base.Protocol.Providers, func(v ar.Provider) bool { return v.ID == provider.ID }) {
			return empty, nil, contracts.Problem("conflict")
		}
		if err := add("providers", provider.ID, provider); err != nil {
			return empty, nil, err
		}
	}
	if err := add("pages", page.ID, page); err != nil {
		return empty, nil, err
	}
	for _, msg := range messages {
		if err := add("messages", msg.Key, msg); err != nil {
			return empty, nil, err
		}
	}
	candidate, err := ar.ApplyDefinitionChanges(base, changes)
	return candidate, changes, err
}

func validLabel(label designLabel) bool {
	for _, text := range []string{label.En, label.ZhCN} {
		if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "<>") || strings.Contains(text, "{{") || strings.Contains(text, "$t(") {
			return false
		}
	}
	return true
}

func walkDesignLayout(l *ar.LayoutSpec, visit func(*ar.LayoutSpec, *ar.ComponentSpec)) {
	if l == nil {
		return
	}
	visit(l, nil)
	for _, child := range l.Children {
		if child.Layout != nil {
			walkDesignLayout(child.Layout, visit)
		}
		if comp := child.Component; comp != nil {
			visit(l, comp)
			walkDesignLayout(comp.Content, visit)
		}
	}
}
func hasDesignID(l *ar.LayoutSpec, id string) bool {
	found := false
	walkDesignLayout(l, func(layout *ar.LayoutSpec, comp *ar.ComponentSpec) {
		if layout.ID == id+"Section" || layout.ID == id+"Root" || comp != nil && comp.ID == id || slices.ContainsFunc(layout.Data, func(data ar.DataSpec) bool { return data.ID == id || data.ID == "_"+id }) {
			found = true
		}
	})
	return found
}

// Reuse only an unambiguous translated label from the same provider and
// column, never the label of an unrelated same-named field.
func columnLabel(l *ar.LayoutSpec, provider, field string) string {
	sources := map[string]string{}
	walkDesignLayout(l, func(layout *ar.LayoutSpec, component *ar.ComponentSpec) {
		if component != nil {
			return
		}
		for _, data := range layout.Data {
			key := "$" + data.ID
			if prior, ok := sources[key]; ok && prior != data.Provider {
				sources[key] = ""
			} else {
				sources[key] = data.Provider
			}
		}
	})
	keys := map[string]bool{}
	walkDesignLayout(l, func(_ *ar.LayoutSpec, comp *ar.ComponentSpec) {
		if comp == nil || comp.Kind != "table-panel" || sources[comp.Data] != provider {
			return
		}
		columns, _ := comp.Props["columns"].([]any)
		for _, value := range columns {
			column, _ := value.(map[string]any)
			if label, _ := column["labelKey"].(string); column["name"] == field && label != "" {
				keys[label] = true
			}
		}
	})
	if len(keys) == 1 {
		for key := range keys {
			return key
		}
	}
	return ""
}
