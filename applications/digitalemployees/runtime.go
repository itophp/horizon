package digitalemployees

import ar "horizon/foundation/kernel/applicationruntime"

const (
	runtimePath   = "/digital-employees"
	runtimeKey    = "digitalEmployees:"
	runtimeAction = prefix
)

func applicationVersion(protocol *ar.ApplicationV3) ar.ApplicationV2 {
	return ar.ApplicationV2{Protocol: protocol, SchemaVersion: protocol.SchemaVersion, ID: protocol.ID, Version: protocol.Version,
		PluginVersion: protocol.Version, MetadataVersion: "1", Source: protocol.Source, RuntimeCompatibility: protocol.RuntimeCompatibility,
		LabelKey: protocol.LabelKey, Permission: protocol.Permission, Route: protocol.Route}
}

func region(component ar.ComponentSpec) ar.Node {
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
		ID: component.ID + "-region", Kind: "stack", Props: ar.LayoutProps{ColumnSpan: new(12), Direction: "column"},
		Children: []ar.Node{{Type: "component", Component: &component}},
	}}
}
