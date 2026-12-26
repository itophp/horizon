package applicationruntime

import (
	"encoding/json"
	"slices"
	"strings"

	"horizon/foundation/ai/workbook"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func canOpenRuntime(principal *identity.Principal, permission string) bool {
	if permission == ar.AuthenticatedPermission {
		return principal.IsAuthenticatedMember()
	}
	return principal.Can(permission)
}

func (m *Module) protocolProviderVisible(provider ar.Provider, principal *identity.Principal) bool {
	if principal.ActingOrganization.OrganizationID != 0 &&
		!slices.Contains(m.Definitions[provider.Capability.Name+"@"+provider.Capability.Version].Tags, contracts.OrganizationScopedTag) {
		return false
	}
	return (provider.Permission == "" && ar.PublicSystemProvider(provider.Adapter)) || canOpenRuntime(principal, provider.Permission)
}

// projectProtocol removes pages whose page or provider permission is not
// granted. The frontend is only a presentation gate; every provider and event
// still passes through the Gateway with the current principal.
func (m *Module) projectProtocol(source ar.ApplicationV3, principal *identity.Principal) *ar.ApplicationV3 {
	protocol := ar.Canonical(source)
	providers := []ar.Provider{}
	allowedProviders := map[string]bool{}
	for _, provider := range protocol.Providers {
		if m.protocolProviderVisible(provider, principal) {
			providers = append(providers, provider)
			allowedProviders[provider.ID] = true
		}
	}
	protocol.Providers = providers

	pages := []ar.PageV3{}
	visible := map[string]bool{}
	for _, page := range protocol.Pages {
		visible[page.ID] = canOpenRuntime(principal, page.Permission) && protocolLayoutAccessible(page.Root, allowedProviders)
		if visible[page.ID] {
			pages = append(pages, page)
		}
	}
	protocol.Pages = pages
	events := m.allowedEventTargets(principal, source)
	for i := range protocol.Pages {
		projectProtocolNode(
			protocol.Pages[i].Root, visible, allowedProviders,
			events, principal, m,
		)
	}
	navigation := []ar.Navigation{}
	for _, item := range protocol.Navigation {
		if visible[item.PageID] {
			if item.Badge != nil && !allowedProviders[item.Badge.Provider] {
				item.Badge = nil
			}
			navigation = append(navigation, item)
		}
	}
	protocol.Navigation = navigation
	return &protocol
}

func (m *Module) declaredAudience(source ar.ApplicationV3) bool {
	return slices.ContainsFunc(m.contributions(), func(app ar.ApplicationV2) bool {
		return app.ID == source.ID && app.Source == source.Source && app.Version == source.Version && app.Permission == source.Permission
	})
}

func (m *Module) allowedEventTargets(principal *identity.Principal, source ar.ApplicationV3) map[string]bool {
	member := principal.IsAuthenticatedMember()
	trusted := member && m.declaredAudience(source)
	allowed := map[string]bool{}
	for key, definition := range m.Definitions {
		if principal.ActingOrganization.OrganizationID != 0 && !slices.Contains(definition.Tags, contracts.OrganizationScopedTag) {
			continue
		}
		if ar.CapabilityPermission(definition) == ar.AuthenticatedPermission {
			// A plugin may also place its member actions on a grant-gated page.
			// Built-in providers remain data sources, not invocation targets.
			allowed[key] = trusted && (definition.Installation == source.Source ||
				(source.Permission == ar.AuthenticatedPermission && !definition.ReadOnly))
			continue
		}
		allowed[key] = principal.Can(definition.Authority()) || (member && isUploadParser(definition))
	}
	return allowed
}

// The Excel parser accepts only bytes supplied by the caller and reads no stored data.
func isUploadParser(definition contracts.Definition) bool {
	return definition.Name == workbook.ParseCapability && definition.AuthorizationMode() == contracts.AuthorizationAuthenticated &&
		definition.ReadOnly && definition.TransientResult
}

func protocolLayoutAccessible(node ar.Node, providers map[string]bool) bool {
	if node.Type != "layout" || node.Layout == nil {
		return false
	}
	for _, data := range node.Layout.Data {
		if data.Provider != "" && !strings.HasPrefix(data.ID, "_") && !providers[data.Provider] {
			return false
		}
	}
	for _, child := range node.Layout.Children {
		if child.Component != nil && child.Component.Content != nil &&
			!protocolLayoutAccessible(ar.Node{Type: "layout", Layout: child.Component.Content}, providers) {
			return false
		}
		if child.Type == "layout" && !protocolLayoutAccessible(child, providers) {
			return false
		}
	}
	return true
}

func projectProtocolNode(
	node ar.Node,
	pages, providers, events map[string]bool,
	principal *identity.Principal,
	module *Module,
) {
	if node.Type != "layout" || node.Layout == nil {
		return
	}
	for _, child := range node.Layout.Children {
		projectProtocolNode(child, pages, providers, events, principal, module)
		if child.Component == nil {
			continue
		}
		if content := child.Component.Content; content != nil {
			projectProtocolNode(ar.Node{Type: "layout", Layout: content}, pages, providers, events, principal, module)
		}
		module.projectProtocolFormProps(child.Component.Props, principal, events)
		bindings := []ar.EventBinding{}
		for _, event := range child.Component.Events {
			switch event.Action {
			case "navigate":
				if pages[event.Target] {
					bindings = append(bindings, event)
				}
			case "invoke":
				if name, version, ok := strings.Cut(event.Target, "@"); ok && events[name+"@"+version] {
					bindings = append(bindings, event)
				}
			case "setData", "refresh", "system", "browser":
				bindings = append(bindings, event)
			}
		}
		child.Component.Events = bindings
	}
}

func (m *Module) projectProtocolFormProps(
	props map[string]any,
	p *identity.Principal,
	events map[string]bool,
) {
	if value, ok := props["form"]; ok {
		if !m.projectProtocolForm(value, p, events) {
			delete(props, "form")
		}
	}
	if forms, ok := props["forms"].(map[string]any); ok {
		for key, value := range forms {
			if !m.projectProtocolForm(value, p, events) {
				delete(forms, key)
			}
		}
		if len(forms) == 0 {
			delete(props, "forms")
		}
	}
}

func (m *Module) projectProtocolForm(
	value any,
	p *identity.Principal,
	events map[string]bool,
) bool {
	raw, err := json.Marshal(value)
	if err != nil {
		return false
	}
	var form ar.FormV2
	if err := json.Unmarshal(raw, &form); err != nil {
		return false
	}
	for _, command := range []*ar.Command{&form.Create, &form.Edit} {
		key := command.Capability.Name + "@" + command.Capability.Version
		if !events[key] {
			*command = ar.Command{}
			continue
		}
		command.Permission = ar.CapabilityPermission(m.Definitions[key])
		*command = m.projectCommand(*command, p)
	}
	if form.Create.Capability.Name == "" && form.Edit.Capability.Name == "" {
		return false
	}
	raw, err = json.Marshal(form)
	if err != nil {
		return false
	}
	var replacement map[string]any
	if err := json.Unmarshal(raw, &replacement); err != nil {
		return false
	}
	if target, ok := value.(map[string]any); ok {
		for key, item := range replacement {
			target[key] = item
		}
	}
	return true
}
