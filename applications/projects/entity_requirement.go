package projects

import "horizon/foundation/kernel/capability/contracts"

// All four tables share the same scope. A revision only has meaning within
// its project and plan, including in links to an older item revision.
func requirementEntity(name, table, description string, fields ...contracts.Attribute) contracts.Entity {
	revisionColumn := "revision"
	if name == requirementManifest {
		revisionColumn = "workspace_revision"
	}
	return contracts.Entity{
		Name: name, Domain: "projects", Table: table, Description: description, Key: "id",
		Attributes: append([]contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "projectId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "planId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "revision", Column: revisionColumn, Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		}, fields...),
	}
}

func requirementManifestEntity() contracts.Entity {
	e := requirementEntity(requirementManifest, "project_requirement_manifests",
		"An immutable, ordered set of plan requirements saved by a member.",
		contracts.Attribute{Name: "schemaVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		contracts.Attribute{Name: "createdBy", Kind: contracts.AttributeSystem, Type: contracts.TypeReference, Required: true},
		contracts.Attribute{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
	)
	// Child records reach their project and plan through this manifest.
	// Their project_id and plan_id protect the scope of the composite key.
	e.Relations = []contracts.Relation{
		{Name: "project", Target: "project", Kind: "one", Via: "project_id", Required: true},
		{Name: "plan", Target: "project_plan", Kind: "one", Via: "plan_id", Required: true},
		{Name: "author", Target: "account", Kind: "one", Via: "created_by", Required: true},
		{Name: "items", Target: requirementEntry, Kind: "many", Via: "project_requirement_manifest_items"},
	}
	return e
}

func requirementItemEntity() contracts.Entity {
	e := requirementEntity(requirementItem, "project_requirement_item_revisions",
		"A typed requirement record including its outgoing links and Markdown description.",
		contracts.Attribute{Name: "kind", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
		contracts.Attribute{Name: "itemCode", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
		contracts.Attribute{Name: "title", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true, Sensitive: true},
		contracts.Attribute{Name: "displayVersion", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
		contracts.Attribute{Name: "descriptionMd", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true, Sensitive: true},
		contracts.Attribute{Name: "attributes", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Shape: "object", Required: true, Sensitive: true},
	)
	e.Relations = []contracts.Relation{{Name: "manifest", Target: requirementManifest, Kind: "one", Via: "revision", Required: true}}
	return e
}

func requirementEntryEntity() contracts.Entity {
	e := requirementEntity(requirementEntry, "project_requirement_manifest_items",
		"A manifest member pinning a single version of a typed record.",
		contracts.Attribute{Name: "kind", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
		contracts.Attribute{Name: "itemCode", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
		contracts.Attribute{Name: "itemRevision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		contracts.Attribute{Name: "position", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
	)
	e.Relations = []contracts.Relation{
		{Name: "manifest", Target: requirementManifest, Kind: "one", Via: "revision", Required: true},
		{Name: "item", Target: requirementItem, Kind: "one", Via: "item_revision", Required: true},
	}
	return e
}

func requirementBaselineEntity() contracts.Entity {
	e := requirementEntity(requirementBaseline, "project_requirement_baselines",
		"A member's confirmation of one exact plan revision.",
		contracts.Attribute{Name: "confirmedBy", Kind: contracts.AttributeSystem, Type: contracts.TypeReference, Required: true},
		contracts.Attribute{Name: "confirmedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
	)
	e.Relations = []contracts.Relation{
		{Name: "manifest", Target: requirementManifest, Kind: "one", Via: "revision", Required: true},
		{Name: "confirmer", Target: "account", Kind: "one", Via: "confirmed_by", Required: true},
	}
	return e
}
