package digitalemployees

import (
	"slices"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin/plugintest"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/navigation"
)

func TestDigitalEmployeesPlugin(t *testing.T) {
	p := Plugin{Module: New(nil)}
	manager := plugintest.Contract(t, p)
	catalog := manager.Catalog
	if len(catalog.Applications) != 2 || len(catalog.Managed) != 0 || p.Manifest().Version != "1.2.0" {
		t.Fatal("digital employees must be a separately installable application")
	}
	for i, version := range []string{"1.1.0", "1.2.0"} {
		app := catalog.Applications[i]
		if app.ID != "digitalemployees" || app.Source != "com.horizon.digitalemployees" || app.Version != version || app.PluginVersion != version {
			t.Fatalf("missing digital employee deployment %s", version)
		}
	}
	if err := new(navigation.Module).AttachPositions(manager); err != nil {
		t.Fatal(err)
	}
	iam := identity.New(nil, false)
	if err := iam.ConfigurePluginPermissions(catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Permissions) != 1 || catalog.Permissions[0].Code != "digitalEmployees:manage" ||
		catalog.Permissions[0].ScopeConfigurable || catalog.Permissions[0].TemporaryEligible {
		t.Fatalf("unexpected policy groups: %+v", catalog.Permissions)
	}
	if len(catalog.Entities) != 3 || len(catalog.Entries) == 0 || len(p.Workers()) != 1 {
		t.Fatal("expected live capabilities, three entities and one worker")
	}
	actions := registry.New(catalog.Entries)
	if err := actions.Err(); err != nil {
		t.Fatal(err)
	}
	iam.BindAuthorizationCatalog(actions)
	if iam.KnowsPermission("digitalEmployees:manage") {
		t.Fatal("the policy group must not be a user grant")
	}
	for _, suffix := range []string{
		"employee.create", "employee.update", "employee.get", "employee.list",
		"duty.list", "duty.publish", "duty.enable", "duty.pause",
		"signal.receive", "item.list", "item.reviewDue", "record.list", "receipt.list",
		"task.list", "task.targets", "task.take", "task.release", "task.forward", "task.decline", "task.file",
		"automation.approve", "automation.revoke", "automation.file", "aiva.ask",
	} {
		if _, ok := actions.Resolve(prefix+suffix, ""); ok || iam.KnowsPermission(prefix+suffix) {
			t.Fatalf("retired action %s is still available", suffix)
		}
	}
	if _, ok := actions.Resolve(advance, version); !ok {
		t.Fatalf("missing trusted worker action %s", advance)
	}
	if _, ok := actions.Resolve(prefix+"task.complete", version); !ok {
		t.Fatal("missing draft review authorization point")
	}
	for _, e := range catalog.Entries {
		d := e.Definition
		if d.Installation != "com.horizon.digitalemployees" || d.Application != "digitalemployees" {
			t.Errorf("%s has no digital employee installation guard", d.Key())
		}
		if d.Name == advance {
			if eligible(d) || !slices.Contains(d.Tags, "system-only") || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginEvent}) || iam.KnowsPermission(d.Name) || d.Permission != "" {
				t.Errorf("%s must be restricted to the trusted worker", d.Key())
			}
			continue
		}
		if d.Name == prefix+"task.complete" {
			if eligible(d) || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginCapability}) {
				t.Error("draft review completion must only be invoked by its parent capability")
			}
		} else if !eligible(d) || !d.AllowsOrigin(contracts.OriginHumanUI) || !d.AllowsOrigin(contracts.OriginAgent) || d.Approval != contracts.ApprovalAuto {
			t.Errorf("%s must be equally available through both management channels", d.Key())
		}
		if d.ReadOnly && !d.AllowsOrigin(contracts.OriginCapability) {
			t.Errorf("%s cannot be rechecked as a run's source", d.Key())
		}
		if d.Permission != "digitalEmployees:manage" || !iam.KnowsPermission(d.Name) {
			t.Errorf("%s must have a separately grantable management action", d.Key())
		}
	}
}
