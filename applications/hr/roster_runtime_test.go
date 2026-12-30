package hr

import (
	"reflect"
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestDashboardPendingCases(t *testing.T) {
	previous, current := runtimeApplicationV140().Protocol, RuntimeApplication().Protocol
	if !slices.ContainsFunc(previous.Pages, func(p ar.PageV3) bool {
		return p.ID == "hr.pending" && p.Route == "/hr/pending"
	}) {
		t.Fatal("installations pinned to 1.4.0 lost their pending page")
	}
	if slices.ContainsFunc(current.Pages, func(p ar.PageV3) bool {
		return p.ID == "hr.pending" || p.Route == "/hr/pending"
	}) || slices.ContainsFunc(current.Navigation, func(n ar.Navigation) bool { return n.PageID == "hr.pending" }) {
		t.Fatal("pending cases must only be available inside the dashboard")
	}
	index := slices.IndexFunc(current.Pages, func(p ar.PageV3) bool { return p.ID == "hr.dashboard" })
	if index < 0 || current.Pages[index].Permission != rosterName {
		t.Fatal("missing authorized HR dashboard")
	}
	root := current.Pages[index].Root
	tabs, scope := ar.FindAIComponent(root, "roster-tabs")
	open, _ := ar.FindAIComponent(root, "show-pending")
	if tabs == nil || scope[tabs.Data].Initial != "reminders" || open == nil ||
		!slices.ContainsFunc(open.Events, func(e ar.EventBinding) bool {
			return e.Action == "setData" && "$"+e.Target == tabs.Data && reflect.DeepEqual(e.Payload, ar.Literal(`"pending"`))
		}) {
		t.Fatal("the pending metric must switch the dashboard from reminders to pending cases")
	}
	table, bindings := ar.FindAIComponent(root, "pending-table")
	if table == nil || !slices.ContainsFunc(table.Events, func(e ar.EventBinding) bool {
		return e.Action == "navigate" && e.Target == staffPage && reflect.DeepEqual(e.Payload.Fields, []ar.Mapping{ar.Bind("id", "event.employeeId")})
	}) {
		t.Fatal("pending rows must open the employee, not the change record")
	}
	data := bindings[table.Data]
	if data.EnabledWhen == nil || !slices.ContainsFunc(current.Providers, func(p ar.Provider) bool {
		return p.ID == data.Provider && p.Capability == ar.Ref(rosterName) && len(p.Filters) > 0 &&
			reflect.DeepEqual(p.Input, []ar.Mapping{ar.Const("view", `"pending"`),
				ar.Bind("page", "query.pendingPage"), ar.Bind("pageSize", "query.pendingSize")})
	}) {
		t.Fatal("the pending tab needs its own filtered, paginated employee list")
	}
}
