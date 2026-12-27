package hr

import ar "horizon/foundation/kernel/applicationruntime"

const reportPage = "hr.reports"

func addReportPage(app *ar.ApplicationV3) {
	app.Providers = append(app.Providers, ar.Provider{ID: reportPage, Capability: ar.Ref(reportName), KeyField: "month", Pagination: "none",
		Input: []ar.Mapping{ar.Bind("month", "query.month")}})
	counts := metricStrip("report", "metric-", "report.",
		[]string{"opening", "hires", "regularizations", "transfers", "departures", "closing"},
		ar.LayoutProps{ColumnSpan: new(12), Responsive: map[string]ar.LayoutProps{"md": {ColumnSpan: new(8)}, "xl": {ColumnSpan: new(4)}}})
	summary := region("report-overview", "detail-panel", "$report", object{
		"titleField": "month",
		"sections": []object{{"titleKey": "hr:report.basis", "fields": []object{
			{"name": "start", "labelKey": "hr:report.start", "display": "date"},
			{"name": "cutoff", "labelKey": "hr:report.cutoff", "display": "date"},
			{"name": "average", "labelKey": "hr:report.average"},
			{"name": "turnover", "labelKey": "hr:report.turnover", "emptyKey": "hr:report.unavailable"},
		}}},
	})
	summary.Layout.Props.ColumnSpan = new(12)
	body := []ar.Node{counts, summary,
		reportBreakdown("departments", "roster.department", "structure"),
		reportBreakdown("jobs", "fields.job", "catalog"),
		reportBreakdown("grades", "roster.grade", "catalog"),
		reportBreakdown("tenure", "report.years", "anniversary")}
	app.Pages = append(app.Pages, page(reportPage, "/hr/reports", "report.title", reportName, "report",
		[]ar.Node{monthPanel("report"), rosterLink("dashboard")}, body))
}

func reportBreakdown(name, label, description string) ar.Node {
	columns := []object{{"name": "label", "labelKey": "hr:" + label, "display": "fallback", "emptyKey": "hr:report.unmatched"}}
	if name != "tenure" {
		columns = append(columns, object{"name": "code", "labelKey": "hr:report.code", "display": "mono"})
	}
	columns = append(columns, object{"name": "count", "labelKey": "hr:report.closing"}, object{"name": "share", "labelKey": "hr:report.share"})
	panel := region("group-"+name, "table-panel", "$report", object{
		"panelHeading": object{"titleKey": "hr:report." + name, "icon": "users"}, "totalKey": "hr:report." + description,
		"keyField": "id", "rowsPath": name, "search": false, "columns": columns,
	})
	panel.Layout.Props.ColumnSpan = new(12)
	panel.Layout.Props.Responsive = map[string]ar.LayoutProps{"lg": {ColumnSpan: new(6)}}
	return panel
}
