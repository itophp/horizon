package deployment

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"horizon/applications/mail"
	"horizon/applications/projects"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/navigation"
	"horizon/internal/accessreview"
)

func TestRegisteredBusinessCapabilitiesShareInvocationOrigins(t *testing.T) {
	// Handoff controls prove who is interacting. They cannot stand in for
	// any of the business actions being requested, approved or resumed.
	type handoffPolicy struct {
		origins  []contracts.Origin
		readOnly bool
	}
	handoffs := map[string]handoffPolicy{
		"ai.task.list@1.0.0":             {[]contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}, true},
		"ai.task.get@1.0.0":              {[]contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}, true},
		"ai.task.request@1.0.0":          {[]contracts.Origin{contracts.OriginAgent}, false},
		"ai.task.choose@1.0.0":           {[]contracts.Origin{contracts.OriginHumanUI}, false},
		"ai.task.cancel@1.0.0":           {[]contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}, false},
		"ai.task.selection.record@1.0.0": {[]contracts.Origin{contracts.OriginCapability}, false},
	}
	// Team progress and scheduling belong to the signed-in workbench.
	// The same owner can schedule, retry or cancel through either entry.
	teamControls := map[string]bool{
		"ai.team.get@1.0.0": true, "ai.team.cancel@1.0.0": false,
		"ai.job.start@1.0.0": false, "ai.job.get@1.0.0": true, "ai.job.list@1.0.0": true,
		"ai.job.retry@1.0.0": false, "ai.job.cancel@1.0.0": false,
	}
	// Authoring controls transport an intent or prove the original candidate.
	// Neither can be used to perform a business action or to publish a design.
	design := map[string]contracts.Origin{
		"application.runtime.definition.compile@1.0.0": contracts.OriginWorkflow,
		"application.runtime.definition.receipt@1.0.0": contracts.OriginHumanUI,
	}
	// Credential selection requires a browser session. Status projections
	// require the original MCP credential and never perform business actions.
	credentialReads := map[string]contracts.Origin{
		"mcp.capability.options@1.0.0": contracts.OriginHumanUI,
		"mcp.invocation.get@1.0.0":     contracts.OriginAgent,
		"mcp.invocation.list@1.0.0":    contracts.OriginAgent,
	}
	// Interactive business actions share the same origins. Workers are private.
	trialReads := map[string]bool{
		"digitalEmployee.agent.list@1.0.0": true, "digitalEmployee.source.list@1.0.0": true,
		"digitalEmployee.post.list@1.0.0": true, "digitalEmployee.post.get@1.0.0": true,
		"digitalEmployee.post.create@1.0.0": false, "digitalEmployee.post.save@1.0.0": false,
		"digitalEmployee.post.enable@1.0.0": false, "digitalEmployee.post.pause@1.0.0": false,
		"digitalEmployee.post.remove@1.0.0": false, "digitalEmployee.run.list@1.0.0": true,
		"digitalEmployee.run.get@1.0.0": true, "digitalEmployee.run.start@1.0.0": false,
		"digitalEmployee.run.advance@1.0.0": false, "digitalEmployee.draft.get@1.0.0": true,
		"digitalEmployee.draft.review@1.0.0": false, "digitalEmployee.task.complete@1.0.0": false,
	}
	columnDraftSeen := false
	for _, entry := range (app.CapabilityModules{Registration: Register(nil)}).Entries() {
		d := entry.Definition
		protocol := accessreview.InteractionOrigin(d.Key())
		if d.IsInteractionProtocol() != (protocol != "") || slices.Contains(d.Tags, contracts.TagInteractionProtocol) != (protocol != "") ||
			(protocol != "" && !slices.Equal(d.AllowedOrigins, []contracts.Origin{protocol})) {
			t.Errorf("wrong interaction protocol or source: %s", d.Key())
		}
		if slices.Contains(d.Tags, "manual-only") || slices.Contains(d.Tags, "runtime-tool-only") {
			t.Errorf("%s declares an entry-point-specific catalog tag", d.Name)
		}
		if strings.HasPrefix(d.Name, "digitalEmployee.") {
			read, ok := trialReads[d.Key()]
			layer := contracts.LayerAtomic
			origins := []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
			// Historical access rechecks the source through a nested Gateway
			// invocation. Only the pinned reads also accept that origin.
			if read {
				origins = append(origins, contracts.OriginCapability)
			}
			switch d.Name {
			case "digitalEmployee.draft.review":
				layer = contracts.LayerOrchestration
			case "digitalEmployee.task.complete":
				origins = []contracts.Origin{contracts.OriginCapability}
			}
			if !ok || d.Application != "digitalemployees" || d.Installation != "com.horizon.digitalemployees" ||
				d.ReadOnly != read || d.Idempotency.Required == read || d.MachineCallable || d.Layer != layer {
				t.Errorf("unexpected digital employee action %s", d.Key())
			}
			delete(trialReads, d.Key())
			if d.Key() == "digitalEmployee.run.advance@1.0.0" {
				if !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginEvent}) ||
					!slices.Contains(d.Tags, "system-only") || d.Authority() != "" || d.AuthorizationMode() != "" {
					t.Errorf("expected system-only timer %s", d.Key())
				}
			} else if !slices.Equal(d.AllowedOrigins, origins) ||
				d.Permission != "digitalEmployees:manage" || d.Authority() != d.Name ||
				d.AuthorizationMode() != contracts.AuthorizationAuthorized || slices.Contains(d.Tags, "system-only") || slices.Contains(d.Tags, "internal-only") {
				t.Errorf("unexpected digital employee management policy %s", d.Key())
			}
			continue
		}
		if origin, ok := credentialReads[d.Key()]; ok || slices.Contains(d.Tags, contracts.TagRemoteMCPRequired) {
			origins := []contracts.Origin{origin}
			if origin == contracts.OriginHumanUI {
				origins = append(origins, contracts.OriginAgent)
			}
			if !ok || !slices.Equal(d.AllowedOrigins, origins) ||
				slices.Contains(d.Tags, contracts.TagSessionRequired) != (origin == contracts.OriginHumanUI) ||
				slices.Contains(d.Tags, contracts.TagRemoteMCPRequired) != (origin == contracts.OriginAgent) ||
				d.AuthorizationMode() != contracts.AuthorizationAuthenticated || !d.ReadOnly || !d.TransientResult ||
				d.Layer != contracts.LayerAtomic || d.Idempotency.Required || len(d.SuccessEvents) != 0 || len(d.Writes) != 0 {
				t.Errorf("unexpected credential projection policy for %s", d.Key())
			}
			delete(credentialReads, d.Key())
			continue
		}
		if origin, ok := design[d.Key()]; ok || slices.Contains(d.Tags, contracts.ExplicitGrantTag) {
			tags := []string{contracts.ExplicitGrantTag}
			origins := []contracts.Origin{origin}
			if origin == contracts.OriginHumanUI {
				origins = append(origins, contracts.OriginAgent)
			}
			if !ok || !slices.Equal(d.AllowedOrigins, origins) ||
				!slices.Equal(d.Tags, tags) || d.Permission != "applications:design" ||
				d.Authority() != d.Name || !d.ReadOnly || !d.TransientResult || d.Layer != contracts.LayerAtomic ||
				d.Idempotency.Required || len(d.SuccessEvents) != 0 {
				t.Errorf("unreviewed or changed authoring control %s", d.Key())
			}
			delete(design, d.Key())
			continue
		}
		if strings.HasPrefix(d.Name, "ai.job.") || strings.HasPrefix(d.Name, "ai.team.") {
			read, ok := teamControls[d.Key()]
			origins := []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
			tags := []string{contracts.TagSessionRequired, contracts.OrganizationScopedTag, contracts.TagAssistantRequired}
			if !ok || !slices.Equal(d.AllowedOrigins, origins) ||
				d.ReadOnly != read || d.TransientResult != read || d.Idempotency.Required == read ||
				!slices.Equal(d.Tags, tags) {
				t.Errorf("unexpected team control policy for %s", d.Key())
			}
			delete(teamControls, d.Key())
			continue
		}
		if strings.HasPrefix(d.Name, "ai.task.") {
			want, ok := handoffs[d.Key()]
			if !ok {
				t.Errorf("unreviewed or duplicate handoff control %s", d.Key())
				continue
			}
			delete(handoffs, d.Key())
			internal := d.Name == "ai.task.selection.record"
			if !slices.Equal(d.AllowedOrigins, want.origins) || d.ReadOnly != want.readOnly ||
				d.TransientResult != want.readOnly || d.Idempotency.Required == want.readOnly ||
				!slices.Contains(d.Tags, contracts.TagAssistantRequired) ||
				!slices.Contains(d.Tags, contracts.OrganizationScopedTag) ||
				slices.Contains(d.Tags, contracts.TagSessionRequired) == want.readOnly ||
				slices.Contains(d.Tags, "internal-only") != internal ||
				(internal && !slices.Contains(d.Tags, "parent:ai.task.choose@1.0.0")) {
				t.Errorf("unexpected handoff policy for %s", d.Key())
			}
			continue
		}
		// A suggestion drafts form values for the current table editor. Saving
		// and generating columns remain separate business capabilities.
		if d.Key() == "application.runtime.tableColumns.suggest@1.0.0" {
			if columnDraftSeen || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}) ||
				d.AuthorizationMode() != contracts.AuthorizationAuthenticated || !d.ReadOnly || !d.TransientResult ||
				d.Layer != contracts.LayerOrchestration || d.Kind != contracts.KindExternal ||
				d.Idempotency.Required || len(d.SuccessEvents) != 0 || len(d.Writes) != 0 {
				t.Errorf("unexpected column draft policy for %s", d.Key())
			}
			columnDraftSeen = true
			continue
		}
		if strings.HasPrefix(d.Name, "navigation.home.") {
			read, known := map[string]bool{
				"navigation.home.read@1.0.0": true, "navigation.home.widget@1.0.0": true,
				"navigation.home.propose@1.0.0": true, "navigation.home.save@1.0.0": false,
			}[d.Key()]
			if !known || d.Authority() != "" || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}) ||
				!slices.Contains(d.Tags, contracts.TagSessionRequired) || !slices.Contains(d.Tags, contracts.OrganizationScopedTag) ||
				slices.Contains(d.Tags, contracts.TagAssistantRequired) != (d.Name == "navigation.home.propose") ||
				d.ReadOnly != read || d.TransientResult != read || d.Idempotency.Required == read {
				t.Errorf("unexpected personal home policy for %s", d.Key())
			}
			continue
		}
		// The signed-in console's route index is a UI bootstrap projection.
		// The management capability of the same name still follows the shared contract.
		if d.Name == "navigation.menu.read" && (d.Version == navigation.BootstrapVersion || d.Version == "2.0.0") {
			if d.Authority() != "" || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}) {
				t.Errorf("unexpected bootstrap policy for %s", d.Key())
			}
			continue
		}
		if d.Key() == "navigation.menu.order@2.0.0" || d.Key() == "navigation.menu.visit@1.0.0" {
			edit := d.Name == "navigation.menu.order"
			if !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}) || d.ReadOnly || !d.Idempotency.Required ||
				edit && d.Authority() != d.Name || !edit && (d.Authority() != "" || !slices.Contains(d.Tags, contracts.TagSessionRequired)) {
				t.Errorf("unexpected navigation write policy for %s", d.Key())
			}
			continue
		}
		for _, origin := range []contracts.Origin{contracts.OriginAgent, contracts.OriginAPI, contracts.OriginWorkflow, contracts.OriginCapability} {
			if d.AllowsOrigin(contracts.OriginHumanUI) != d.AllowsOrigin(origin) && !slices.Contains(d.Tags, "internal-only") {
				t.Errorf("%s exposes different business actions through the page and %s", d.Name, origin)
			}
		}
	}
	if !columnDraftSeen {
		t.Error("missing table column draft capability")
	}
	for ref := range trialReads {
		t.Errorf("missing digital employee trial capability %s", ref)
	}
	for ref := range teamControls {
		t.Errorf("missing team control %s", ref)
	}
	for ref := range credentialReads {
		t.Errorf("missing credential projection %s", ref)
	}
	for ref := range handoffs {
		t.Errorf("missing handoff control %s", ref)
	}
	for ref := range design {
		t.Errorf("missing design control %s", ref)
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

// Every adapter must be able to publish the declared input, including pinned
// versions and recursive runtime filters that are absent from default examples.
func TestCapabilitySchemasReachToolAdapters(t *testing.T) {
	for _, e := range (app.CapabilityModules{Registration: Register(nil)}).Entries() {
		d := e.Definition
		if d.Input == nil || d.Output == nil {
			t.Errorf("missing input or output schema for %s", d.Key())
			continue
		}
		for _, schema := range []*contracts.Schema{d.Input, d.Output} {
			raw, err := json.Marshal(schema)
			if err != nil || strings.Contains(string(raw), `"type":""`) {
				t.Errorf("invalid schema for %s: %v", d.Key(), err)
			}
		}
		model := d.Input.ModelInput()
		document, err := model.Document()
		if err != nil {
			t.Fatalf("%s: %v", d.Key(), err)
		}
		normalized := func(v any) any {
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			var result any
			if err = json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			return result
		}
		if !reflect.DeepEqual(normalized(model), normalized(document)) {
			t.Errorf("Eino cannot represent %s input", d.Key())
		}
	}
}
