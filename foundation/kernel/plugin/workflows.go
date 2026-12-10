package plugin

import (
	"fmt"

	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/workflow/spec"
)

func (c *Catalog) registerWorkflows(p Plugin, installation string, entries []registry.Entry) error {
	digests := map[string]string{}
	if source, ok := p.(interface{ Workflows() []spec.Definition }); ok {
		if c.WorkflowInstallations == nil {
			c.WorkflowInstallations = map[string]string{}
		}
		for _, definition := range source.Workflows() {
			ref := definition.Name + "@" + definition.Version
			if _, exists := c.WorkflowInstallations[ref]; exists {
				return fmt.Errorf("plugin %s declares duplicate workflow %s", p.Manifest().ID, ref)
			}
			digests[ref] = definition.Hash()
			c.Workflows = append(c.Workflows, definition)
			c.WorkflowInstallations[ref] = installation
		}
	}
	for i := range entries {
		d := &entries[i].Definition
		ref, owned := d.WorkflowExecutorRef()
		if !owned {
			continue
		}
		if digests[ref] == "" || d.Installation != installation {
			return fmt.Errorf("capability %s executor %s must reference a workflow from its own installation %s", d.Key(), ref, installation)
		}
		d.WorkflowHash = digests[ref]
	}
	return nil
}
