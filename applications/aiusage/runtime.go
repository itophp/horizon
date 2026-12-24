package aiusage

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin"
)

const (
	appID             = "ai-usage"
	pageID            = "ai-usage.home"
	route             = "/ai/usage"
	title             = "ai:usage.title"
	summaryPermission = "ai.usage.summary"
	inputData         = "_usageInput"
	inputPath         = "data." + inputData + "."
)

func runtimeApplication(manifest plugin.Manifest) ar.ApplicationV2 {
	head := component("usage-heading", "page-heading", "", map[string]any{"titleKey": title})
	filters := component("usage-filters", "ai-usage-filters", "", nil,
		ar.EventBinding{Event: "change", Action: "setData", Target: inputData},
		ar.EventBinding{Event: "export", Action: "invoke", Target: "ai.usage.export@1.0.0"})
	reset := []string{"bucketFrom", "bucketTo", "runRef", "runPage", "requestCursors", "requestSort"}
	requests := provider("requests", "list", "id", ar.Const("limit", "30"), input("sort", "sort"), input("cursor", "cursor"))
	if manifest.Version != "1.0.1" {
		reset = append(reset, "unverifiedOnly")
		requests.Input = append(requests.Input, input("unverifiedOnly", "unverifiedOnly"))
	}
	tabs := component("usage-views", "layout-tabs", "", map[string]any{
		"param": "view", "labelKey": title,
		"tabs": []map[string]any{
			{"id": "overview", "labelKey": "ai:usage.overview"},
			{"id": "rankings", "labelKey": "ai:usage.rankings", "permission": "ai.usage.breakdown"},
			{"id": "runsTab", "labelKey": "ai:usage.runsTab", "permission": "ai.usage.breakdown"},
			{"id": "requestsTab", "labelKey": "ai:usage.requestsTab", "permission": "ai.usage.list"},
		},
		"resetParams": reset,
	})
	trend := section("trend", "_series", "ai.usage.series")
	topAgents := section("top-agents", "_ranking", "ai.usage.breakdown")
	charts := layout("overview-charts", ar.LayoutProps{
		Gap: "16px", Columns: "minmax(0, 1fr)",
		Responsive: map[string]ar.LayoutProps{"xl": {Columns: "repeat(auto-fit, minmax(min(100%, 30rem), 1fr))"}},
	}, trend, topAgents)
	chartsVisible := ar.Condition("or", *trend.Layout.Visible, *topAgents.Layout.Visible)
	charts.Layout.Visible = &chartsVisible
	tabs.Layout.Children[0].Component.Content = layout("usage-tab-panels", ar.LayoutProps{},
		tab("overview", section("metrics", "summary", ""), charts, section("distribution", "_distribution", "ai.usage.breakdown")),
		tab("rankings", section("rankings", "_ranking", "ai.usage.breakdown")),
		tab("runsTab", section("runs", "_runs", "ai.usage.breakdown")),
		tab("requestsTab", section("requests", "_requests", "ai.usage.list")),
	).Layout

	root := layout("usage-root", ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full"}, head, filters, tabs)
	for _, region := range root.Layout.Children {
		region.Layout.Props.ColumnSpan = new(12)
	}
	// The projector treats a missing non-prefixed provider as a page-wide denial.
	// Only summary is mandatory; the other grants control individual sections.
	root.Layout.Data = []ar.DataSpec{
		{ID: inputData},
		data("summary", "summary"),
		data("_series", "series", "overview"),
		data("_ranking", "ranking", "overview", "rankings"),
		data("_distribution", "distribution", "overview"),
		data("_runs", "runs", "runsTab"),
		data("_requests", "requests", "requestsTab"),
	}
	protocol := &ar.ApplicationV3{
		SchemaVersion: "3.0", RuntimeCompatibility: "3.0", ID: appID, Version: manifest.Version,
		Source: manifest.Installation, Permission: summaryPermission, LabelKey: title, Route: route,
		Navigation: []ar.Navigation{{PageID: pageID, LabelKey: title, Icon: "dashboard"}},
		Providers: []ar.Provider{
			provider("summary", "summary", "current"),
			provider("series", "series", "bucket", input("grain", "grain")),
			provider("ranking", "breakdown", "dimension", input("group", "rankGroup"), ar.Const("limit", "50")),
			provider("distribution", "breakdown", "dimension", input("group", "distribution"), ar.Const("limit", "50")),
			provider("runs", "breakdown", "dimension", ar.Const("group", `"run"`), ar.Const("limit", "30"), input("offset", "offset")),
			requests,
		},
		Pages: []ar.PageV3{{SchemaVersion: "3.0", ID: pageID, Route: route, TitleKey: title, Permission: summaryPermission, Root: root}},
	}
	return ar.ApplicationV2{SchemaVersion: "3.0", RuntimeCompatibility: "3.0", ID: appID,
		Version: manifest.Version, PluginVersion: manifest.Version, Source: manifest.Installation,
		Route: route, LabelKey: title, Permission: summaryPermission, Protocol: protocol, Navigation: protocol.Navigation}
}

func provider(id, capability, keyField string, extra ...ar.Mapping) ar.Provider {
	var fields []ar.Mapping
	for _, key := range []string{"from", "to", "zone", "scope", "agentOnly", "agent", "agentVersion", "origin", "model", "provider", "scene", "status", "usageStatus", "runRef", "accountId", "departmentId", "organizationId"} {
		fields = append(fields, input(key, key))
	}
	return ar.Provider{ID: id, Capability: ar.Ref("ai.usage." + capability), KeyField: keyField, Pagination: "none", Input: append(fields, extra...)}
}

func input(target, key string) ar.Mapping { return ar.Bind(target, inputPath+key) }

func data(id, provider string, views ...string) ar.DataSpec {
	enabled := ar.Condition("exists", ar.Path(inputPath+"from"))
	if len(views) > 0 {
		options := make([]ar.Expression, 0, len(views))
		for _, view := range views {
			options = append(options, ar.Condition("eq", ar.Path(inputPath+"view"), ar.Literal(`"`+view+`"`)))
		}
		viewMatch := options[0]
		if len(options) > 1 {
			viewMatch = ar.Condition("or", options...)
		}
		enabled = ar.Condition("and", enabled, viewMatch)
	}
	return ar.DataSpec{ID: id, Provider: provider, EnabledWhen: &enabled, NonBlocking: true}
}

func tab(id string, sections ...ar.Node) ar.Node {
	node := component("usage-tab-"+id, "layout-tab-panel", "", map[string]any{"tab": id})
	node.Layout.Children[0].Component.Content = layout("usage-content-"+id, ar.LayoutProps{Gap: "16px"}, sections...).Layout
	return node
}

func section(name, dataID, permission string) ar.Node {
	node := component("usage-"+name, "ai-usage-"+name, "$"+dataID, nil)
	if permission != "" {
		visible := ar.Condition("in", ar.Literal(`"`+permission+`"`), ar.Path("context.permissions"))
		node.Layout.Visible = &visible
	}
	return node
}

func component(id, kind, dataID string, props map[string]any, events ...ar.EventBinding) ar.Node {
	if props == nil {
		props = map[string]any{}
	}
	return layout(id+"-layout", ar.LayoutProps{}, ar.Node{Type: "component", Component: &ar.ComponentSpec{
		ID: id, Kind: kind, Version: "1.0", Data: dataID, Props: props, Events: events,
	}})
}

func layout(id string, props ar.LayoutProps, children ...ar.Node) ar.Node {
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: id, Kind: "grid", Props: props, Children: children}}
}
