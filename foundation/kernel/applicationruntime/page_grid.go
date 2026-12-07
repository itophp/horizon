package applicationruntime

import "slices"

const defaultPageGridColumns = 12

// WithPageGrid supplies the platform grid for presentation. Snapshot storage
// and its digest continue to use the original application definition.
func WithPageGrid(app ApplicationV2) ApplicationV2 {
	if app.Protocol == nil {
		return app
	}
	protocol := *app.Protocol
	protocol.Pages = slices.Clone(protocol.Pages)
	for i := range protocol.Pages {
		page := &protocol.Pages[i]
		page.Root = pageGrid(page.Root, page.LayoutVersion)
	}
	app.Protocol = &protocol
	return app
}

func pageGrid(root Node, version string) Node {
	if root.Layout == nil || root.Layout.Props.GridColumns != nil {
		return root
	}
	layout := *root.Layout
	props := layout.Props
	if (layout.Kind != "grid" && (layout.Kind != "stack" || version == CurrentLayoutVersion)) || props.Columns != "" || props.Rows != "" ||
		props.Areas != "" || props.Justify != "" || props.Align != "" || len(props.Responsive) != 0 {
		// A custom page layout is one full-width region of the platform grid.
		return Node{Type: "layout", Layout: &LayoutSpec{
			ID: layout.ID + "-page-grid", Kind: "grid",
			Props:    LayoutProps{GridColumns: new(defaultPageGridColumns)},
			Children: []Node{fullWidthGridRegion(root, layout.ID)},
		}}
	}
	layout.Kind = "grid"
	layout.Props.GridColumns = new(defaultPageGridColumns)
	layout.Children = make([]Node, len(root.Layout.Children))
	for i, child := range root.Layout.Children {
		layout.Children[i] = fullWidthGridRegion(child, layout.ID)
	}
	root.Layout = &layout
	return root
}

func fullWidthGridRegion(node Node, parentID string) Node {
	if node.Layout != nil {
		layout := *node.Layout
		layout.Props.ColumnSpan = new(defaultPageGridColumns)
		node.Layout = &layout
		return node
	}
	if node.Component == nil {
		return node
	}
	return Node{Type: "layout", Layout: &LayoutSpec{
		ID: parentID + "-region-" + node.Component.ID, Kind: "stack",
		Props:    LayoutProps{ColumnSpan: new(defaultPageGridColumns)},
		Children: []Node{node},
	}}
}
