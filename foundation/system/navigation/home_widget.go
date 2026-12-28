package navigation

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// HomeWidget is the complete public card descriptor. Capability references,
// parameters and field mappings remain in trusted plugin code.
type HomeWidget struct {
	Key             string           `json:"key"`
	Version         string           `json:"version"`
	ApplicationID   string           `json:"applicationId"`
	Title           ar.LocaleMessage `json:"title"`
	Renderer        string           `json:"renderer"`
	RendererVersion string           `json:"rendererVersion"`
	Sizes           []string         `json:"sizes"`
	DefaultSize     string           `json:"defaultSize"`
	Order           int              `json:"order"`
	MenuKey         string           `json:"menuKey"`
}

func homeWidgetSchema() *contracts.Schema {
	t := contracts.Text()
	return contracts.Object(map[string]*contracts.Schema{
		"key": t, "version": t, "applicationId": t,
		"title":    contracts.Object(map[string]*contracts.Schema{"key": t, "en": t, "zhCN": t}, "key", "en", "zhCN"),
		"renderer": contracts.Enum("count", "list"), "rendererVersion": contracts.Enum("1.0"),
		"sizes": {Type: "array", Items: contracts.Enum("half", "full")}, "defaultSize": contracts.Enum("half", "full"),
		"order": {Type: "integer"}, "menuKey": t,
	}, "key", "version", "applicationId", "title", "renderer", "rendererVersion", "sizes", "defaultSize", "order", "menuKey")
}

// WidgetContribution binds one published Provider to a typed summary. Only the
// named scalar fields are copied out of its already authorized Gateway result.
type WidgetContribution struct {
	HomeWidget
	Provider                              string
	Capability                            ar.CapabilityRef
	Input                                 contracts.Input
	Field                                 string
	TitleField, StatusField, DueDateField string
}

type WidgetContributor interface {
	HomeWidgets() []WidgetContribution
}

// HomeSource is the visibility index for a single enabled application version.
type HomeSource struct {
	Source    string
	Providers map[string]ar.CapabilityRef
	Menus     map[string]bool
}
type homeSources func(context.Context, *identity.Principal, dbgen.DBTX) (map[string]HomeSource, error)

type registeredWidget struct {
	WidgetContribution
	source string
}

func (m *Module) AttachWidgets(plugins *plugin.Manager, apps []ar.ApplicationV2, definitions map[string]contracts.Definition, sources homeSources) error {
	widgets := map[string]registeredWidget{}
	for _, p := range plugins.Plugins() {
		contributor, ok := p.(WidgetContributor)
		if !ok {
			continue
		}
		manifest := p.Manifest()
		owner := cmp.Or(manifest.Installation, manifest.ID)
		for _, c := range contributor.HomeWidgets() {
			if _, exists := widgets[c.Key]; exists {
				return fmt.Errorf("duplicate home widget %q", c.Key)
			}
			idx := slices.IndexFunc(apps, func(a ar.ApplicationV2) bool {
				return a.ID == c.ApplicationID && a.Source == owner && a.Protocol != nil
			})
			if idx < 0 {
				return fmt.Errorf("plugin %s: home widget %q has no owned application", owner, c.Key)
			}
			if err := c.validate(apps[idx], definitions[c.Capability.Name+"@"+c.Capability.Version]); err != nil {
				return fmt.Errorf("plugin %s: home widget %q: %w", owner, c.Key, err)
			}
			widgets[c.Key] = registeredWidget{c, owner}
		}
	}
	m.widgets, m.homeSources = widgets, sources
	return nil
}

func (c WidgetContribution) validate(app ar.ApplicationV2, d contracts.Definition) error {
	w := c.HomeWidget
	if !menuKeyPattern.MatchString(w.Key) || w.Version == "" || w.Title.Key == "" || w.Title.ZhCN == "" || w.Title.En == "" ||
		w.RendererVersion != "1.0" || !slices.Contains(w.Sizes, w.DefaultSize) || slices.ContainsFunc(w.Sizes, func(size string) bool { return size != "half" && size != "full" }) {
		return fmt.Errorf("invalid metadata or dimensions")
	}
	if w.MenuKey != "" && !slices.ContainsFunc(app.Protocol.Navigation, func(n ar.Navigation) bool { return w.MenuKey == app.ID+"/"+n.PageID }) {
		return fmt.Errorf("invalid menu reference %q", w.MenuKey)
	}
	if !d.ReadOnly || !d.AllowsOrigin(contracts.OriginCapability) || d.Application != app.ID ||
		!slices.ContainsFunc(app.Protocol.Providers, func(p ar.Provider) bool {
			return p.ID == c.Provider && p.Capability == c.Capability && p.Permission == d.Authority() && p.ResultPath == "" && len(p.Select) == 0
		}) {
		return fmt.Errorf("expected an owned read-only provider %q at %s@%s", c.Provider, c.Capability.Name, c.Capability.Version)
	}
	if err := d.Input.Validate(c.Input); err != nil {
		return fmt.Errorf("invalid provider input: %w", err)
	}
	if d.Output == nil || d.Output.Confidential {
		return fmt.Errorf("expected a public output schema for the summary")
	}
	// Only expose independently public fields, including children of list items.
	field := d.Output.ModelInput().Properties[c.Field]
	if field != nil {
		switch w.Renderer {
		case "count":
			if field.Type == "integer" {
				return nil
			}
		case "list":
			if field.Type == "array" && field.Items != nil && !field.Items.Confidential && c.TitleField != "" {
				for _, name := range []string{c.TitleField, c.StatusField, c.DueDateField} {
					if name != "" {
						if value := field.Items.Properties[name]; value == nil || value.Type != "string" {
							return fmt.Errorf("invalid list field %q", name)
						}
					}
				}
				return nil
			}
		}
	}
	return fmt.Errorf("incompatible renderer %q and provider field %q", w.Renderer, c.Field)
}

func (m *Module) visibleWidgets(ctx context.Context, p *identity.Principal, db dbgen.DBTX) ([]HomeWidget, error) {
	result := []HomeWidget{}
	if len(m.widgets) == 0 {
		return result, nil
	}
	sources, err := m.homeSources(ctx, p, db)
	if err != nil {
		return nil, err
	}
	for _, c := range m.widgets {
		source, ok := sources[c.ApplicationID]
		if !ok || source.Source != c.source || source.Providers[c.Provider] != c.Capability {
			continue
		}
		item := c.HomeWidget
		if !source.Menus[item.MenuKey] {
			item.MenuKey = ""
		}
		result = append(result, item)
	}
	slices.SortFunc(result, func(a, b HomeWidget) int { return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.Key, b.Key)) })
	return result, nil
}
