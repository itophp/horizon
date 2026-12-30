package digitalemployees

import (
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin/plugintest"
)

func TestRuntimeWorkspaceDeployment(t *testing.T) {
	catalog := plugintest.Contract(t, Plugin{Module: New(nil)}).Catalog
	defs := make([]contracts.Definition, len(catalog.Entries))
	for i, entry := range catalog.Entries {
		defs[i] = entry.Definition
	}
	active, snapshots, err := ar.AssembleDeployment(catalog.Applications, Entities(), defs)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].PluginVersion != "1.1.0" || len(snapshots) != 2 {
		t.Fatalf("expected workspace and retained trial deployment, got %d active and %d snapshots", len(active), len(snapshots))
	}
	app := active[0].Protocol
	if app.Permission != "digitalEmployee.post.list" || len(app.Pages) != 4 || len(app.Navigation) != 2 ||
		app.Navigation[0].PageID != "post.list" || app.Navigation[1].PageID != "run.list" {
		t.Fatalf("unexpected workspace navigation %+v", app.Navigation)
	}
	for _, want := range []struct{ id, route, permission, view string }{
		{"post.list", "/digital-employees", "post.list", "employees"},
		{"run.list", "/digital-employees/runs", "run.list", "runs"},
		{"run.detail", "/digital-employees/runs/:id", "run.get", "detail"},
		{"draft.review", "/digital-employees/drafts/:id", "draft.get", "review"},
	} {
		i := slices.IndexFunc(app.Pages, func(page ar.PageV3) bool { return page.ID == want.id })
		if i < 0 {
			t.Fatalf("missing workspace page %s", want.id)
		}
		page := app.Pages[i]
		if page.Route != want.route || page.Permission != prefix+want.permission || page.LayoutVersion != ar.CurrentLayoutVersion ||
			page.TitleKey != runtimeKey+"work."+want.view || page.SubtitleKey != runtimeKey+"work.description."+want.view {
			t.Errorf("unexpected route, permission or caption for %s", want.id)
		}
		root := page.Root.Layout
		if root == nil || root.Kind != "grid" || root.Props.GridColumns == nil || *root.Props.GridColumns != 12 ||
			len(root.Children) != 1 || root.Children[0].Layout == nil || len(root.Children[0].Layout.Children) != 1 {
			t.Fatalf("expected one workspace region on %s", want.id)
		}
		c := root.Children[0].Layout.Children[0].Component
		if c == nil || c.Kind != "digital-employee-workspace" || c.Version != "1.0" || len(c.Props) != 1 || c.Props["view"] != want.view {
			t.Errorf("workspace view mismatch on %s", want.id)
		}
	}
}

func TestRuntimeTrialPages(t *testing.T) {
	active, _, err := ar.AssembleDeployment([]ar.ApplicationV2{trialApplication()}, Entities(), definitions())
	if err != nil {
		t.Fatal(err)
	}
	app := active[0].Protocol
	if len(app.Pages) != 7 || len(app.Navigation) != 5 {
		t.Fatalf("unexpected pages or navigation %+v", app.Navigation)
	}
	for _, page := range app.Pages {
		if page.LayoutVersion != ar.CurrentLayoutVersion || page.Root.Layout == nil || page.Root.Layout.Props.GridColumns == nil || *page.Root.Layout.Props.GridColumns != 12 {
			t.Errorf("page %s lacks a platform grid", page.ID)
		}
		refs := ar.ProtocolPageCapabilityRefs(page)
		for _, ref := range refs {
			if ref.Name == reviewDue || ref.Name == autoFile || ref.Version != "1.0.0" {
				t.Fatalf("unexpected action on %s: %+v", page.ID, ref)
			}
		}
	}
}

func TestEmployeeAndDutyRevisionMappings(t *testing.T) {
	scope := map[string]any{
		"record": map[string]any{"id": int64(42), "revision": int64(7)},
		"form": map[string]any{"id": 99, "employeeId": 99, "revision": 1, "name": "Sample", "role": "Test", "owner": "Owner", "scope": "Synthetic",
			"goal": "Check", "criteria": "Approved quantity", "source": "order", "agentRef": ""},
	}
	update, err := ar.Map(employeeForm().Edit.Input, scope)
	if err != nil || update["id"] != int64(42) || update["revision"] != int64(7) {
		t.Fatalf("lost original employee revision %v %v", update, err)
	}
	publish, err := ar.Map(dutyForm().Create.Input, scope)
	if err != nil || publish["employeeId"] != int64(42) {
		t.Fatalf("wrong employee %v %v", publish, err)
	}
	if _, setsEnabled := publish["enabled"]; setsEnabled {
		t.Fatal("publication must not start a trigger")
	}
	for _, event := range dutyTable().Events {
		payload, err := ar.Evaluate(event.Payload, map[string]any{"event": map[string]any{"id": int64(53), "employeeId": int64(42), "approvalId": int64(84)}})
		if err != nil || payload.(map[string]any)["id"] != int64(53) {
			t.Fatalf("trigger targets wrong version %+v %v", payload, err)
		}
		if event.Event == "revoke" && payload.(map[string]any)["approvalId"] != int64(84) {
			t.Fatalf("revocation lost the selected approval %+v", payload)
		}
	}
}

func TestTaskDecisionBindsOriginalRevision(t *testing.T) {
	scope := map[string]any{
		"record": map[string]any{"id": 74, "revision": 9},
		"form":   map[string]any{"id": 3, "revision": 5, "note": "Synthetic result"},
		"route":  map[string]any{"id": 74, "revision": 9},
		"event":  map[string]any{"id": 88, "revision": 10},
	}
	for _, action := range []string{"complete", "decline"} {
		input, err := ar.Map(decisionForm(action).Edit.Input, scope)
		if err != nil || input["id"] != 74 || input["revision"] != 9 || input["note"] != "Synthetic result" {
			t.Errorf("unexpected %s payload %+v %v", action, input, err)
		}
	}
	input, err := ar.Map(targetTable().Events[0].Payload.Fields, scope)
	if err != nil || input["id"] != 74 || input["revision"] != 9 || input["targetDutyId"] != 88 {
		t.Errorf("forwarding used an unexpected source or target %+v %v", input, err)
	}
}

func TestSignalFormSeparatesSources(t *testing.T) {
	for _, tc := range []struct {
		source, orderSample string
		review              bool
	}{
		{"mail", "", false},
		{"order", "F01", true},
		{"order", "F03", false},
	} {
		source := tc.source
		var shown []string
		for _, field := range signalForm().Edit.Fields {
			visible, err := ar.Evaluate(field.VisibleWhen, map[string]any{"form": map[string]any{"source": source, "orderSample": tc.orderSample}})
			if err != nil {
				t.Fatal(err)
			}
			if visible != true {
				continue
			}
			shown = append(shown, field.Name)
			if field.Name == "reviewAt" && !field.Required {
				t.Fatal("a scheduled review needs a deadline")
			}
			if field.Name == source+"Sample" {
				want := 7
				if source == "mail" {
					want = 8
				}
				if len(field.Enum) != want || slices.Contains(field.Enum, "C01") != (source == "mail") || !field.Required {
					t.Fatalf("unexpected sample choices: %v", field.Enum)
				}
				for _, sample := range field.Enum {
					if _, err := assess(source, sample); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		if !slices.Contains(shown, source+"Sample") || slices.Contains(shown, "reviewAt") != tc.review || slices.Contains(shown, "mailSample") == slices.Contains(shown, "orderSample") {
			t.Fatalf("%s %s visible fields %v", source, tc.orderSample, shown)
		}
	}
}
