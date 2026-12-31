// Package deployment composes the deployment baseline from builtin plugins.
// The plugin manager owns capability, entity, application, permission and
// worker contributions; this package only constructs plugins and adapts the
// runtime registration.
package deployment

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"horizon/applications/aiusage"
	"horizon/applications/approval"
	"horizon/applications/attendance"
	"horizon/applications/digitalemployees"
	"horizon/applications/documents"
	"horizon/applications/example"
	"horizon/applications/hr"
	identityapp "horizon/applications/identity"
	"horizon/applications/knowledge"
	"horizon/applications/legacyhrm"
	"horizon/applications/mail"
	"horizon/applications/projects"
	"horizon/applications/wecom"
	wecomapproval "horizon/applications/wecom/approval"
	"horizon/deployment/generated"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
	workflow "horizon/foundation/kernel/workflow/spec"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/navigation"
	"horizon/foundation/system/notifications"
	"horizon/internal/repository/dbgen"
)

// Register composes the deployment from the builtin plugin catalog.
func Register(core *governance.Core) app.Registration {
	return WithPlugins(core, nil)
}

func notificationMailbox() mail.Application {
	return mail.Application{
		Installation: notifications.MailOwnerInstallation, Purpose: notifications.AnnouncementMailPurpose,
		Prefix: notifications.MailboxPrefix, Mode: "send", Platform: true,
	}
}

// WithPlugins builds the runtime registration around the plugin manager.
// Capability, entity, application and permission contributions all flow
// through the plugin catalog; the deployment only adds the platform module
// application and adapts plugin workers.
func WithPlugins(core *governance.Core, plugins *plugin.Manager) app.Registration {
	if core == nil {
		core = governance.New(nil, identity.New(nil, false), governance.Options{})
	}
	if plugins == nil {
		plugins = BuiltinPlugins(core)
	}
	// Keep old values and installation history intact. Only these removed
	// keys are excluded; unexpected keys still fail closed.
	core.RetiredSettings = map[string]bool{
		"articles.blockedWords": true, "drive.maxBytes": true,
		"drive.quotaBytes": true, "drive.blockedExtensions": true,
		"wecom.key": true, "wecom.revision": true, "wecom.timezone": true,
		"wecom.organizationIds": true, "wecom.accountUserids": true, "wecom.departmentIds": true,
		"wecom.callbackPath": true, "wecom.callbackToken": true, "wecom.encodingAESKey": true,
		"wecom.additionalConnections": true,
	}
	signIns, defaultSignIn := applicationSignIns(plugins)
	registration := app.Registration{
		RetiredInstallations: map[string]bool{"builtin:articles": true, "com.horizon.drive": true},
		ToolLabels:           generated.ToolLabels,
		Plugins:              plugins,
		Applications:         []ar.ApplicationV2{app.CapabilityRuntimeApplication()},
		SignInApplications:   signIns,
		DefaultSignIn:        defaultSignIn,
		Authentication:       identityapp.Authentication{IAM: core.Identity},
		// Registration assembles workflow definitions from the plugin catalog.
		// Graphs and Gateway hooks are supplied by deployment.
		Graphs:        PluginGraphs(plugins),
		AttachGateway: PluginGatewayHooks(plugins),
		Workers:       PluginWorkers(plugins),

		// Application-domain wiring for platform services; see the
		// Registration field docs. The names are deployment composition data.
		MemoryProjectAuthority: "project.get@1.0.0",
		AdditionalMenus: []navigation.PlatformMenu{
			{Key: "platform/capabilities", Route: "/capabilities", LabelKey: "capability:nav", Icon: "boxes", Permissions: []string{"example.record.list", "execution.plan.list"}, RequiresRuntimePage: true},
			{Key: "platform/orchestration", Route: "/orchestration", LabelKey: "orchestration:nav", Icon: "network", Permissions: []string{"orchestration.workflow.list"}},
		},
		MemoryEntityScopes: []app.MemoryEntityScope{{
			Resource: "example_record", Permission: "example.record.get", AggregateType: "example_record", Authority: "example.record.get@1.0.0",
		}},
	}
	// Configure application-owned mailbox capabilities and delivery together.
	// Offline catalogs use these same entries even when there is no database.
	var transport governance.MailTransport
	for _, instance := range plugins.Plugins() {
		if sender, ok := instance.(mail.Plugin); ok {
			if transport != nil {
				panic("multiple mail transports")
			}
			transport = sender
			registration.Entries = append(registration.Entries, sender.Module.ApplicationEntries(notificationMailbox())...)
		}
		if scope, ok := instance.(interface{ MemoryEntries() []registry.Entry }); ok {
			// Memory scopes use platform policy groups with application-owned
			// queries and authority. Runtime and offline tools share these entries.
			registration.Entries = append(registration.Entries, scope.MemoryEntries()...)
		}
	}
	core.MailTransport = transport
	if err := ValidatePageLayouts(app.RuntimeContributions(registration)); err != nil {
		panic(err)
	}
	return registration
}

// BuiltinPlugins constructs and registers every builtin application plugin.
func BuiltinPlugins(core *governance.Core) *plugin.Manager {
	enterprise := wecom.New(core)
	if err := core.Identity.ConfigureManagedLoginProviders(map[string]identity.ManagedLoginProvider{"wecom": wecom.Login{Plugin: enterprise}}); err != nil {
		panic(err)
	}
	directory := wecomapproval.Directory{Store: enterprise.Store}
	personnel := hr.New(core, directory, enterprise)
	personnel.ReminderMessenger = enterprise
	accounts := identityapp.NewDirectoryPlugin(core.Identity, core.Pool, enterprise)
	accounts.Employees = personnel
	approvals := approval.NewPlugin(core, directory)
	mailOptions, err := mail.OptionsFromEnv()
	if err != nil {
		panic(err)
	}
	exampleModule := example.New(core.Pool)
	legacyOwner := notificationMailbox()
	core.Identity.ConfigureTenantProvisioning([]string{identityapp.AccountProfileEntity, "organization"}, ProvisionIdentityTenant)
	core.Identity.ConfigureApplicationDirectoryReader(identityapp.ReadDirectoryStructure)
	core.Identity.ConfigureAccountProfileWriter(identityapp.StoreAccountProfile)
	manager := plugin.New(
		aiusage.Plugin{},
		enterprise, approvals, approval.SyncPlugin{Owner: approvals},
		digitalemployees.Plugin{Module: digitalemployees.New(core.Pool)},
		documents.Plugin{Core: core},
		accounts,
		personnel,
		legacyhrm.Plugin{Core: core},
		attendance.New(core, hr.AttendancePeople{}, enterprise),
		knowledge.Plugin{},
		projects.Plugin{Module: projects.New(core.Pool)},
		mail.Plugin{Module: mail.New(core, mailOptions), LegacyOwner: &legacyOwner},
		example.Plugin{Module: exampleModule},
	)
	if err := manager.Register(context.Background()); err != nil {
		panic(err)
	}
	if err := identity.New(nil, false).ConfigurePluginPermissions(manager.Catalog); err != nil {
		panic(err)
	}
	core.RegisterDefinitions(PluginSettings(manager)...)
	return manager
}

func applicationSignIns(manager *plugin.Manager) ([]app.SignInApplication, string) {
	var entries []app.SignInApplication
	var defaultID string
	for _, instance := range manager.Plugins() {
		entry := instance.Manifest().SignIn
		if entry == nil {
			continue
		}
		signIn := app.SignInApplication{ID: entry.ID, Namespace: entry.Namespace}
		if _, identityApplication := instance.(identityapp.Plugin); identityApplication {
			signIn.Aliases = []string{"administration"}
		}
		entries = append(entries, signIn)
		if entry.Default {
			if defaultID != "" {
				panic("multiple default application authentication entries")
			}
			defaultID = entry.ID
		}
	}
	return entries, defaultID
}

// PluginSettings converts plugin-declared configuration keys into the
// governance registry grammar. Keys, groups and defaults are manifest data.
func PluginSettings(manager *plugin.Manager) []governance.Definition {
	var definitions []governance.Definition
	for _, setting := range manager.Catalog.Settings {
		kind := setting.Kind
		// Plugin manifests spell the governance boolean type "bool".
		if kind == "bool" {
			kind = "boolean"
		}
		definitions = append(definitions, governance.Definition{
			ApplicationID: setting.ApplicationID, Installation: setting.Installation, InstallationVersion: setting.InstallationVersion,
			Key: setting.Key, Group: setting.Group, Kind: kind, Default: setting.Default,
			Scopes: setting.Scopes, Choices: setting.Choices,
			Sensitive: setting.Sensitive, Secret: setting.Secret, Min: setting.Min, Max: setting.Max, UI: setting.UI,
		})
	}
	return definitions
}

// PluginWorkers adapts plugin-declared workers to the runtime worker type.
// Workers run under the platform worker supervision with the gateway attached.
func PluginWorkers(manager *plugin.Manager) []app.Worker {
	var workers []app.Worker
	for _, instance := range manager.Plugins() {
		if source, ok := instance.(interface{ Workers() []app.Worker }); ok {
			workers = append(workers, source.Workers()...)
		}
	}
	return workers
}

// PluginGatewayHooks collects plugin hooks that need the assembled gateway,
// mirroring the worker adaptation above.
func PluginGatewayHooks(manager *plugin.Manager) []func(*gateway.Gateway) {
	var hooks []func(*gateway.Gateway)
	for _, instance := range manager.Plugins() {
		if source, ok := instance.(interface{ AttachGateway(*gateway.Gateway) }); ok {
			hooks = append(hooks, source.AttachGateway)
		}
	}
	return hooks
}

// PluginWorkflows returns the versioned definitions staged by plugin registration.
func PluginWorkflows(manager *plugin.Manager) []workflow.Definition {
	return append([]workflow.Definition(nil), manager.Catalog.Workflows...)
}

// PluginGraphs aggregates graph contracts contributed by plugins.
func PluginGraphs(manager *plugin.Manager) []workflow.GraphDefinition {
	var graphs []workflow.GraphDefinition
	for _, instance := range manager.Plugins() {
		if source, ok := instance.(interface {
			Graphs() []workflow.GraphDefinition
		}); ok {
			graphs = append(graphs, source.Graphs()...)
		}
	}
	return graphs
}

// WorkflowDefinitions is the shared deployment catalog for offline generators:
// plugin workflow assets plus the platform runtime designer.
func WorkflowDefinitions() []workflow.Definition {
	return Register(nil).WorkflowDefinitions()
}

// GraphDefinitions is the shared deployment graph catalog for offline tools.
func GraphDefinitions() []workflow.GraphDefinition { return Register(nil).Graphs }

// ValidateWorkflow checks offline candidates against the same registration as the workers.
func ValidateWorkflow(d workflow.Definition) error {
	registration := Register(nil)
	catalog := registry.New((app.CapabilityModules{Registration: registration}).Entries())
	if err := catalog.Err(); err != nil {
		return fmt.Errorf("capability registry: %w", err)
	}
	return d.ValidateWithGraphs(catalog, registration.Graphs)
}

// ProvisionIdentityTenant initializes the identity application's records within
// IAM's tenant provisioning transaction. The schema provisions the organization
// when the tenant row is inserted.
func ProvisionIdentityTenant(ctx context.Context, tx pgx.Tx, tenant string, accountID int64) error {
	account, err := dbgen.New(tx).IAMGetAuthorityAccount(ctx, dbgen.IAMGetAuthorityAccountParams{TenantID: tenant, ID: accountID})
	if err != nil {
		return err
	}
	return identityapp.StoreAccountProfile(ctx, tx, tenant, accountID, account.Username, "")
}
