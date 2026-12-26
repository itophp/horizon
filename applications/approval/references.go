package approval

import (
	"context"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen/approvaldb"
)

// Only full-scope template actions may resolve tenant organizations and members
// outside the IAM directory scope. The caller's input never supplies the grant.
func templateReferences(ctx context.Context, core *governance.Core, authority, source, search string, ids []int64) ([]identity.ReferenceOption, error) {
	if authority != "" && (source == "organizations" || source == "accounts") {
		actor, scope, err := core.Identity.Authorize(ctx, authority, false)
		if err != nil {
			return nil, err
		}
		// The same lookup also supplies labels to non-designers on My requests.
		// A purpose parameter alone must not expand their directory access.
		if scope.All && (actor.Can("approval.template.create") || actor.Can("approval.template.update") || actor.Can(publishAction)) {
			rows, err := approvaldb.New(core.Pool).TemplateReferences(ctx, approvaldb.TemplateReferencesParams{
				TenantID: actor.TenantID, Source: source, Search: search, Ids: ids,
			})
			if err != nil {
				return nil, err
			}
			options := make([]identity.ReferenceOption, len(rows))
			for i, row := range rows {
				options[i] = identity.ReferenceOption{ID: row.ID, Code: row.Code, Label: row.Label}
			}
			return options, nil
		}
	}
	return core.Identity.ReferenceOptions(ctx, source, search, ids...)
}

// Only the tree needs parent links. Never return unscoped parents or the IAM snapshot.
func referencesEntry(core *governance.Core) registry.Entry {
	option := contracts.Object(map[string]*contracts.Schema{
		"id": {Type: "integer"}, "parentId": {Type: "integer"}, "code": contracts.Text(), "label": contracts.Text(),
	}, "id", "code", "label")
	definition := templateDefinition("references", "Find approval routing references",
		contracts.Object(map[string]*contracts.Schema{
			"source":  contracts.Enum("organizations", "departments", "accounts", "roles"),
			"purpose": contracts.Enum("design"),
			"search":  contracts.Text(),
			"ids":     contracts.Array(contracts.Int(1, 1<<53-1), 0, 200),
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
			Source  string
			Purpose string
			Search  string
			IDs     []int64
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
		authority := ""
		if query.Purpose == "design" {
			authority = definition.Name
		}
		options, err := templateReferences(ctx, core, authority, query.Source, query.Search, query.IDs)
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
