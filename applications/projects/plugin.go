package projects

import (
	"context"
	_ "embed"
	"sort"

	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
	workflow "horizon/foundation/kernel/workflow/spec"
	"horizon/foundation/system/governance"
)

//go:embed plugin.yaml
var manifestYAML []byte

// Plugin adapts the module's existing declarations without copying business logic.
type Plugin struct{ Module *Module }

func (p Plugin) Manifest() plugin.Manifest {
	manifest, err := plugin.ParseManifest(manifestYAML)
	if err != nil {
		panic(err)
	}
	return manifest
}
func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	entries := p.Module.Entries()
	r.Capabilities(entries)
	r.Entities(Entities())
	r.Applications(runtimeApplication("2.0.0"), runtimeApplication("2.0.1"), runtimeApplication("2.0.2"), runtimeApplication("2.0.3"), runtimeApplication("2.0.4"), runtimeApplication("2.0.5"), runtimeApplication("2.0.6"), runtimeApplication("2.0.7"), runtimeApplication("2.0.8"), runtimeApplication("2.0.9"), runtimeApplication("2.0.10"), RuntimeApplication())
	// Permission metadata is declarative manifest data; the registrar only
	// needs the event names the capability definitions produce.
	events := map[string]bool{}
	for _, entry := range entries {
		for _, event := range entry.Definition.SuccessEvents {
			events[event] = true
		}
	}
	eventNames := make([]string, 0, len(events))
	for name := range events {
		eventNames = append(eventNames, name)
	}
	sort.Strings(eventNames)
	r.Events(eventNames...)
	return nil
}

// MemoryEntries extends the platform memory policy groups, which are owned
// by the platform and cannot be redeclared by an application manifest.
func (p Plugin) MemoryEntries() []registry.Entry { return (Memory{p.Module}).Entries() }

func (p Plugin) Stop(context.Context) error { return nil }

// Workflows exposes the application's durable flow assets to the deployment
// aggregation, which collects them by optional interface.
func (p Plugin) Workflows() []workflow.Definition { return Workflows() }

func (p Plugin) AttachComponentAgent(generate func(context.Context, string, governance.AIModelUse, string, string) (string, error)) {
	p.Module.GenerateAgent = func(ctx context.Context, task, data string) (string, error) {
		return generate(ctx, "component:batch-import", governance.ModelProjectImport, task, data)
	}
}
