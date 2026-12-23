package approval

import (
	"context"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
)

// ReferenceOptions also checks each resource's read permission and scope.
// Only the tree needs parent links. Never return unscoped parents or the IAM snapshot.
func referencesEntry(core *governance.Core) registry.Entry {
	option := contracts.Object(map[string]*contracts.Schema{
		"id": {Type: "integer"}, "parentId": {Type: "integer"}, "code": contracts.Text(), "label": contracts.Text(),
	}, "id", "code", "label")
	definition := templateDefinition("references", "Find approval routing references",
		contracts.Object(map[string]*contracts.Schema{
			"source": contracts.Enum("organizations", "departments", "accounts", "roles"),
			"search": contracts.Text(),
			"ids":    contracts.Array(contracts.Int(1, 1<<53-1), 0, 200),
		}, "source", "search", "ids"),
		contracts.Object(map[string]*contracts.Schema{
			"items": arrayOf(option),
		}, "items"))
	definition.Permission = "approval:design"
	return registry.Entry{Definition: definition, Handler: contracts.Handler{Execute: func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
		actor, err := designer(ctx, "references")
		if err != nil {
			return contracts.Output{}, err
		}
		var query struct {
			Source string
			Search string
			IDs    []int64
		}
		if err := contracts.Bind(in, &query); err != nil {
			return contracts.Output{}, err
		}
		// ReferenceOptions caps text search at 200 matches. For tree browsing,
		// project the entire authorized set so children never lose visible parents.
		if query.Source == "departments" && query.Search == "" && len(query.IDs) == 0 {
			if !actor.Can("identity.departments.read") {
				return contracts.Output{}, contracts.Problem("forbidden")
			}
			snapshot, err := core.Identity.Snapshot(ctx, nil)
			if err != nil {
				return contracts.Output{}, err
			}
			visible := make(map[int64]bool, len(snapshot.Departments))
			for _, d := range snapshot.Departments {
				if d.Status == "active" {
					visible[d.ID] = true
				}
			}
			items := make([]map[string]any, 0, len(visible))
			for _, d := range snapshot.Departments {
				if !visible[d.ID] {
					continue
				}
				item := map[string]any{"id": d.ID, "code": d.Code, "label": d.Name}
				if visible[d.ParentID] {
					item["parentId"] = d.ParentID
				}
				items = append(items, item)
			}
			return contracts.Output{Data: map[string]any{"items": items}}, nil
		}
		options, err := core.Identity.ReferenceOptions(ctx, query.Source, query.Search, query.IDs...)
		if err != nil {
			return contracts.Output{}, err
		}
		items := make([]map[string]any, 0, len(options))
		for _, ref := range options {
			items = append(items, map[string]any{"id": ref.ID, "code": ref.Code, "label": ref.Label})
		}
		return contracts.Output{Data: map[string]any{"items": items}}, nil
	}}}
}
