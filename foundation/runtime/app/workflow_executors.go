package app

import (
	"fmt"

	"horizon/foundation/kernel/capability/registry"
	orchestration "horizon/foundation/kernel/workflow"
	"horizon/foundation/kernel/workflow/spec"
)

// resolveWorkflowExecutors runs after plugin and platform contributions have
// shipped their definitions into the deployment, including late Runtime entries.
func resolveWorkflowExecutors(entries []registry.Entry, registration Registration, engine *orchestration.Engine) error {
	owners := map[string]int{}
	for i, entry := range entries {
		if ref, owned := entry.Definition.WorkflowExecutorRef(); owned {
			if prior, duplicate := owners[ref]; duplicate {
				return fmt.Errorf("capability %s executor %s already belongs to %s", entry.Definition.Key(), ref, entries[prior].Definition.Key())
			}
			owners[ref] = i
		}
	}
	if len(owners) == 0 {
		return nil
	}
	definitions := map[string]spec.Definition{}
	for _, d := range registration.WorkflowDefinitions() {
		ref := d.Name + "@" + d.Version
		if _, duplicate := definitions[ref]; duplicate {
			return fmt.Errorf("duplicate workflow definition %s", ref)
		}
		definitions[ref] = d
	}
	var installations map[string]string
	if registration.Plugins != nil {
		installations = registration.Plugins.Catalog.WorkflowInstallations
	}
	for i := range entries {
		capability := &entries[i].Definition
		ref, owned := capability.WorkflowExecutorRef()
		if !owned {
			continue
		}
		d, exists := definitions[ref]
		if !exists {
			return fmt.Errorf("capability %s executor %s references an unregistered workflow", capability.Key(), ref)
		}
		if installations[ref] != capability.Installation {
			return fmt.Errorf("capability %s executor %s does not belong to installation %q", capability.Key(), ref, capability.Installation)
		}
		capability.WorkflowHash = d.Hash()
	}
	catalog := registry.New(entries)
	if err := catalog.Err(); err != nil {
		return err
	}
	return engine.ValidateOwnedCapabilities(catalog)
}
