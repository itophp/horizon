package identityapp

import ar "horizon/foundation/kernel/applicationruntime"

func AccountsRuntimeApplication() ar.ApplicationV2 {
	accounts := ar.Provider{
		ID: "protocol.accounts", Capability: ar.Ref("identity.accounts.admin.read"),
		KeyField: "id", LabelField: "fullName", Pagination: "none", Tags: []string{"identity"},
	}
	organizations := ar.Provider{
		ID: "protocol.organization.options", Capability: ar.Ref("identity.organizations.read"),
		ResultPath: "items", KeyField: "id", LabelField: "name", Pagination: "none", Tags: []string{"identity"},
	}
	departments := ar.Provider{
		ID: "protocol.department.options", Capability: ar.Ref("identity.departments.read"),
		ResultPath: "items", KeyField: "id", LabelField: "name", Pagination: "none", Tags: []string{"identity"},
	}
	roles := ar.Provider{
		ID: "protocol.role.options", Capability: ar.Ref("identity.roles.read"),
		ResultPath: "items", KeyField: "id", LabelField: "name", Pagination: "none", Tags: []string{"identity"},
	}
	form := accountRuntimeForm()
	accessForm := accountAccessRuntimeForm()
	protocol := &ar.ApplicationV3{
		SchemaVersion: "3.0", ID: "accounts", Version: runtimeVersion, Source: installation,
		RuntimeCompatibility: "3.0", LabelKey: "admin:accounts.title", Permission: "identity.accounts.admin.read", Route: "/accounts",
		Pages: []ar.PageV3{{
			SchemaVersion: "3.0", ID: "accounts.console", Route: "/accounts",
			TitleKey: "admin:accounts.title", SubtitleKey: "admin:accounts.subtitle", Permission: "identity.accounts.admin.read",
			Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
				ID: "accounts-root", Kind: "stack", Props: ar.LayoutProps{Gap: "20px", Width: "full"},
				Data: []ar.DataSpec{{ID: "directory", Provider: accounts.ID}},
				Children: []ar.Node{
					{Type: "layout", Layout: &ar.LayoutSpec{
						ID: "accounts-heading", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)"},
						Children: []ar.Node{{Type: "component", Component: &ar.ComponentSpec{
							ID: "heading", Kind: "page-heading", Version: "1.0",
							Props: map[string]any{"titleKey": "admin:accounts.title", "subtitleKey": "admin:accounts.subtitle", "actions": []map[string]any{wecomSyncLink("members"), {"labelKey": "admin:accounts.create", "icon": "plus", "permission": "identity.account.create", "dialog": "create"}}},
						}}},
					}},
					{Type: "layout", Layout: &ar.LayoutSpec{
						ID: "accounts-panel", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)"},
						Children: []ar.Node{{Type: "component", Component: &ar.ComponentSpec{
							ID: "directory", Kind: "table-panel", Version: "1.0", Data: "$directory", Events: departmentMembershipEvents(),
							Props: map[string]any{
								"rowsPath": "items", "keyField": "id", "searchParam": "q", "selectable": true,
								"searchFields": []string{"fullName", "username", "email"},
								"references":   map[string]string{"organizations": "organizations", "departments": "departments", "roles": "roles"},
								"tabs": map[string]any{"param": "status", "field": "status", "options": []map[string]any{
									{"value": "all", "labelKey": "admin:actions.all"},
									{"value": "active", "labelKey": "admin:status.active"},
									{"value": "inactive", "labelKey": "admin:status.inactive"},
								}},
								"select": map[string]any{"param": "status", "field": "status", "options": []map[string]any{
									{"value": "all", "labelKey": "admin:status.all"},
									{"value": "active", "labelKey": "admin:status.active"},
									{"value": "inactive", "labelKey": "admin:status.inactive"},
								}},
								"columns": []map[string]any{
									{"name": "fullName", "labelKey": "admin:fields.fullName", "display": "account", "titleField": "fullName", "subtitleField": "email", "fallbackField": "username", "flagField": "isAdmin"},
									{"name": "username", "labelKey": "admin:fields.username", "display": "mono"},
									{"name": "departmentId", "labelKey": "wecom:main", "display": "lookup", "reference": "departments", "emptyKey": "admin:fields.unassigned", "permission": "identity.departments.read"},
									{"name": "memberships", "labelKey": "admin:departmentAssignments.departments", "display": "badges", "itemTextField": "departmentName", "emptyKey": "admin:fields.unassigned", "permission": "identity.departments.read"},
									{"name": "roleIds", "labelKey": "admin:accounts.roles", "display": "badges", "reference": "roles", "emptyKey": "admin:accounts.noRoles", "permission": "identity.roles.read"},
									{"name": "status", "labelKey": "admin:fields.status", "display": "status"},
									{"name": "createdAt", "labelKey": "admin:fields.createdAt", "display": "date"},
								},
								"rowActions": []map[string]any{
									{"labelKey": "admin:actions.details", "icon": "eye", "mode": "view"},
									{
										"labelKey": "admin:accounts.bindRole", "icon": "key", "mode": "access",
										"permission": "identity.roleGrant.create", "requirePermissions": []string{"access:manage", "identity.roles.read"},
									},
									{"labelKey": "admin:departmentAssignments.departments", "icon": "network", "mode": "membership", "owner": "account", "reference": "departments", "permission": "identity.departments.read"},
									{"labelKey": "admin:actions.edit", "icon": "pencil", "mode": "edit", "permission": "identity.account.update"},
									{"labelKey": "admin:actions.delete", "icon": "trash", "mode": "delete", "permission": "identity.account.delete", "notFlagField": "isAdmin", "notSelf": true},
								},
								"createInHeading": true,
								"forms":           map[string]any{"create": form, "edit": form, "view": form, "access": accessForm},
								"dialogTitles": map[string]any{
									"create": map[string]any{"titleKey": "admin:accounts.create", "descriptionKey": "admin:accounts.description", "wide": true},
									"edit":   map[string]any{"titleKey": "admin:accounts.edit", "descriptionKey": "admin:accounts.description", "wide": true},
									"access": map[string]any{"titleKey": "admin:accounts.bindRole", "descriptionKey": "admin:accounts.bindRoleDescription", "submitKey": "admin:accounts.bindRole"},
									"view":   map[string]any{"titleKey": "admin:accounts.details", "descriptionKey": "admin:accounts.description", "wide": true},
								},
								"delete":           map[string]any{"capability": "identity.account.delete", "version": "1.0.0", "idField": "id"},
								"deleteLabelField": "fullName",
							},
						}}},
					}},
				},
			}},
		}, wecomReviewPage()},
		Providers:  []ar.Provider{accounts, organizations, departments, roles, {ID: "protocol.wecom.snapshot", Capability: ar.Ref(readSnapshot), KeyField: "revision", Pagination: "none", Tags: []string{"identity"}}},
		Navigation: []ar.Navigation{{PageID: "accounts.console", LabelKey: "admin:nav.accounts", Icon: "users"}},
	}
	return ar.ApplicationV2{
		Protocol: protocol, SchemaVersion: "3.0", ID: protocol.ID, Version: protocol.Version,
		PluginVersion: runtimeVersion, MetadataVersion: "1", Source: protocol.Source,
		RuntimeCompatibility: "3.0", LabelKey: protocol.LabelKey, Permission: protocol.Permission, Route: protocol.Route,
	}
}
