package identityapp

import ar "horizon/foundation/kernel/applicationruntime"

const reviewRoute = "/accounts/wecom"

func wecomSyncLink(tab string) map[string]any {
	return map[string]any{"labelKey": "wecom:sync", "permission": readSnapshot, "href": reviewRoute + "?tab=" + tab}
}

// Fetch and import are separate actions. Only the reviewed digest crosses the write boundary.
func wecomReviewPage() ar.PageV3 {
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
				"created": path("data._receipt.accountsCreated"), "updated": path("data._receipt.accountsUpdated"),
				"departmentsCreated": path("data._receipt.departmentsCreated"), "departmentsUpdated": path("data._receipt.departmentsUpdated"),
				"added": path("data._receipt.assignmentsAdded"), "removed": path("data._receipt.assignmentsRemoved"),
			}},
		},
	}}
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
				"searchFields": []string{"name", "departments", "main"}, "columns": []props{
					{"name": "name", "labelKey": "admin:fields.name", "display": "fallback", "emptyKey": "wecom:notVisible"},
					{"name": "departments", "labelKey": "wecom:departments", "display": "fallback", "emptyKey": "wecom:notVisible"},
					{"name": "main", "labelKey": "wecom:main", "display": "fallback", "emptyKey": "wecom:notVisible"},
					{"name": "linked", "labelKey": "wecom:linked", "display": "yesno"},
					{"name": "action", "labelKey": "wecom:change", "display": "enumBadge", "prefixKey": "wecom:changes."},
				}},
		},
	}}
	return ar.PageV3{SchemaVersion: "3.0", LayoutVersion: "1.1", ID: "accounts.wecom", Route: reviewRoute,
		TitleKey: "wecom:sync", Permission: readSnapshot, Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: "wecom-review", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full"},
			Data:     []ar.DataSpec{{ID: "snapshot", Provider: "protocol.wecom.snapshot"}, {ID: "_receipt"}},
			Children: []ar.Node{region(heading), region(description), region(summary), commands, region(tabs)},
		}}}
}
