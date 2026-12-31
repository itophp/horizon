package mcp

import (
	"context"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
)

func (s *Service) optionsEntry() registry.Entry {
	item := contracts.Object(map[string]*contracts.Schema{"value": {Type: "string"}, "label": {Type: "string"}}, "value", "label")
	return registry.Entry{Definition: contracts.Definition{
		Name: "mcp.capability.options", Version: version, Layer: contracts.LayerAtomic,
		Title: "List application token permissions", Description: "Select exact authorized capability versions for an application token.",
		Domain: "mcp", Entity: "mcp_token", Authorization: contracts.AuthorizationAuthenticated,
		AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
		Tags:           []string{"mcp", "read", contracts.AuthenticatedProviderTag, contracts.OrganizationScopedTag, contracts.TagSessionRequired},
		Executor:       "go:mcp.capability.options", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true, TransientResult: true,
		Input:  contracts.Object(map[string]*contracts.Schema{}),
		Output: contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: item}}, "items"),
	}, Handler: contracts.Handler{Execute: s.capabilityOptions}}
}

func (s *Service) capabilityOptions(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	p, err = s.identity.PrincipalForBoundTask(ctx, p.TenantID, p.Account.ID, p.IdentityBindingID)
	if err != nil {
		return contracts.Output{}, err
	}
	defs, err := s.grantableDefinitions(identity.WithPrincipal(ctx, p))
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]any, 0, len(defs))
	for _, d := range defs {
		items = append(items, map[string]any{"value": d.Key(), "label": d.Title + " · " + d.Key()})
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}

func credentialTool(name string) bool {
	return name == "mcp.context.get" || name == "mcp.invocation.get" || name == "mcp.invocation.list"
}

func grantable(d contracts.Definition) bool {
	return !credentialTool(d.Name) && !strings.HasPrefix(d.Name, "mcp.token.") && d.Name != "mcp.capability.list" && d.Name != "mcp.capability.options"
}

func (s *Service) grantableDefinitions(ctx context.Context) ([]contracts.Definition, error) {
	if s.gateway == nil {
		return nil, contracts.Problem("unavailable")
	}
	defs, _, err := s.gateway.AgentVersions(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(defs, func(d contracts.Definition) bool { return !grantable(d) }), nil
}

// A nil scope denotes the original personal credential. A present scope always
// narrows discovery, including for non-CLI clients and direct tools/call requests.
func restrictCatalog(defs []contracts.Definition, scope []string) []contracts.Definition {
	if scope == nil {
		return defs
	}
	keys := make(map[string]bool, len(scope))
	for _, ref := range scope {
		keys[ref] = true
	}
	return slices.DeleteFunc(defs, func(d contracts.Definition) bool {
		return !credentialTool(d.Name) && (!grantable(d) || !keys[d.Key()])
	})
}

// Separate wire names prevent a proxy stripping the extension header from
// silently turning a pinned operation into an unversioned call.
func remoteTool(d contracts.Definition, app bool, current string) *sdk.Tool {
	tool := &sdk.Tool{Name: d.ToolName(), Description: d.Description, InputSchema: d.Input.ModelInput(),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: d.ReadOnly}}
	if !app {
		if d.Idempotency.Required {
			tool.Description += " For safe retries, set a stable _meta.idempotencyKey for the same operation."
		}
		return tool
	}
	tool.Name = "app." + d.ToolName() + "." + d.Version
	tool.Meta = sdk.Meta{"horizon": map[string]any{
		"name": d.Name, "version": d.Version, "default": d.Version == current, "tool": d.ToolName(),
		"application": d.Application, "domain": d.Domain, "title": d.Title,
		"risk": d.Risk, "approval": d.Approval, "readOnly": d.ReadOnly,
		"idempotencyRequired": d.Idempotency.Required, "outputSchema": d.Output,
	}}
	return tool
}
