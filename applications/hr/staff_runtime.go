package hr

import ar "horizon/foundation/kernel/applicationruntime"

const (
	staffPage     = "hr.staffDetail"
	reviewsPage   = "hr.reviews"
	lifecycleKind = "hr-employee-lifecycle"
	reviewKind    = "hr-probation-review"
)

func assignmentSection() object {
	return object{"titleKey": "hr:staff.assignment", "fields": []object{
		{"name": "department", "labelKey": "hr:roster.department", "emptyKey": "hr:roster.empty"},
		{"name": "job", "labelKey": "hr:roster.job"},
		{"name": "grade", "labelKey": "hr:roster.grade", "emptyKey": "hr:roster.empty"},
		{"name": "supervisor", "labelKey": "hr:fields.supervisorId", "emptyKey": "hr:roster.empty"},
		{"name": "workplace", "labelKey": "hr:fields.workplace", "emptyKey": "hr:roster.empty"},
	}}
}

func addStaffCompletion(app *ar.ApplicationV3) {
	for _, page := range app.Pages {
		if page.ID == staffPage {
			panel, _ := ar.FindAIComponent(page.Root, lifecycleKind)
			panel.Events = append(panel.Events, action("complete", completeEmployeeName, true, "id", "revision", "actualDate", "assignment"))
		}
		if app.Version == "1.4.2" {
			continue
		}
		// Empty employment dates must not use the login timestamp placeholder.
		if table, _ := ar.FindAIComponent(page.Root, "roster-table"); table != nil {
			for _, field := range table.Props["columns"].([]object) {
				switch field["name"] {
				case "job", "actualDate", "probationDue":
					field["display"], field["emptyKey"] = "fallback", "hr:roster.empty"
				}
			}
		}
		if page.ID == staffPage {
			history, _ := ar.FindAIComponent(page.Root, "employment-history")
			for _, field := range history.Props["columns"].([]object) {
				if field["name"] == "effectiveDate" {
					field["display"] = "fallback"
				}
			}
			summary, _ := ar.FindAIComponent(page.Root, "current-assignment")
			for _, section := range summary.Props["sections"].([]object) {
				for _, field := range section["fields"].([]object) {
					switch field["name"] {
					case "job", "employment", "actualDate":
						field["emptyKey"] = "hr:roster.empty"
					}
				}
			}
		}
	}
}

func addStaffPages(app *ar.ApplicationV3) {
	app.Providers = append(app.Providers,
		ar.Provider{ID: staffPage, Capability: ar.Ref(staffGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}},
		ar.Provider{ID: reviewsPage, Capability: ar.Ref(reviewsName), KeyField: "id", Pagination: "none"})
	summary := region("current-assignment", "detail-panel", "$staff", object{
		"titleField": "name", "subtitleField": "employeeNo", "statusField": "status", "statusValuePrefix": "hr:roster.states.",
		"sections": []object{
			assignmentSection(),
			{"titleKey": "hr:staff.employment", "fields": []object{
				{"name": "actualDate", "labelKey": "hr:actualDate", "display": "date"},
				{"name": "employment", "labelKey": "hr:fields.employment"},
				{"name": "category", "labelKey": "hr:fields.category", "emptyKey": "hr:roster.empty"},
				{"name": "employer", "labelKey": "hr:fields.employer", "emptyKey": "hr:roster.empty"},
				{"name": "provision", "labelKey": "hr:access", "display": "enumBadge", "valueLabelPrefix": "hr:provision."},
			}},
			{"titleKey": "hr:selfService.contact", "fields": []object{
				{"name": "mobile", "labelKey": "hr:fields.mobile", "emptyKey": "hr:roster.empty"},
				{"name": "email", "labelKey": "hr:fields.email", "emptyKey": "hr:roster.empty"},
				{"name": "address", "labelKey": "hr:fields.address", "emptyKey": "hr:roster.empty"},
			}},
		},
	})
	contacts := region("emergency-contacts", "table-panel", "$staff", object{
		"titleKey": "hr:groups.contacts", "keyField": "index", "rowsPath": "contacts", "search": false,
		"columns": []object{
			{"name": "name", "labelKey": "hr:fields.name"},
			{"name": "relation", "labelKey": "hr:fields.relation"},
			{"name": "phone", "labelKey": "hr:fields.phone"},
			{"name": "priority", "labelKey": "hr:fields.priority", "emptyKey": "hr:roster.empty"},
		},
	})
	contacts.Layout.Props.ColumnSpan = new(12)
	handling := region(lifecycleKind, lifecycleKind, "$staff", object{},
		action("options", referenceName, false, "source", "search", "ids"),
		action("jobOptions", catalogName("job", "options"), false, "search", "ids"),
		action("gradeOptions", catalogName("grade", "options"), false, "search", "ids"),
		action("plan", planName, true, "id", "revision", "status", "probationDue", "goals"),
		action("request", requestName, true, "id", "revision", "kind", "effectiveDate", "reason", "type", "assignment"),
		action("template", lifeTemplateName, true, "kind", "hrManagerId"),
		action("preview", lifePreviewName, true, "id", "revision", "applicantDepartmentId"),
		action("submit", lifeSubmitName, true, "id", "revision", "previewId"),
		action("cancelChange", cancelChangeName, true, "id", "revision", "reason"),
		action("apply", applyName, true, "id", "revision"),
		action("task", taskName, true, "id", "revision", "key", "result"),
		nav("dossier", dossierPage, ar.Bind("id", "event.id")),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "staff"})
	history := region("employment-history", "table-panel", "$staff", object{
		"keyField": "index", "rowsPath": "history", "search": false, "titleKey": "hr:staff.history",
		"columns": []object{
			{"name": "event", "labelKey": "hr:staff.event", "display": "enumBadge", "prefixKey": "hr:staff.events."},
			{"name": "effectiveDate", "labelKey": "hr:roster.effective", "display": "date", "emptyKey": "hr:roster.empty"},
			{"name": "actor", "labelKey": "hr:owner", "display": "fallback", "emptyKey": "hr:roster.empty"},
			{"name": "review", "labelKey": "hr:lifecycle.review", "display": "fallback", "emptyKey": "hr:roster.empty"},
			{"name": "at", "labelKey": "hr:staff.recorded", "display": "date"},
		},
	})
	review := region(reviewKind, reviewKind, "$reviews", object{},
		action("evaluate", evaluateName, true, "id", "revision", "role", "review"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "reviews"})
	for _, n := range []ar.Node{summary, handling, history, review} {
		n.Layout.Props.ColumnSpan = new(12)
	}
	app.Pages = append(app.Pages,
		page(staffPage, "/hr/staff/:id", "staff.detail", staffGetName, "staff", []ar.Node{rosterLink("staff"), rosterLink("dashboard")}, []ar.Node{summary, handling, agreementPanel(), expiryPanel(), contacts, history}),
		page(reviewsPage, "/hr/reviews", "staff.reviews", ar.AuthenticatedPermission, "reviews", []ar.Node{rosterLink("dashboard")}, []ar.Node{review}))
}
