package hr

import ar "horizon/foundation/kernel/applicationruntime"

const (
	reminderPage    = "hr.reminders"
	reminderActions = "hr-reminder-actions"
	expiryEditor    = "hr-expiry-editor"
)

func registerReminderContracts() {
	ar.RegisterUIContracts(
		ar.UIContract{Name: reminderActions, Version: "1.0", Category: "element", Description: "Review daily case owner delivery status and confirm one reminder channel.", PropsSchema: `{"type":"object","properties":{"summary":{"type":"boolean"}},"additionalProperties":false}`, Events: []string{"send", "reload", "summary", "open", "decide"}, Slots: []string{}, Binding: "data", ReadOnly: "Disable notification delivery.", Example: `{"type":"component","component":{"id":"reminders","kind":"hr-reminder-actions","version":"1.0","props":{}}}`},
		ar.UIContract{Name: expiryEditor, Version: "1.0", Category: "element", Description: "Read and supplement an ID expiry date under separate HR permissions.", PropsSchema: `{"type":"object","additionalProperties":false}`, Events: []string{"inspect", "save", "reload"}, Slots: []string{}, Binding: "data", ReadOnly: "Disable reading and editing the date.", Example: `{"type":"component","component":{"id":"expiry","kind":"hr-expiry-editor","version":"1.0","props":{}}}`})
}

func expiryPanel() ar.Node {
	n := region("expiry", expiryEditor, "$staff", object{}, action("inspect", reminderGetExpiryName, false, "id"), action("save", reminderSetExpiryName, true, "id", "revision", "idExpiry"), ar.EventBinding{Event: "reload", Action: "refresh", Target: "staff"})
	n.Layout.Props.ColumnSpan = new(12)
	return n
}

func remindersMetric() ar.Node {
	n := region("reminder-total", reminderActions, "", object{"summary": true},
		ar.EventBinding{Event: "summary", Action: "invoke", Target: reminderListName + "@" + version, Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Const("summaryOnly", "true")}}},
		nav("open", reminderPage))
	n.Layout.Props.ColumnSpan = new(12)
	return n
}

func addReminderPages(app *ar.ApplicationV3) {
	app.Providers = append(app.Providers, ar.Provider{ID: reminderPage, Capability: ar.Ref(reminderListName), KeyField: "id", Pagination: "none"})
	counts := metricStrip("reminders", "due-", "reminders.kinds.", reminderKinds, ar.LayoutProps{
		ColumnSpan: new(12), Responsive: map[string]ar.LayoutProps{"md": {ColumnSpan: new(6)}, "xl": {ColumnSpan: new(3)}},
	})
	sender := region("daily", reminderActions, "$reminders", object{}, action("send", reminderSendName, true, "recipient", "day", "channel"),
		ar.EventBinding{Event: "decide", Action: "system", Target: "capability.approval.decide", Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("id", "event.id"), ar.Bind("approve", "event.approve")}}},
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "reminders"})
	sender.Layout.Props.ColumnSpan = new(12)
	panel := region("reminder-items", "table-panel", "$reminders", object{
		"keyField": "id", "rowsPath": "items", "columns": []object{
			{"name": "kind", "labelKey": "hr:reminders.kind", "display": "enumBadge", "prefixKey": "hr:reminders.kinds."},
			{"name": "name", "labelKey": "hr:fields.name"},
			{"name": "due", "labelKey": "hr:reminders.date", "display": "date"},
			{"name": "days", "labelKey": "hr:roster.days"},
			{"name": "document", "labelKey": "hr:reminders.document", "display": "enumBadge", "prefixKey": "hr:reminders.documents."},
			{"name": "owner", "labelKey": "hr:owner"},
		}, "rowActions": []object{
			{"mode": "event", "event": "staff", "permission": staffGetName, "labelKey": "hr:roster.review", "icon": "eye", "notFlagField": "arrival"},
			{"mode": "event", "event": "dossier", "permission": getName, "labelKey": "hr:open", "icon": "eye", "notFlagField": "employee"},
		}}, nav("staff", staffPage, ar.Bind("id", "event.target")), nav("dossier", dossierPage, ar.Bind("id", "event.target")))
	panel.Layout.Props.ColumnSpan = new(12)
	app.Pages = append(app.Pages, page(reminderPage, "/hr/reminders", "reminders.title", reminderListName, "reminders", []ar.Node{rosterLink("dashboard")}, []ar.Node{counts, sender, panel}))
}
