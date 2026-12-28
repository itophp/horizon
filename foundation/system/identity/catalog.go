package identity

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
)

// Permission points are capabilities. A role, account override, temporary
// grant, delegation or machine credential grants a capability by its name
// (project.plan.create) and the gateway authorizes an invocation when the
// caller holds that grant (contracts.Definition.Authority). Definition.Permission
// is only the policy group that decides scope configurability and temporary
// eligibility; it is never granted. The few kernel authorities that are not a
// single capability stay as meta permissions.

// permissionPolicy is one policy group: how grants of the capabilities in the
// group may be scoped and whether they may be requested temporarily.
type permissionPolicy struct {
	Module, Function, Action             string
	ScopeConfigurable, TemporaryEligible bool
}

// permissionApplication is the first tree level: framework applications are
// owned by this directory, business applications come from plugin manifests.
type permissionApplication struct{ ID, LabelKey string }

var frameworkApplications = map[string]permissionApplication{
	"identity":      {ID: "identity", LabelKey: "admin:permissions.apps.identity"},
	"system":        {ID: "system", LabelKey: "admin:permissions.apps.system"},
	"ai":            {ID: "ai", LabelKey: "admin:permissions.apps.ai"},
	"applications":  {ID: "applications", LabelKey: "admin:permissions.apps.applications"},
	"orchestration": {ID: "orchestration", LabelKey: "admin:permissions.apps.orchestration"},
	"agent":         {ID: "agent", LabelKey: "admin:permissions.apps.agent"},
	"automation":    {ID: "automation", LabelKey: "admin:permissions.apps.automation"},
	"memory":        {ID: "memory", LabelKey: "admin:permissions.apps.memory"},
}

// frameworkDomain groups the capabilities of one kernel domain. module is the
// fixed second level for single-module domains; root is the module of
// capabilities named <domain>.<action> in multi-module domains.
type frameworkDomain struct {
	application  permissionApplication
	module, root string
}

var frameworkDomains = map[string]frameworkDomain{
	"identity":       {application: frameworkApplications["identity"], root: "identity"},
	"settings":       {application: frameworkApplications["system"], module: "settings"},
	"dictionaries":   {application: frameworkApplications["system"], module: "dictionary"},
	"files":          {application: frameworkApplications["system"], module: "file"},
	"notification":   {application: frameworkApplications["system"], module: "notification"},
	"aiUsage":        {application: frameworkApplications["ai"], module: "usage"},
	"aiConfig":       {application: frameworkApplications["ai"], module: "config"},
	"knowledge":      {application: frameworkApplications["ai"], module: "knowledge"},
	"documents":      {application: frameworkApplications["ai"], module: "document"},
	"runtime":        {application: frameworkApplications["applications"], root: "application"},
	"executionplans": {application: frameworkApplications["orchestration"], module: "plan"},
	"orchestration":  {application: frameworkApplications["orchestration"], module: "workflow"},
	"mcp":            {application: frameworkApplications["agent"], root: "mcp"},
	"automation":     {application: frameworkApplications["automation"], root: "automation"},
	"memory":         {application: frameworkApplications["memory"], root: "memory"},
}

// moduleAliases merge plural object segments into the module of their object.
var moduleAliases = map[string]string{"accounts": "account", "roles": "role", "departments": "department", "organizations": "organization"}

// multiSegmentDomains have a domain prefix longer than one name segment.
var multiSegmentDomains = map[string][]string{"runtime": {"application", "runtime"}}

// metaPermissions are the kernel authorities that are not a single capability:
// access management, approval of temporary access and of high-risk
// capabilities, and assistant entry. Everything else grantable is a
// capability and is derived from the bound capability registry.
var metaPermissions = []*genidentity.PermissionDefinition{
	{Code: "access:manage", Application: "identity", ApplicationLabelKey: frameworkApplications["identity"].LabelKey, Module: "access", Action: "manage"},
	{Code: "temporary:approve", Application: "identity", ApplicationLabelKey: frameworkApplications["identity"].LabelKey, Module: "access", Action: "approve"},
	{Code: "capability:approve", Application: "identity", ApplicationLabelKey: frameworkApplications["identity"].LabelKey, Module: "approval", Action: "approve"},
	{Code: "assistant:use", Application: "ai", ApplicationLabelKey: frameworkApplications["ai"].LabelKey, Module: "assistant", Action: "use", ScopeConfigurable: true},
}

// PermissionCatalog returns the kernel meta permissions. Capability permission
// points depend on the deployed capability registry and are instance data, see
// Service.permissionCatalog.
func PermissionCatalog() []*genidentity.PermissionDefinition {
	return copyPermissions(metaPermissions)
}

// builtinPermissionPolicies are the policy groups of the kernel capabilities.
func builtinPermissionPolicies() map[string]permissionPolicy {
	policies := map[string]permissionPolicy{}
	add := func(code, module, function, action string, scope, temporary bool) {
		policies[code] = permissionPolicy{Module: module, Function: function, Action: action, ScopeConfigurable: scope, TemporaryEligible: temporary}
	}
	for _, resource := range []string{"accounts", "organizations", "departments"} {
		for _, action := range []string{"read", "create", "update", "delete"} {
			if resource == "organizations" && (action == "create" || action == "delete") {
				continue
			}
			add(resource+":"+action, "identity", resource, action, true, true)
		}
	}
	for _, action := range []string{"read", "create", "update", "delete"} {
		add("roles:"+action, "identity", "roles", action, false, action == "read")
	}
	add("access:manage", "access", "policies", "manage", false, false)
	add("temporary:approve", "access", "temporary", "approve", false, false)
	add("capability:approve", "system", "capability", "approve", false, false)
	add("mcp:revoke", "system", "mcp", "revoke", false, false)
	add("accounts:security", "identity", "accounts", "security", false, false)
	for resource, actions := range map[string][]string{"memory": {"read", "write", "collect", "replay", "manage"}, "applications": {"read", "design", "manage"}, "orchestration": {"read", "run", "cancel"}, "settings": {"read", "update", "publish", "history", "rollback", "export"}, "dictionaries": {"read", "create", "update", "delete", "publish", "import", "export", "history", "rollback", "use"}, "files": {"read", "create", "delete"}, "notifications": {"read", "retry", "test", "send"}, "assistant": {"use"}, "knowledge": {"read", "create", "update", "delete"}, "automation": {"read", "write"}} {
		for _, action := range actions {
			scope := resource != "memory" && resource != "applications" && resource != "automation" && resource != "orchestration" && resource != "settings" && (resource != "dictionaries" || action == "use")
			temporary := resource == "files" && action == "read" || resource == "dictionaries" && action == "use"
			add(resource+":"+action, "system", resource, action, scope, temporary)
		}
	}
	add("aiUsage:read", "system", "aiUsage", "read", true, false)
	add("aiUsage:export", "system", "aiUsage", "export", true, false)
	for _, action := range []string{"read", "update"} {
		add("aiConfig:"+action, "system", "aiConfig", action, false, false)
	}
	for _, action := range []string{"read", "edit", "validate", "publish", "bind", "rollback", "records"} {
		add("executionPlans:"+action, "system", "executionPlans", action, false, false)
	}
	return policies
}

func permissionDefinition(code string) *genidentity.PermissionDefinition {
	for _, definition := range PermissionCatalog() {
		if definition.Code == code {
			return definition
		}
	}
	return nil
}

// permissionModule derives the second tree level from the capability naming
// convention <domain>.<object>.<action>: after the domain prefix, the first
// segment is the object whose capabilities form one module; a capability named
// <domain>.<action> belongs to the domain's root module.
func permissionModule(name, domain string) string {
	spec, framework := frameworkDomains[domain]
	if framework && spec.module != "" {
		return spec.module
	}
	parts := strings.Split(name, ".")
	if prefix := multiSegmentDomains[domain]; len(prefix) > 0 && len(parts) >= len(prefix) && slices.Equal(parts[:len(prefix)], prefix) {
		parts = parts[len(prefix):]
	} else {
		parts = parts[1:]
	}
	if len(parts) >= 2 {
		if alias := moduleAliases[parts[0]]; alias != "" {
			return alias
		}
		return parts[0]
	}
	if framework {
		return spec.root
	}
	return strings.Split(name, ".")[0]
}

func permissionAction(name string) string {
	if index := strings.LastIndex(name, "."); index >= 0 {
		return name[index+1:]
	}
	return name
}

// capabilityPermissions turns every grant-protected capability of the registry
// into one permission point. Several registered versions of a capability share
// one point; the newest version supplies the title.
func capabilityPermissions(definitions []contracts.Definition, policies map[string]permissionPolicy, applicationOf func(contracts.Definition) permissionApplication) []*genidentity.PermissionDefinition {
	newest := map[string]contracts.Definition{}
	for _, definition := range definitions {
		if definition.AuthorizationMode() != contracts.AuthorizationAuthorized || definition.Name == "" {
			continue
		}
		if previous, ok := newest[definition.Name]; !ok || registry.NewerVersion(definition.Version, previous.Version) {
			newest[definition.Name] = definition
		}
	}
	out := make([]*genidentity.PermissionDefinition, 0, len(newest))
	for _, definition := range newest {
		policy, application := policies[definition.Permission], applicationOf(definition)
		out = append(out, &genidentity.PermissionDefinition{
			Code: definition.Name, Application: application.ID, ApplicationLabelKey: application.LabelKey,
			Module: permissionModule(definition.Name, definition.Domain), Action: permissionAction(definition.Name),
			Title: definition.Title, Description: definition.Description,
			ScopeConfigurable: policy.ScopeConfigurable, TemporaryEligible: policy.TemporaryEligible,
		})
	}
	sortPermissionTree(out)
	return out
}

func copyPermissions(definitions []*genidentity.PermissionDefinition) []*genidentity.PermissionDefinition {
	out := make([]*genidentity.PermissionDefinition, 0, len(definitions))
	for _, definition := range definitions {
		copied := *definition
		out = append(out, &copied)
	}
	return out
}

func (p *Principal) permanent() (*Principal, error) {
	base, err := newPrincipal(p.Account, p.TenantID, p.SubjectID, p.PermanentGrants, p.permissionCodes)
	if err == nil {
		base.delegableGrants = p.delegableGrants
		base.ActingOrganization = p.ActingOrganization
		base.IdentityBindingID = p.IdentityBindingID
	}
	return base, err
}

func (p *Principal) delegable() (*Principal, error) {
	return newPrincipal(p.Account, p.TenantID, p.SubjectID, p.delegableGrants, p.permissionCodes)
}

// ConfigurePluginPermissions merges the plugin manifests of a deployment into
// this instance before serving requests. Manifest permissions are policy
// groups of the plugins' capabilities; a declaration matching a kernel group is
// a reference that must be identical, never a grant. The catalog applications
// supply the business applications of the permission tree.
func (s *Service) ConfigurePluginPermissions(catalog plugin.Catalog) error {
	policies := builtinPermissionPolicies()
	seen := map[string]bool{}
	for _, d := range catalog.Permissions {
		if d.Code == "" || d.Module == "" || d.Function == "" || d.Action == "" || d.Code != d.Function+":"+d.Action || seen[d.Code] {
			return fmt.Errorf("invalid plugin permission %q", d.Code)
		}
		seen[d.Code] = true
		group := permissionPolicy{Module: d.Module, Function: d.Function, Action: d.Action, ScopeConfigurable: d.ScopeConfigurable, TemporaryEligible: d.TemporaryEligible}
		if existing, ok := policies[d.Code]; ok && existing != group {
			return fmt.Errorf("plugin permission %q conflicts with identity catalog", d.Code)
		}
		policies[d.Code] = group
	}
	applications := map[string]permissionApplication{}
	for _, application := range catalog.Applications {
		if application.ID == "" {
			continue
		}
		entry := permissionApplication{ID: application.ID, LabelKey: application.LabelKey}
		if entry.LabelKey == "" {
			entry.LabelKey = "admin:permissions.apps." + application.ID
		}
		applications["id:"+application.ID] = entry
		if application.Source != "" {
			applications["source:"+application.Source] = entry
		}
	}
	if s.pluginConfigured {
		if !slices.Equal(s.pluginPermissionDeclarations, catalog.Permissions) || !sameApplications(s.pluginApplications, applications) {
			return fmt.Errorf("plugin permissions already configured")
		}
		return nil
	}
	s.permissionPolicies, s.pluginApplications = policies, applications
	s.pluginPermissionDeclarations, s.pluginConfigured = slices.Clone(catalog.Permissions), true
	// Plugin policies shape the derived permission points.
	s.BindCapabilityDefinitions(s.capabilityDefinitions)
	return nil
}

func sameApplications(left, right map[string]permissionApplication) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

// BindAuthorizationCatalog binds the deployed capability registry. Every
// grant-protected capability becomes a permission point of this instance.
func (s *Service) BindAuthorizationCatalog(catalog *registry.Registry) {
	s.authorizationCatalog = catalog
	s.BindCapabilityDefinitions(catalog.All())
}

// BindCapabilityDefinitions derives the permission points from capability
// definitions without binding the authorization catalog, for offline tools and
// tests that only need principals holding capability grants.
func (s *Service) BindCapabilityDefinitions(definitions []contracts.Definition) {
	s.capabilityDefinitions = definitions
	s.explicitGrants = make(map[string]bool)
	for _, definition := range definitions {
		if slices.Contains(definition.Tags, contracts.ExplicitGrantTag) {
			s.explicitGrants[definition.Authority()] = true
		}
	}
	if s.permissionPolicies == nil {
		s.permissionPolicies = builtinPermissionPolicies()
	}
	s.capabilityPermissions = nil
	if definitions != nil {
		s.capabilityPermissions = capabilityPermissions(definitions, s.permissionPolicies, s.permissionApplication)
	}
	s.catalogCodes = nil
	s.catalogCodes = s.permissionCodes()
}

// permissionApplication places one capability in the first tree level. Kernel
// domains are framework applications; capabilities contributed by a plugin
// belong to the plugin's application.
func (s *Service) permissionApplication(definition contracts.Definition) permissionApplication {
	if spec, ok := frameworkDomains[definition.Domain]; ok {
		return spec.application
	}
	if application, ok := s.pluginApplications["id:"+definition.Application]; ok {
		return application
	}
	if application, ok := s.pluginApplications["source:"+definition.Installation]; ok {
		return application
	}
	id := definition.Application
	if id == "" {
		id = definition.Installation
	}
	if id == "" {
		id = "system"
	}
	return permissionApplication{ID: id, LabelKey: "admin:permissions.apps." + id}
}

// CapabilityPermissionGroup uses the same application and module metadata as
// the permission catalog for capability pickers.
func (s *Service) CapabilityPermissionGroup(definition contracts.Definition) (application, labelKey, module string) {
	group := s.permissionApplication(definition)
	return group.ID, group.LabelKey, permissionModule(definition.Name, definition.Domain)
}

// permissionCatalog is the whole tree data of this instance, ordered by
// application, module and code.
func (s *Service) permissionCatalog() []*genidentity.PermissionDefinition {
	out := PermissionCatalog()
	if s.capabilityPermissions != nil {
		out = append(out, copyPermissions(s.capabilityPermissions)...)
	}
	sortPermissionTree(out)
	return out
}

func sortPermissionTree(out []*genidentity.PermissionDefinition) {
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Application < b.Application || a.Application == b.Application && (a.Module < b.Module || a.Module == b.Module && a.Code < b.Code)
	})
}

func (s *Service) permissionDefinition(code string) *genidentity.PermissionDefinition {
	for _, definition := range s.permissionCatalog() {
		if definition.Code == code {
			return definition
		}
	}
	return nil
}

// KnowsPermission reports whether the code is a permission point of this
// instance: a capability name or a kernel meta permission.
func (s *Service) KnowsPermission(code string) bool {
	return s.permissionDefinition(code) != nil
}

func (s *Service) permissionCodes() []string {
	if s.catalogCodes != nil {
		return slices.Clone(s.catalogCodes)
	}
	catalog := s.permissionCatalog()
	out := make([]string, 0, len(catalog))
	for _, d := range catalog {
		out = append(out, d.Code)
	}
	return out
}
