package transport

import (
	"context"
	"fmt"
	assistantservice "horizon/foundation/ai/assistant"
	"horizon/foundation/ai/automation"
	"horizon/foundation/ai/harness"
	"horizon/foundation/ai/knowledge"
	"horizon/foundation/ai/triggers"
	genai "horizon/foundation/gen/ai"
	genassistant "horizon/foundation/gen/assistant"
	genbranding "horizon/foundation/gen/branding"
	gencapability "horizon/foundation/gen/capability"
	aihttp "horizon/foundation/gen/http/ai/server"
	assistanthttp "horizon/foundation/gen/http/assistant/server"
	brandinghttp "horizon/foundation/gen/http/branding/server"
	capabilityhttp "horizon/foundation/gen/http/capability/server"
	"horizon/foundation/integrations/mcp"
	"horizon/foundation/integrations/mcp/outbound"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/executionplan"
	"horizon/foundation/kernel/outbox"
	orchestrationruntime "horizon/foundation/kernel/workflow"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/applicationruntime"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	memorysystem "horizon/foundation/system/memory"
	"horizon/foundation/system/navigation"
	"horizon/internal/repository/dbgen"
	"net/http"
	"strings"
	"sync"

	goahttp "goa.design/goa/v3/http"
)

// mountGovernance wires the capability platform and returns the background
// starter (outbox relay and AI trigger engine). Every business module now
// contributes capability entries instead of its own HTTP endpoints.
func mountGovernance(mux goahttp.Muxer, core *governance.Core, registration app.Registration, observer *memorysystem.Observer, onError func(context.Context, http.ResponseWriter, error)) func(context.Context) {
	core.Identity.Policies = core

	f, _ := core.Logos.(*files.Service)
	if f == nil {
		f = files.New(core)
	}
	brandinghttp.Mount(mux, brandinghttp.New(genbranding.NewEndpoints(brandingProjection{inner: &files.Branding{Files: f}}), mux, goahttp.RequestDecoder, goahttp.ResponseEncoder, onError, formatProblem))

	// The MCP protocol endpoint is not a business command: it authenticates a
	// token and then invokes capabilities like any other adapter.
	mcpService := mcp.New(core.Pool, core.Identity)
	outboundMCP := outbound.New(core)
	for _, method := range []string{"GET", "POST", "DELETE"} {
		mux.Handle(method, "/mcp", mcpService.Handler(core).ServeHTTP)
	}

	documents := &knowledge.Store{Q: core.Q, Core: core}
	knowledgeService := &knowledge.Service{Store: documents}
	runs := harness.NewStore(core.Pool)
	auditStore := audit.NewStore(core.Pool)
	approvals := approval.NewStore(core.Pool)
	hub := eventhub.NewHub()
	hub.Subscribe(documents.CleanUpdatedDocument)
	events := eventhub.NewStore(core.Pool)

	orchestrator := orchestrationruntime.NewWithGraphs(core, registration.WorkflowDefinitions(), registration.Graphs)
	orchestrator.Observations = observer
	memoryModule := memorysystem.New(core.Pool)
	memoryModule.AttachIdentity(core.Identity)
	plugins := registration.Plugins
	if plugins != nil {
		if err := core.Identity.ConfigurePluginPermissions(plugins.Catalog); err != nil {
			panic(err)
		}
	}
	runtimeModule := &applicationruntime.Module{}
	if core.Options.RuntimeDevelopment {
		runtimeModule.DevelopmentTenant = identity.InteractiveTenant(identity.WithInteractiveTenant(context.Background(), core.Options.PublicWorkspace))
	}
	automationModule := &automation.Module{Pool: core.Pool, Core: core}
	navigationModule := navigation.New(core.Pool)
	var dispatcher *gateway.Gateway
	agentTools := func(ctx context.Context, refs []string) ([]contracts.Definition, error) {
		if refs == nil {
			return dispatcher.AgentDefinitions(ctx)
		}
		return dispatcher.AgentDefinitionsFor(ctx, refs)
	}
	tasks := &harness.TaskModule{Core: core}
	entries := (app.CapabilityModules{Tasks: tasks, Runtime: runtimeModule, Automation: automationModule, Registration: registration, Core: core, MCP: mcpService, OutboundMCP: outboundMCP, Orchestration: orchestrator, Documents: documents, Knowledge: knowledgeService, Memory: memoryModule, Navigation: navigationModule, AgentTools: agentTools}).Entries()
	catalog := registry.New(entries)
	if err := catalog.Err(); err != nil {
		panic("capability catalog is invalid: " + err.Error())
	}
	catalog.RegisterEntities(app.EntitiesWithRegistration(registration))
	if err := catalog.Err(); err != nil {
		panic("invalid entity declarations: " + strings.Join(catalog.EntityProblems(), "; "))
	}
	core.Identity.BindAuthorizationCatalog(catalog)
	for resource, provider := range registration.ResourceAttributes {
		if err := core.Identity.RegisterResourceAttributeProvider(resource, provider); err != nil {
			panic("invalid authorization resource attribute registration: " + resource)
		}
	}

	for _, definition := range catalog.All() {
		if err := executionplan.Seed(context.Background(), dbgen.New(core.Pool), definition); err != nil {
			panic(fmt.Errorf("initialize execution plan for %s: %w", definition.Key(), err))
		}
	}
	dispatcher = gateway.New(gateway.Options{
		Registry: catalog, Identity: core.Identity, Pool: core.Pool, RuntimeCheck: runtimeModule.ValidateInvocation,
		DevelopmentCompatible: runtimeModule.DevelopmentCompatible,
		Approvals:             approvals, ApprovalCipher: core, Audit: auditStore, Events: events, Observations: observer,
	})
	automationModule.Gateway = dispatcher
	for _, attach := range registration.AttachGateway {
		attach(dispatcher)
	}
	for _, scope := range registration.MemoryEntityScopes {
		resource, permission, aggregate := scope.Resource, scope.Permission, scope.AggregateType
		name, version := splitCapabilityReference(scope.Authority)
		memoryModule.AttachEntityScope(memorysystem.EntityScope{Resource: resource, Permission: permission, AggregateType: aggregate,
			Authorize: func(ctx context.Context, id int64) error {
				result, err := dispatcher.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: contracts.Input{"id": id}, Origin: contracts.OriginCapability})
				if err != nil {
					return err
				}
				if result.Status != contracts.StatusSucceeded {
					if result.ErrorCode == "" {
						return contracts.Problem("unavailable")
					}
					return result.Problem()
				}
				return nil
			}})
	}

	core.Identity.AttachAnalyticsGateway(func(ctx context.Context, name, version string, input contracts.Input) (*contracts.Result, error) {
		return dispatcher.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input})
	})
	runtimeModule.Invoke = func(ctx context.Context, name, version string, input contracts.Input, key string) (*contracts.Result, error) {
		return dispatcher.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input, IdempotencyKey: key})
	}
	if plugins != nil {
		core.Identity.AttachBindingProviders(plugins.Catalog.IdentityTypes, runtimeModule.Invoke)
		hub.Subscribe(core.Identity.RevokeBindingsForEvent)
	}
	if err := runtimeModule.Reconcile(context.Background(), dispatcher); err != nil {
		panic(err)
	}
	memoryModule.AttachGateway(dispatcher)
	navigationModule.AttachGateway(dispatcher)
	assistantService := assistantservice.New(core)
	navigationModule.GenerateProposal = assistantService.ProposeHome
	if err := orchestrator.Attach(dispatcher, catalog); err != nil {
		panic(fmt.Sprintf("invalid workflow definitions: %v", err))
	}
	if plugins != nil {
		plugins.AttachCapabilities(runtimeModule.Invoke)
		// Plugins that compose orchestration capabilities attach the gateway
		// through the same optional interface the modules use.
		for _, plugin := range plugins.Plugins() {
			if attacher, ok := plugin.(interface{ AttachGateway(*gateway.Gateway) }); ok {
				attacher.AttachGateway(dispatcher)
			}
		}
	}
	mcpService.AttachGateway(dispatcher)
	tasks.Catalog, tasks.Gateway = catalog, dispatcher
	core.Identity.SetTaskCompletion(tasks.Complete)
	agentService := harness.New(core, catalog, dispatcher, runs, auditStore, documents)
	tasks.Service = agentService
	agentService.ToolProvider = outbound.AgentTools
	if registration.MemoryProjectAuthority != "" {
		name, version := splitCapabilityReference(registration.MemoryProjectAuthority)
		if entry, ok := catalog.Resolve(name, version); ok {
			agentService.MemoryProjectEntity = entry.Definition.Entity
		}
	}
	agentService.MemoryMemberships = memoryModule.RecallMemberships
	agentService.MemoryEntityPermissions = map[string]string{}
	for _, scope := range registration.MemoryEntityScopes {
		agentService.MemoryEntityPermissions[scope.Resource] = scope.Permission
	}
	runtimeModule.AgentTools = dispatcher.AgentDefinitionsFor
	runtimeModule.ResolveAgent = agentService.ResolveConfiguredAgent
	runtimeModule.GenerateAgent = agentService.GenerateRuntimeAgent
	if plugins != nil {
		for _, plugin := range plugins.Plugins() {
			if consumer, ok := plugin.(interface {
				AttachComponentAgent(func(context.Context, string, governance.AIModelUse, string, string) (string, error))
			}); ok {
				consumer.AttachComponentAgent(agentService.GenerateComponent)
			}
		}
	}
	orchestrator.AgentModel = agentService.WorkflowModel
	engine := triggers.NewEngine(triggers.NewStore(core.Pool), hub, agentService, core.Identity)
	relay := outbox.NewRelay(core.Pool, hub)
	var deliveries *triggers.Queue
	if registration.Delivery != nil {
		queue, err := triggers.NewQueue(*registration.Delivery, core.Pool, core.Identity, agentService, documents)
		if err != nil {
			panic(err)
		}
		deliveries = queue
		hub.Subscribe(queue.Wake)
		relay = outbox.NewDurableRelay(core.Pool, hub, triggers.Registrar{})
	}
	memoryConsumer := memorysystem.NewConsumer(core.Pool)

	capabilityhttp.Mount(mux, capabilityhttp.New(gencapability.NewEndpoints(newCapability(dispatcher, catalog)), mux, goahttp.RequestDecoder, goahttp.ResponseEncoder, onError, formatProblem))
	aihttp.Mount(mux, aihttp.New(genai.NewEndpoints(newAI(agentService)), mux, goahttp.RequestDecoder, goahttp.ResponseEncoder, onError, formatProblem))
	assistanthttp.Mount(mux, assistanthttp.New(genassistant.NewEndpoints(newAssistant(assistantService, agentService, dispatcher)), mux, goahttp.RequestDecoder, goahttp.ResponseEncoder, onError, formatProblem))

	workers := append(app.PlatformWorkers(core, hub), registration.Workers...)
	var once sync.Once
	return func(ctx context.Context) {
		once.Do(func() {
			engine.Start(ctx)
			if deliveries != nil {
				deliveries.Run(ctx)
			}
			for _, worker := range workers {
				go worker(ctx, dispatcher, agentService)
			}
			go agentService.RunTaskResumptions(ctx)
			go agentService.RunTeamJobs(ctx)
			go orchestrator.Run(ctx)
			go relay.Run(ctx)
			go core.Identity.RunBindingReconciliation(ctx)
			go core.Identity.RunAccessReviews(ctx, func(ctx context.Context, name, version string, input contracts.Input, key string) (*contracts.Result, error) {
				return dispatcher.Invoke(ctx, gateway.Request{Name: name, Version: version, Input: input, IdempotencyKey: key, Origin: contracts.OriginEvent})
			})
			go memoryConsumer.Run(ctx)
		})
	}
}

// brandingProjection adapts the domain branding projection to the public Goa
// contract. The conversion is the only place the public endpoint touches the
// module types; no business rule lives here.
type brandingProjection struct{ inner *files.Branding }

func (b brandingProjection) Get(ctx context.Context) (*genbranding.EffectiveConfiguration, error) {
	res, err := b.inner.Get(ctx)
	if err != nil {
		return nil, err
	}
	entries := make([]*genbranding.ConfigEntry, 0, len(res.Entries))
	for _, entry := range res.Entries {
		entries = append(entries, &genbranding.ConfigEntry{
			Key: entry.Key, Value: entry.Value, Source: entry.Source,
			Overridden: entry.Overridden, Configured: entry.Configured,
		})
	}
	return &genbranding.EffectiveConfiguration{Entries: entries, Revision: res.Revision}, nil
}

func (b brandingProjection) Logo(ctx context.Context) (*genbranding.FileContent, error) {
	res, err := b.inner.Logo(ctx)
	if err != nil {
		return nil, err
	}
	return &genbranding.FileContent{Name: res.Name, Mime: res.Mime, Content: res.Content}, nil
}

// splitCapabilityReference parses a "name@version" deployment reference.
func splitCapabilityReference(reference string) (string, string) {
	if at := strings.LastIndex(reference, "@"); at > 0 {
		return reference[:at], reference[at+1:]
	}
	return reference, "1.0.0"
}
