package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Remote MCP uses the Agent origin, but a bearer token cannot borrow an
// interactive member's origin. Persist that distinction across approval and
// owned workflow rechecks without changing the recorded origin.
const remoteCredentialCause = "remote-mcp"

// These are the three key formats written by the MCP adapter. An ordinary
// Agent idempotency key starting with "app:" is not a remote credential.
var legacyRemoteKey = regexp.MustCompile(`^(mcp:[0-9a-f]{32}|mcp:[0-9]+:[^:]*:[0-9a-f]{64}|app:[0-9]+:[0-9a-f]{64})$`)

func remoteInvocation(cause, key string) bool {
	// Existing MCP cards predate the cause marker. Their adapter-generated
	// idempotency keys are the only surviving indication of the token.
	return cause == remoteCredentialCause || (cause == "" && legacyRemoteKey.MatchString(key))
}

// MachineDirectEntry checks whether a capability can execute as a bounded machine action.
func MachineDirectEntry(entry registry.Entry) bool {
	definition := entry.Definition
	return definition.MachineCallable && definition.Layer == contracts.LayerAtomic && definition.Permission != "" && definition.Domain != "identity" &&
		!slices.Contains(definition.Tags, "system-only") &&
		!slices.Contains(definition.Tags, "internal-only") &&
		!definition.TransientResult && entry.Handler.ExecuteTx != nil &&
		definition.Risk != contracts.RiskCritical && definition.Approval != contracts.ApprovalForbidden
}

func serviceAutomationTarget(entry registry.Entry) bool {
	definition := entry.Definition
	return MachineDirectEntry(entry) && definition.Risk == contracts.RiskLow &&
		definition.Approval == contracts.ApprovalAuto && slices.Contains(definition.AllowedOrigins, contracts.OriginAutomation)
}

// ValidateServiceAutomationTarget validates a schedule without executing it.
// The worker still repeats all Gateway checks for each occurrence.
func (g *Gateway) ValidateServiceAutomationTarget(p *identity.Principal, name, version string, input contracts.Input) error {
	entry, ok := g.registry.Resolve(name, version)
	if !ok || version == "" || !serviceAutomationTarget(entry) ||
		!p.MachineAllows(entry.Definition, input, contracts.OriginAutomation) || !p.MayInvoke(entry.Definition) {
		return contracts.Problem("forbidden")
	}
	if err := entry.Definition.Input.Validate(input); err != nil {
		return err
	}
	return checkInputAccess(p, entry.Definition, input)
}

func (g *Gateway) available(ctx context.Context, q *dbgen.Queries, p *identity.Principal, d contracts.Definition, lock bool) error {
	if d.Name != "" && p.ActingOrganization.OrganizationID != 0 && !slices.Contains(d.Tags, contracts.OrganizationScopedTag) {
		return contracts.Problem("forbidden")
	}
	if d.Installation == "" {
		return nil
	}
	var installed dbgen.RuntimeInstallationRow
	if lock {
		row, err := q.RuntimeInstallationReadLock(ctx, dbgen.RuntimeInstallationReadLockParams{TenantID: p.TenantID, PluginID: d.Installation})
		if err != nil {
			return contracts.Problem("unavailable")
		}
		installed = dbgen.RuntimeInstallationRow(row)
	} else {
		row, err := q.RuntimeInstallation(ctx, dbgen.RuntimeInstallationParams{TenantID: p.TenantID, PluginID: d.Installation})
		if err != nil {
			return contracts.Problem("unavailable")
		}
		installed = row
	}
	if installed.Status != "enabled" {
		return contracts.Problem("unavailable")
	}
	if d.Application != "" {
		row, err := q.RuntimeApplication(ctx, dbgen.RuntimeApplicationParams{TenantID: p.TenantID, ApplicationID: d.Application})
		if err != nil || !row.Enabled {
			return contracts.Problem("unavailable")
		}
		head, e := q.RuntimeDefinitionHead(ctx, dbgen.RuntimeDefinitionHeadParams{TenantID: p.TenantID, ApplicationID: d.Application})
		if e != nil || head.PublishedVersion == "" {
			return contracts.Problem("unavailable")
		}
		if head.Compatibility != "compatible" && (g.developmentCompatible == nil || !g.developmentCompatible(p.TenantID, installed, head)) {
			return contracts.Problem("unavailable")
		}
	}
	return nil
}
func checkInputAccess(p *identity.Principal, d contracts.Definition, input contracts.Input) error {
	for _, rule := range d.InputAccess {
		if !p.Can(rule.Permission) && hasPath(input, strings.Split(rule.Path, ".")) {
			return contracts.Problem("forbidden")
		}
	}
	return nil
}
func hasPath(v any, parts []string) bool {
	if len(parts) == 0 {
		return true
	}
	switch x := v.(type) {
	case contracts.Input:
		return hasPath(map[string]any(x), parts)
	case map[string]any:
		n, ok := x[parts[0]]
		return ok && hasPath(n, parts[1:])
	case []any:
		for _, n := range x {
			if hasPath(n, parts) {
				return true
			}
		}
	}
	return false
}
func projectOutput(p *identity.Principal, d contracts.Definition, value any, masks ...string) (any, error) {
	if len(d.OutputAccess) == 0 && len(masks) == 0 && !p.IsAnonymous() {
		return value, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, contracts.Problem("internal")
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return nil, contracts.Problem("internal")
	}
	for _, rule := range d.OutputAccess {
		if !p.Can(rule.Permission) {
			removePath(out, strings.Split(rule.Path, "."))
		}
	}
	for _, path := range masks {
		removePath(out, strings.Split(path, "."))
	}
	if p.IsAnonymous() && d.Output.ValidateValue(out) != nil {
		return nil, contracts.Problem("internal")
	}
	return out, nil
}
func removePath(v any, parts []string) {
	if len(parts) == 0 {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		if len(parts) == 1 {
			delete(x, parts[0])
		} else {
			removePath(x[parts[0]], parts[1:])
		}
	case []any:
		for _, item := range x {
			removePath(item, parts)
		}
	}
}

func (g *Gateway) disabledResources(ctx context.Context, p *identity.Principal) (map[string]bool, error) {
	if g.identity == nil || g.pool == nil {
		return nil, nil
	}
	rows, err := dbgen.New(g.pool).IAMDisabledResources(ctx, p.TenantID)
	if err != nil {
		return nil, contracts.Problem("unavailable")
	}
	disabled := make(map[string]bool, len(rows))
	for _, resource := range rows {
		disabled[resource] = true
	}
	return disabled, nil
}

func entrySources(entry registry.Entry, input contracts.Input) ([]contracts.Activation, error) {
	refs := []contracts.Activation{}
	if entry.Definition.Installation != "" {
		refs = append(refs, contracts.Activation{Installation: entry.Definition.Installation, Application: entry.Definition.Application})
	}
	if entry.Handler.ActivationSources != nil {
		other, err := entry.Handler.ActivationSources(input)
		if err != nil {
			return nil, err
		}
		refs = append(refs, other...)
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Installation == refs[j].Installation {
			return refs[i].Application < refs[j].Application
		}
		return refs[i].Installation < refs[j].Installation
	})
	return refs, nil
}
func (g *Gateway) checkEntry(ctx context.Context, q *dbgen.Queries, p *identity.Principal, entry registry.Entry, request Request, lock bool) error {
	if step, ok := ctx.Value(ownedWorkflowStepKey{}).(ownedWorkflowStep); ok {
		owner, err := g.authorizeOwnedWorkflow(ctx, q, p, step, lock, false, nil)
		if err != nil {
			return err
		}
		if request.CausationID == step.parent && slices.Contains(entry.Definition.Tags, "internal-only") {
			if err := checkOwnedPrivateStep(owner.entry.Definition, step.input, entry.Definition, request.Input); err != nil {
				return err
			}
		}
	}
	return g.checkOwnEntry(ctx, q, p, entry, request, lock)
}

func (g *Gateway) checkOwnEntry(ctx context.Context, q *dbgen.Queries, p *identity.Principal, entry registry.Entry, request Request, lock bool) error {
	definition := entry.Definition
	_, owned := definition.WorkflowExecutorRef()
	if p.IsAnonymous() {
		if _, err := q.IAMActiveAnonymousWorkspace(ctx, p.TenantID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return contracts.Problem("not_found")
			}
			return contracts.Problem("unavailable")
		}
	}
	if p.ActingOrganization.OrganizationID != 0 && !slices.Contains(definition.Tags, contracts.OrganizationScopedTag) {
		return contracts.Problem("forbidden")
	}
	if slices.Contains(definition.Tags, identity.PlatformOperatorTag) && (g.identity == nil || !g.identity.IsPlatformOperator(p)) {
		if !lock {
			g.observeDenied(ctx, p, request, definition.Name, "platform_authority")
		}
		return contracts.Problem("forbidden")
	}
	origin := request.Origin
	if request.authorizationOrigin != "" {
		origin = request.authorizationOrigin
	}
	if p.MachineCredentialID() != "" && (!p.MachineAllows(definition, request.Input, origin) || !MachineDirectEntry(entry) || !definition.AllowsOrigin(origin)) {
		return contracts.Problem("forbidden")
	}
	if g.identity != nil && definition.Domain != "identity" {
		if lock {
			if err := q.IAMResourceReadLock(ctx, dbgen.IAMResourceReadLockParams{TenantID: p.TenantID, Resource: definition.Entity}); err != nil {
				return contracts.Problem("unavailable")
			}
		}
		if p.Account.ID == 0 {
			enabled, err := q.IAMResourceEnabled(ctx, dbgen.IAMResourceEnabledParams{TenantID: p.TenantID, Resource: definition.Entity})
			if err != nil {
				return contracts.Problem("unavailable")
			}
			if !enabled.Valid || !enabled.Bool {
				return contracts.Problem("forbidden")
			}
		}
	}
	if g.identity != nil && p.Account.ID != 0 && (owned || !strings.HasPrefix(definition.Name, "identity.policy.")) {
		if lock {
			if err := q.IAMPolicyReadLock(ctx, p.TenantID); err != nil {
				return contracts.Problem("unavailable")
			}
		}
		authorization := identity.AuthorizationInput{
			Principal: p, Action: definition.Name, Permission: definition.Authority(), Resource: definition.Entity, Environment: origin,
			RemoteCredential: remoteCredential(ctx),
		}
		authorization.ApplyCapabilityFields(definition)
		resourceID := definition.ResourceAttributeID
		if resourceID == "" {
			resourceID = definition.DelegationResourceID
		}
		if resourceID != "" {
			var target struct{ ID int64 }
			if err := contracts.Bind(contracts.Input{"ID": request.Input[resourceID]}, &target); err == nil {
				authorization.ResourceID = target.ID
			}
		}
		if p.MachineCredentialID() != "" && (!g.identity.AuthorizeMachineIssuer(ctx, q, authorization) ||
			!g.identity.AuthorizeDelegatedBinding(ctx, q, p, definition, authorization.ResourceID, lock)) {
			if !lock {
				g.observeDenied(ctx, p, request, definition.Name, "machine_issuer")
			}
			return contracts.Problem("forbidden")
		}
		decision, err := g.identity.AuthorizeAction(ctx, q, authorization)
		if err != nil || !decision.Allowed {
			if !lock {
				g.observeDenied(ctx, p, request, definition.Name, decision.Reason)
			}
			if err != nil {
				return contracts.Problem("unavailable")
			}
			return contracts.Problem("forbidden")
		}
		if owned {
			createsOwn := slices.Contains(definition.Tags, contracts.TagCreatesOwnedResource) &&
				decision.Constraint.ActingOrganizationID == 0 && decision.Constraint.OwnID == p.Account.ID
			if !createsOwn && !g.identity.AllowsWorkflowResource(ctx, q, decision.Constraint, definition.Entity, authorization.ResourceID) {
				return contracts.Problem("forbidden")
			}
		}
		if request.authorization != nil {
			*request.authorization = decision
		}
	}
	refs, err := entrySources(entry, request.Input)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if err = g.available(ctx, q, p, contracts.Definition{Installation: ref.Installation, Application: ref.Application}, lock); err != nil {
			return err
		}
	}
	return nil
}
