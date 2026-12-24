package deployment

import (
	"horizon/applications/mail"
	"horizon/applications/projects"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/runtime/app"
	"slices"
	"strings"
	"testing"
)

func TestRegisteredBusinessCapabilitiesShareInvocationOrigins(t *testing.T) {
	for _, entry := range (app.CapabilityModules{Registration: Register(nil)}).Entries() {
		d := entry.Definition
		if slices.Contains(d.Tags, "manual-only") || slices.Contains(d.Tags, "runtime-tool-only") {
			t.Errorf("%s declares an entry-point-specific catalog tag", d.Name)
		}
		for _, origin := range []contracts.Origin{contracts.OriginAgent, contracts.OriginAPI, contracts.OriginWorkflow, contracts.OriginCapability} {
			if d.AllowsOrigin(contracts.OriginHumanUI) != d.AllowsOrigin(origin) && !slices.Contains(d.Tags, "internal-only") {
				t.Errorf("%s exposes different business actions through the page and %s", d.Name, origin)
			}
		}
	}
}

func fixture() ([]ar.ApplicationV2, []contracts.Entity, []contracts.Definition) {
	registration := Register(nil)
	entries := (app.CapabilityModules{Registration: registration}).Entries()
	defs := []contracts.Definition{}
	for _, entry := range entries {
		defs = append(defs, entry.Definition)
	}
	return []ar.ApplicationV2{mail.RuntimeApplication(), projects.RuntimeApplication()}, app.EntitiesWithRegistration(registration), defs
}

func TestRetiredApplicationsAbsentFromDeployment(t *testing.T) {
	registration := Register(nil)
	for _, source := range app.RuntimeContributions(registration) {
		if source.ID == "articles" || source.ID == "drive" || registration.RetiredInstallations[source.Source] {
			t.Fatalf("retired application in runtime catalog: %s", source.ID)
		}
	}
	for _, entry := range (app.CapabilityModules{Registration: registration}).Entries() {
		if strings.HasPrefix(entry.Definition.Name, "article.") || strings.HasPrefix(entry.Definition.Name, "drive.") {
			t.Fatalf("retired capability registered: %s", entry.Definition.Name)
		}
	}
	for _, workflow := range WorkflowDefinitions() {
		if strings.HasPrefix(workflow.Name, "article-") || strings.HasPrefix(workflow.Name, "drive-") {
			t.Fatalf("retired workflow registered: %s", workflow.Name)
		}
	}
	for _, d := range registration.Plugins.Catalog.Settings {
		if strings.HasPrefix(d.Key, "articles.") || strings.HasPrefix(d.Key, "drive.") {
			t.Fatalf("retired setting registered: %s", d.Key)
		}
	}
}

func TestAssembleUsesOnlyProtocolApplications(t *testing.T) {
	sources, entities, defs := fixture()
	apps, err := ar.Assemble(sources, entities, defs)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 {
		t.Fatal("second module missing")
	}
	for _, app := range apps {
		if app.Protocol == nil || app.SchemaVersion != "3.0" {
			t.Fatal(app.ID, app.SchemaVersion)
		}
		if len(app.Pages) != 0 || len(app.Providers) != 0 || len(app.Extensions) != 0 {
			t.Fatal("legacy execution fields remain", app.ID)
		}
		if app.MetadataVersion == "" {
			t.Fatal("metadata digest missing", app.ID)
		}
	}
}

func TestProtocolFormCommandsBindCapabilityContracts(t *testing.T) {
	sources, entities, defs := fixture()
	apps, err := ar.Assemble(sources, entities, defs)
	if err != nil {
		t.Fatal(err)
	}
	component, _ := ar.FindAIComponent(apps[1].Protocol.Pages[0].Root, "project-list")
	if component == nil {
		t.Fatal("project list missing")
	}
	forms := component.Props["forms"].(map[string]any)
	create := forms["create"].(map[string]any)["create"].(map[string]any)
	edit := forms["edit"].(map[string]any)["edit"].(map[string]any)
	if create["permission"] != "project.create" || edit["permission"] != "project.update" {
		t.Fatal(create, edit)
	}
	if create["inputSchema"] == "" || edit["inputSchema"] == "" {
		t.Fatal("capability input schema missing")
	}
	for _, mapping := range edit["input"].([]any) {
		if mapping.(map[string]any)["target"] == "id" {
			return
		}
	}
	t.Fatal("missing edit record binding")
}

func TestProtocolUpdateBindsRecordRevision(t *testing.T) {
	sources, entities, defs := fixture()
	apps, err := ar.Assemble(sources, entities, defs)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range apps[0].Protocol.Pages {
		table, _ := ar.FindAIComponent(page.Root, "mail-mailboxes")
		if table == nil {
			continue
		}
		for _, event := range table.Events {
			if event.Target != "mail.mailbox.update@1.0.0" {
				continue
			}
			for _, mapping := range event.Payload.Fields {
				if mapping.Target == "revision" && mapping.Value.Path == "event.revision" {
					return
				}
			}
		}
	}
	t.Fatal("mailbox update is missing its revision binding")
}

func TestProtocolInvokeEventsCarryCapabilityInputSchemas(t *testing.T) {
	sources, entities, defs := fixture()
	apps, err := ar.Assemble(sources, entities, defs)
	if err != nil {
		t.Fatal(err)
	}
	project := apps[1]
	var binding ar.EventBinding
	for _, page := range project.Protocol.Pages {
		if page.ID != "project.detail" {
			continue
		}
		members, _ := ar.FindAIComponent(page.Root, "project-members")
		if members == nil {
			t.Fatal("project members component missing")
		}
		for _, event := range members.Events {
			if event.Event == "addMember" {
				binding = event
			}
		}
	}
	if binding.InputSchema == "" || !strings.Contains(binding.InputSchema, `"projectId":{"type":"integer"`) {
		t.Fatal(binding.InputSchema)
	}
}

func TestCatalogRejectsUnsafeProtocolDefinitions(t *testing.T) {
	sources, entities, defs := fixture()
	cases := []struct {
		name   string
		mutate func([]ar.ApplicationV2) []ar.ApplicationV2
	}{
		{"missing protocol", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			a[0].Protocol = nil
			return a
		}},
		{"duplicate app", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			return append(a, a[0])
		}},
		{"unknown version", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			a[0].SchemaVersion = "2.3"
			return a
		}},
		{"unknown data provider", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			a[1].Protocol.Pages[0].Root.Layout.Data[0].Provider = "absent"
			return a
		}},
		{"unknown capability version", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			a[0].Protocol.Providers[0].Capability.Version = "99.0.0"
			return a
		}},
		{"unknown invoke target", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			members, _ := ar.FindAIComponent(a[1].Protocol.Pages[1].Root, "project-members")
			members.Events[0].Target = "project.member.add@99.0.0"
			return a
		}},
		{"unsafe event payload", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			members, _ := ar.FindAIComponent(a[1].Protocol.Pages[1].Root, "project-members")
			members.Events[0].Payload =
				ar.Expression{Kind: "path", Path: "event.__proto__.polluted"}
			return a
		}},
		{"unknown navigation target", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			table, _ := ar.FindAIComponent(a[1].Protocol.Pages[0].Root, "project-list")
			table.Events[0].Target = "missing.page"
			return a
		}},
		{"cycle", func(a []ar.ApplicationV2) []ar.ApplicationV2 {
			a[0].Dependencies = []string{"projects"}
			a[1].Dependencies = []string{"mail"}
			return a
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ar.Assemble(test.mutate(ar.Canonical(sources)), entities, defs); err == nil {
				t.Fatal("invalid contribution accepted")
			}
		})
	}
}
