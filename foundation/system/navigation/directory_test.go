package navigation

import (
	"context"
	"reflect"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func TestDirectoryEmptyAndFixedBootstrapContracts(t *testing.T) {
	m := New(nil)
	ctx := identity.WithPrincipal(t.Context(), &identity.Principal{TenantID: "t", Account: &genidentity.AccountRecord{ID: 1}})
	m.AttachRuntimeNavigation(func(context.Context, *identity.Principal, dbgen.DBTX) (Bootstrap, error) {
		return Bootstrap{Items: []MenuItem{}, Routes: []Route{}}, nil
	})
	if _, err := m.readDirectory(t.Context(), nil); contracts.Code(err) != "unauthenticated" {
		t.Fatalf("anonymous directory: %v", err)
	}
	out, err := m.readDirectory(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := directoryDefinition().Output.ValidateValue(out.Data); err != nil {
		t.Fatal(err)
	}
	empty := out.Data.(map[string]any)
	if !reflect.DeepEqual(empty["shortcuts"], []any{}) || empty["revision"] != "0" {
		t.Fatalf("unexpected empty directory: %+v", out.Data)
	}
	m.AttachRuntimeNavigation(func(context.Context, *identity.Principal, dbgen.DBTX) (Bootstrap, error) {
		return Bootstrap{Items: []MenuItem{
			{Key: "reports/list", Route: "/reports", ApplicationID: "reports", ApplicationLabel: &ar.LocaleMessage{Key: "app.name", En: "Reports", ZhCN: "报表"}},
			{Key: "reports/detail", Route: "/reports/:id", ApplicationID: "reports"},
		}, Routes: []Route{{ApplicationID: "reports", PageID: "detail", Route: "/reports/:id"}}}, nil
	})
	legacy, err := m.readBootstrap(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := bootstrapDefinition().Output.ValidateValue(legacy.Data); err != nil {
		t.Fatal(err)
	}
	flat := legacy.Data.(map[string]any)
	legacyMenu := flat["items"].([]any)[0].(map[string]any)
	if legacyMenu["applicationLabel"] != nil || legacyMenu["position"] != nil || flat["shortcuts"] != nil || flat["revision"] != nil {
		t.Fatalf("new fields leaked to the pinned version: %+v", legacy.Data)
	}
	out, err = m.readDirectory(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := directoryDefinition().Output.ValidateValue(out.Data); err != nil {
		t.Fatal(err)
	}
	var result Bootstrap
	if err := contracts.Bind(out.Data.(map[string]any), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || len(result.Routes) != 1 || result.Routes[0].Route != "/reports/:id" ||
		result.Items[0].Position.Domain != "app.reports" || result.Items[0].Position.DomainLabel.ZhCN != "报表" ||
		!reflect.DeepEqual(result.Shortcuts, []string{"reports/list"}) {
		t.Fatalf("expected only the menu to rank, keeping the detail route: %+v", result)
	}
}
