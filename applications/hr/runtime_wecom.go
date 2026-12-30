package hr

import (
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
)

const (
	wecomPage      = "hr.wecom"
	readSnapshot   = "identity.wecomSync.read"
	pullSnapshot   = "identity.wecomSync.pull"
	importSnapshot = "identity.wecomSync.import"
)

func wecomSyncLink() ar.Node {
	return region("wecom-sync", "button", "", object{"action": object{
		"id": "wecom-sync", "labelKey": "wecom:sync", "permission": readSnapshot, "variant": "outline", "icon": "refresh",
	}}, nav("action", wecomPage))
}

func addWecomPage(app *ar.ApplicationV3) {
	staff := slices.IndexFunc(app.Navigation, func(item ar.Navigation) bool { return item.PageID == "hr.staff" })
	app.Navigation = slices.Insert(app.Navigation, staff+1, ar.Navigation{PageID: wecomPage, LabelKey: "wecom:sync", Icon: "network"})
	for _, p := range app.Pages {
		if p.ID == "hr.staff" {
			actions := p.Root.Layout.Children[0].Layout.Children[1].Layout
			index := len(actions.Children)
			if app.Version == "1.4.1" {
				index -= 2 // Originally placed before import and export.
			}
			actions.Children = slices.Insert(actions.Children, index, wecomSyncLink())
			break
		}
	}
	app.Providers = append(app.Providers, ar.Provider{ID: wecomPage, Capability: ar.Ref(readSnapshot), KeyField: "revision", Pagination: "none", Tags: []string{"identity"}})
	app.Pages = append(app.Pages, wecomReviewPage(app.Version != "1.4.1"))
}

// Fetch and import are separate actions. Only the reviewed digest crosses the write boundary.
func wecomReviewPage(showEmployees bool) ar.PageV3 {
	type props = map[string]any
	path := func(value string) ar.Expression { return ar.Expression{Kind: "path", Path: value} }
	region := func(component ar.ComponentSpec) ar.Node {
		return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: component.ID + "-region", Kind: "grid", Props: ar.LayoutProps{ColumnSpan: new(12)},
			Children: []ar.Node{{Type: "component", Component: &component}},
		}}
	}
	heading := ar.ComponentSpec{ID: "heading", Kind: "page-heading", Version: "1.0", Props: props{
		"titleKey": "wecom:sync", "actions": []props{
			{"labelKey": "hr:roster.staff", "href": "/hr/staff", "permission": rosterName, "icon": "users"},
			{"labelKey": "admin:accounts.title", "href": "/accounts", "permission": "identity.accounts.admin.read"},
			{"labelKey": "admin:departments.title", "href": "/organizations?tab=departments", "permission": "identity.organizations.read"},
		},
	}}
	description := ar.ComponentSpec{ID: "instructions", Kind: "content-heading", Version: "1.0", Props: props{
		"titleKey": "wecom:review", "descriptionKey": "wecom:description", "level": 2,
	}}
	refresh := ar.ComponentSpec{ID: "sync", Kind: "button", Version: "1.0", Props: props{
		"action": props{"id": "pull", "labelKey": "wecom:pull", "permission": pullSnapshot, "variant": "outline", "icon": "refresh"},
	}, Events: []ar.EventBinding{{
		Event: "action", Action: "invoke", Target: pullSnapshot + "@1.0.0", Payload: ar.Expression{Kind: "object"},
		IdempotencyKey: &ar.Expression{Kind: "path", Path: "event.operationKey"},
	}}}
	op := func(kind string, items ...ar.Expression) ar.Expression {
		return ar.Expression{Kind: kind, Items: items}
	}
	digest := path("data.snapshot.importDigest")
	hasReview := op("exists", digest)
	blocked := path("data.snapshot.blocked")
	done := op("eq", path("data.snapshot.pending"), ar.Expression{Kind: "literal", Literal: "0"})
	ready := op("and", hasReview, op("not", blocked), op("not", done))
	importButton := ar.ComponentSpec{ID: "confirm-import", Kind: "button", Version: "1.0", Props: props{
		"action": props{"id": "import", "labelKey": "wecom:confirmImport", "permission": importSnapshot, "variant": "default", "disabled": op("not", ready)},
	}, Events: []ar.EventBinding{{
		Event: "action", Action: "invoke", Target: importSnapshot + "@1.0.0", When: &ready,
		Payload:        ar.Expression{Kind: "object", Fields: []ar.Mapping{{Target: "digest", Value: digest}}},
		IdempotencyKey: &ar.Expression{Kind: "path", Path: "event.operationKey"},
		ResultTarget:   "_receipt", Result: &ar.Expression{Kind: "path", Path: "event.data"},
	}}}
	syncAction, importAction := region(refresh), region(importButton)
	syncAction.Layout.Props.ColumnSpan = nil
	importAction.Layout.Props.ColumnSpan = nil
	commands := ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: "commands", Kind: "stack", Props: ar.LayoutProps{
		Direction: "row", Wrap: "wrap", JustifyContent: "end", Align: "center", Gap: "8px", ColumnSpan: new(12),
	}, Children: []ar.Node{syncAction, importAction}}}
	exists := ar.Expression{Kind: "exists", Items: []ar.Expression{path("record.syncedAt")}}
	summary := ar.ComponentSpec{ID: "summary", Kind: "content-fields", Version: "1.0", Data: "$snapshot", Props: props{
		"fields": []props{
			{"labelKey": "wecom:empty", "when": ar.Expression{Kind: "not", Items: []ar.Expression{exists}}},
			{"labelKey": "wecom:summary", "when": exists, "args": props{
				"time":        props{"expression": path("record.syncedAt"), "format": "dateTime"},
				"departments": path("record.departmentCount"), "members": path("record.memberCount"),
			}},
			{"labelKey": "wecom:conflicts", "when": blocked},
			{"labelKey": "wecom:pending", "when": ready, "args": props{"total": path("record.pending")}},
			{"labelKey": "wecom:complete", "when": done},
			{"labelKey": "wecom:receipt", "when": op("and", op("exists", path("data._receipt.revision")), op("eq", path("data._receipt.revision"), path("record.revision"))), "args": props{
				"employees": path("data._receipt.employeesCreated"),
				"created": path("data._receipt.accountsCreated"), "updated": path("data._receipt.accountsUpdated"),
				"departmentsCreated": path("data._receipt.departmentsCreated"), "departmentsUpdated": path("data._receipt.departmentsUpdated"),
				"added": path("data._receipt.assignmentsAdded"), "removed": path("data._receipt.assignmentsRemoved"),
			}},
		},
	}}
	memberColumns := []props{
		{"name": "name", "labelKey": "admin:fields.name", "display": "fallback", "emptyKey": "wecom:notVisible"},
		{"name": "departments", "labelKey": "wecom:departments", "display": "fallback", "emptyKey": "wecom:notVisible"},
		{"name": "main", "labelKey": "wecom:main", "display": "fallback", "emptyKey": "wecom:notVisible"},
		{"name": "linked", "labelKey": "wecom:linked", "display": "yesno"},
	}
	if showEmployees {
		memberColumns = append(memberColumns, props{"name": "employee", "labelKey": "wecom:employee", "display": "enumBadge", "prefixKey": "wecom:employees."})
	}
	memberColumns = append(memberColumns, props{"name": "action", "labelKey": "wecom:change", "display": "enumBadge", "prefixKey": "wecom:changes."})
	tabs := ar.ComponentSpec{ID: "review", Kind: "page-tabs", Version: "1.0", Props: props{
		"param": "tab", "panels": []props{
			{"id": "departments", "labelKey": "wecom:departments", "icon": "network", "type": "table",
				"rowsPath": "snapshot.departments", "keyField": "id", "selectable": false, "searchParam": "departmentSearch",
				"searchFields": []string{"name", "parent", "previousName", "id"}, "columns": []props{
					{"name": "name", "labelKey": "admin:fields.name"},
					{"name": "id", "labelKey": "admin:departments.wecomDepartmentId", "display": "mono"},
					{"name": "parent", "labelKey": "wecom:parent"},
					{"name": "previousName", "labelKey": "wecom:previousName"},
					{"name": "previousParent", "labelKey": "wecom:previousParent"},
					{"name": "action", "labelKey": "wecom:change", "display": "enumBadge", "prefixKey": "wecom:changes."},
				}},
			{"id": "members", "labelKey": "wecom:members", "icon": "users", "type": "table",
				"rowsPath": "snapshot.members", "keyField": "id", "selectable": false, "searchParam": "memberSearch",
				"searchFields": []string{"name", "departments", "main"}, "columns": memberColumns},
		},
	}}
	return ar.PageV3{SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, ID: wecomPage, Route: "/hr/wecom",
		TitleKey: "wecom:sync", Permission: readSnapshot, Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: "wecom-review", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full"},
			Data:     []ar.DataSpec{{ID: "snapshot", Provider: wecomPage}, {ID: "_receipt"}},
			Children: []ar.Node{region(heading), region(description), region(summary), commands, region(tabs)},
		}}}
}
