package app

import (
	"context"
	"slices"

	"horizon/foundation/ai/automation"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/harness"
	"horizon/foundation/ai/knowledge"
	"horizon/foundation/ai/usage"
	"horizon/foundation/integrations/mcp"
	"horizon/foundation/integrations/mcp/outbound"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	runtime "horizon/foundation/kernel/workflow"
	armodule "horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/dictionaries"
	"horizon/foundation/system/executionplans"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/memory"
	"horizon/foundation/system/navigation"
	"horizon/foundation/system/notifications"
	"horizon/foundation/system/orchestration"
	"horizon/foundation/system/settings"
)

// CapabilityModules is the shared composition root for runtime and offline
// checks. Each domain still owns its definitions; tools must not copy catalogs.
// Zero value builds declarations without opening a database or executing them.
type CapabilityModules struct {
	Tasks          *harness.TaskModule
	ExecutionPlans *executionplans.Module
	Runtime        *armodule.Module
	Automation     *automation.Module
	Registration   Registration
	Core           *governance.Core
	MCP            *mcp.Service
	OutboundMCP    *outbound.Service
	Orchestration  *runtime.Engine
	Documents      *knowledge.Store
	Knowledge      *knowledge.Service
	Memory         *memory.Module
	Navigation     *navigation.Module
	AgentTools     func(context.Context, []string) ([]contracts.Definition, error)
}

func (m CapabilityModules) Entries() []registry.Entry {
	if m.Core == nil {
		m.Core = governance.New(nil, identity.New(nil, false), governance.Options{})
	}
	if m.MCP == nil {
		m.MCP = mcp.New(m.Core.Pool, m.Core.Identity)
	}
	if m.Orchestration == nil {
		m.Orchestration = runtime.NewWithGraphs(m.Core, m.Registration.WorkflowDefinitions(), m.Registration.Graphs)
	}
	if m.Documents == nil {
		m.Documents = &knowledge.Store{Q: m.Core.Q, Core: m.Core}
	}
	if m.Knowledge == nil {
		m.Knowledge = &knowledge.Service{Store: m.Documents}
	}
	if m.Automation == nil {
		m.Automation = automation.New(m.Core.Pool)
	}
	fileService, _ := m.Core.Logos.(*files.Service)
	if fileService == nil {
		fileService = files.New(m.Core)
	}
	// Plugin-declared file purposes join the catalog before definitions build.
	if plugins := m.Registration.Plugins; plugins != nil && len(plugins.Catalog.FilePurposes) > 0 {
		fileService.RegisterPurposes(plugins.Catalog.FilePurposes...)
	}
	if m.ExecutionPlans == nil {
		m.ExecutionPlans = &executionplans.Module{Pool: m.Core.Pool}
	}
	m.ExecutionPlans.ValidateWorkflow = m.Orchestration.ValidatePlanWithQueries
	m.ExecutionPlans.ValidateGraph = m.Orchestration.ValidateGraphPlan
	m.ExecutionPlans.References = m.Orchestration.PlanReferences
	m.ExecutionPlans.Inspect = m.Orchestration.InspectPlanReference
	entries := m.ExecutionPlans.Entries()

	entries = append(entries, m.Registration.Entries...)
	entries = append(entries, m.Automation.Entries()...)
	if plugins := m.Registration.Plugins; plugins != nil {
		entries = append(entries, plugins.Catalog.Entries...)
	}
	entries = append(entries, (&orchestration.Module{Engine: m.Orchestration}).Entries()...)
	entries = append(entries, m.Core.Identity.Entries()...)
	entries = append(entries, settings.New(m.Core).Entries()...)
	entries = append(entries, configuration.Entries(m.Core, func(name, version string) (registry.Entry, bool) {
		for _, entry := range entries {
			if entry.Definition.Name == name && entry.Definition.Version == version {
				return entry, true
			}
		}
		return registry.Entry{}, false
	}, m.AgentTools, runtime.AgentSlots(m.Registration.WorkflowDefinitions(), m.Registration.Graphs))...)
	entries = append(entries, harness.Entries()...)
	if m.Tasks == nil {
		m.Tasks = &harness.TaskModule{Core: m.Core}
	}
	entries = append(entries, m.Tasks.Entries()...)
	entries = append(entries, usage.Entries(m.Core)...)
	entries = append(entries, dictionaries.New(m.Core).Entries()...)
	entries = append(entries, fileService.Entries()...)
	entries = append(entries, notifications.New(m.Core).Entries()...)
	if m.Navigation == nil {
		m.Navigation = navigation.New(m.Core.Pool)
	}
	if m.Runtime == nil {
		m.Runtime = &armodule.Module{}
	}
	m.Navigation.AttachRuntimeNavigation(m.Runtime.NavigationCatalogWith)
	m.Navigation.AdditionalMenus = m.Registration.AdditionalMenus
	if plugins := m.Registration.Plugins; plugins != nil {
		if err := m.Navigation.AttachPositions(plugins); err != nil {
			panic(err)
		}
	}
	entries = append(entries, m.Navigation.Entries()...)
	entries = append(entries, m.MCP.Entries()...)
	if m.OutboundMCP == nil {
		m.OutboundMCP = outbound.New(m.Core)
	}
	entries = append(entries, m.OutboundMCP.Entries()...)
	if m.Memory == nil {
		m.Memory = memory.New(m.Core.Pool)
	}
	entries = append(entries, m.Memory.Entries()...)
	entries = append(entries, m.Documents.Entries()...)
	entries = append(entries, m.Knowledge.Entries()...)
	entries = append(entries, m.Runtime.AIEntries()...)
	entries = append(entries, harness.ExcelParseEntry())
	definitions := []contracts.Definition{}
	for _, entry := range entries {
		definitions = append(definitions, entry.Definition)
	}
	sources := RuntimeContributions(m.Registration)
	applications, versions, err := ar.AssembleDeployment(sources, EntitiesWithRegistration(m.Registration), definitions)
	if err != nil {
		panic(err)
	}
	for i := range entries {
		switch entries[i].Definition.Domain {
		case "automation":
			entries[i].Definition.Installation = "builtin:automation"
			entries[i].Definition.Application = "automation"
		}
	}
	m.Runtime.Entities = EntitiesWithRegistration(m.Registration)
	m.Runtime.Applications = applications
	m.Runtime.Versions = versions
	m.Runtime.Pool = m.Core.Pool
	m.Runtime.Workflow = m.Orchestration
	m.Orchestration.AuthorizeDesign = m.Runtime.AuthorizeDesign
	// Base classification: foundation-owned packages plus plugin-declared
	// managed applications. The set stays deployment composition data.
	base := BaseApplicationPlugins()
	if plugins := m.Registration.Plugins; plugins != nil {
		m.Runtime.NativeTables = make(map[string]armodule.NativeTableProvider)
		for _, plugin := range plugins.Plugins() {
			if tables, ok := plugin.(armodule.NativeTableProvider); ok {
				m.Runtime.NativeTables[plugin.Manifest().ID] = tables
			}
		}
		for _, id := range plugins.Catalog.Managed {
			base[id] = true
		}
	}
	m.Runtime.BasePlugins = base
	m.Runtime.RetiredInstallations = m.Registration.RetiredInstallations
	m.Runtime.Definitions = map[string]contracts.Definition{}
	for _, entry := range entries {
		m.Runtime.Definitions[entry.Definition.Key()] = entry.Definition
	}
	if plugins := m.Registration.Plugins; plugins != nil {
		if err := m.Navigation.AttachWidgets(plugins, applications, m.Runtime.Definitions, m.Runtime.HomeSources); err != nil {
			panic(err)
		}
	}
	entries = append(entries, m.Runtime.Entries()...)
	if err = resolveWorkflowExecutors(entries, m.Registration, m.Orchestration); err != nil {
		panic(err)
	}
	m.ExecutionPlans.Definitions = map[string]contracts.Definition{}
	for i := range entries {
		d := &entries[i].Definition
		if words := m.Registration.ToolLabels[d.Key()]; len(words) != 0 {
			d.Discovery.Keywords = append(slices.Clip(d.Discovery.Keywords), words...)
		}
		if _, bindable := m.Runtime.Definitions[d.Key()]; bindable {
			// Use the same resolved workflow and search vocabulary as Gateway.
			m.Runtime.Definitions[d.Key()] = *d
		}
		m.ExecutionPlans.Definitions[d.Key()] = *d
	}
	return entries
}

// RuntimeContributions is shared by server assembly and the spec generator.
func RuntimeContributions(registration Registration) []ar.ApplicationV2 {
	contributions := []ar.ApplicationV2{
		automation.RuntimeApplication(),
		identity.SecurityRuntimeApplication(),
		identity.GovernanceRuntimeApplication(),
		identity.RuntimeProtocolApplication(), analyticsRuntimeApplication("1.0.0"), AnalyticsRuntimeApplication(),
		legacyAgentCollaborationApplication(), agentCollaborationVersion("1.0.1"), agentCollaborationVersion("1.0.2"), agentCollaborationVersion("1.0.3"), agentCollaborationVersion("1.0.4"), agentCollaborationVersion("1.0.5"), agentCollaborationApplication(),
		legacyPersonalPreferencesApplication(), personalPreferencesApplication(),
		legacySystemSettingsApplication(), systemSettingsApplication("1.0.1"), systemSettingsApplication("1.0.2"),
		systemSettingsApplication("1.0.3"), systemSettingsApplication("1.0.4"), systemSettingsApplication("1.0.5"),
		systemSettingsApplication("1.0.6"), systemSettingsApplication("1.0.7"), systemSettingsApplication("1.0.8"),
		aiUsageApplication(), legacyAISettingsApplication(), activeAISettingsApplication("1.0.1"), activeAISettingsApplication("1.0.2"), activeAISettingsApplication("1.0.3"),
		activeAISettingsApplication("1.0.4"), activeAISettingsApplication("1.0.5"), activeAISettingsApplication("1.0.6"), activeAISettingsApplication("1.0.7"), activeAISettingsApplication("1.0.8"),
		activeAISettingsApplication("1.0.9"), activeAISettingsApplication("1.0.10"),
	}
	contributions = append(contributions, registration.Applications...)
	if plugins := registration.Plugins; plugins != nil {
		contributions = append(contributions, plugins.Catalog.Applications...)
	}
	return contributions
}
