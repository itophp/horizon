package identity

import (
	"context"
	"errors"
	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/model"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"log/slog"
	"slices"
	"strconv"
)

var Permissions = func() []string {
	out := []string{}
	for _, definition := range PermissionCatalog() {
		out = append(out, definition.Code)
	}
	return out
}()

const policyModel = `[request_definition]
r = sub, permission
[policy_definition]
p = sub, eft
[policy_effect]
e = some(where (p.eft == allow)) && !some(where (p.eft == deny))
[matchers]
m = r.sub == p.sub && hasGrant(r.permission, p.eft)
`

// Each principal has its own exact-match grant index. Both effects remain
// independent: Casbin resolves explicit denies, including temporary overlap.
type grantEffects struct{ allow, deny bool }

type Principal struct {
	Account                   *genidentity.AccountRecord
	TenantID, CSRF, TokenHash string
	SubjectID                 string
	LoginAccountID            string
	MembershipID              string
	IdentityBindingID         string
	IdentityType              string
	IdentityEntityID          int64
	ActingOrganization        OrganizationContext
	PolicyVersion             int64
	ResourceRevision          int64
	machine                   *machineContext
	Grants                    []*genidentity.PermissionGrant
	PermanentGrants           []*genidentity.PermissionGrant
	delegableGrants           []*genidentity.PermissionGrant
	TemporaryScopes           map[string][]Scope
	enforcer                  *casbin.Enforcer
	policySubject             string
	permissionCodes           []string
	grantIndex                map[string]grantEffects
	system                    bool
	systemCapability          string
	anonymous                 bool
}

// WithAnonymousPrincipal installs a grantless visitor in the deployment workspace.
// It replaces any caller identity present on the public request.
func WithAnonymousPrincipal(ctx context.Context) context.Context {
	return WithPrincipal(ctx, &Principal{
		Account: &genidentity.AccountRecord{}, TenantID: InteractiveTenant(ctx), anonymous: true,
	})
}

// IsAnonymous identifies the visitor bound by the public capability adapter.
func (p *Principal) IsAnonymous() bool { return p != nil && p.anonymous }

// AllowsSystemCapability admits only the exact capability of a persistent worker.
func (p *Principal) AllowsSystemCapability(key string) bool {
	return p.systemCapability != "" && p.systemCapability == key
}

func (p *Principal) IsDedicatedWorker() bool { return p.systemCapability != "" }

type principalKey struct{}

func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}
func Current(ctx context.Context) (*Principal, error) {
	p, ok := ctx.Value(principalKey{}).(*Principal)
	if !ok || p == nil || p.Account == nil || p.TenantID == "" {
		return nil, problem("unauthenticated")
	}
	return p, nil
}

// IsUnscopedLogin identifies a verified browser login that cannot invoke
// capabilities until the user explicitly selects an authorized workspace.
func (p *Principal) IsUnscopedLogin() bool {
	return p != nil && p.Account == nil && p.TokenHash != "" && p.LoginAccountID != "" && p.SubjectID != ""
}

func currentLogin(ctx context.Context) (*Principal, error) {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	if p.IsUnscopedLogin() {
		return p, nil
	}
	return Current(ctx)
}
func NewPrincipal(account *genidentity.AccountRecord, tenant string, grants []*genidentity.PermissionGrant) (*Principal, error) {
	return newPrincipal(account, tenant, "", grants, Permissions)
}

// NewPrincipal constructs a principal using this service's immutable plugin catalog.
func (s *Service) NewPrincipal(account *genidentity.AccountRecord, tenant string, grants []*genidentity.PermissionGrant) (*Principal, error) {
	return newPrincipal(account, tenant, "", grants, s.permissionCodes())
}

func newPrincipal(account *genidentity.AccountRecord, tenant, subjectID string, grants []*genidentity.PermissionGrant, codes []string) (*Principal, error) {
	if account == nil || tenant == "" {
		return nil, problem("unauthenticated")
	}
	m, err := model.NewModelFromString(policyModel)
	if err != nil {
		return nil, err
	}
	e, err := casbin.NewEnforcer(m)
	if err != nil {
		return nil, err
	}
	subject := subjectID
	if subject == "" {
		subject = "account:" + strconv.FormatInt(account.ID, 10)
	}
	p := &Principal{Account: account, TenantID: tenant, SubjectID: subjectID, Grants: append([]*genidentity.PermissionGrant{}, grants...),
		PermanentGrants: grants, delegableGrants: grants, TemporaryScopes: map[string][]Scope{}, enforcer: e,
		policySubject: subject, permissionCodes: slices.Clone(codes), system: account.ID == 0,
		grantIndex: make(map[string]grantEffects, len(codes))}
	for _, code := range codes {
		p.grantIndex[code] = grantEffects{}
	}
	for _, g := range grants {
		if g == nil {
			return nil, errors.New("invalid stored policy")
		}
		p.indexGrant(g)
	}
	// Match the requested permission in constant time rather than evaluating
	// every unrelated policy row. No decision is cached.
	e.AddFunction("hasGrant", func(args ...any) (any, error) {
		effects := p.grantIndex[args[0].(string)]
		return args[1] == "allow" && effects.allow || args[1] == "deny" && effects.deny, nil
	})
	if _, err = e.AddPolicies([][]string{{subject, "allow"}, {subject, "deny"}}); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Principal) indexGrant(grant *genidentity.PermissionGrant) {
	effects, known := p.grantIndex[grant.Permission]
	// Dedicated workers receive grants directly, outside the editable catalog.
	if !known && !p.system {
		return
	}
	switch grant.Effect {
	case "allow":
		effects.allow = true
	case "deny":
		effects.deny = true
	}
	p.grantIndex[grant.Permission] = effects
}

func (p *Principal) Can(permission string) bool {
	if p == nil || p.enforcer == nil || !p.grantIndex[permission].allow {
		return false
	}
	allowed, err := p.enforcer.Enforce(p.policySubject, permission)
	if err != nil {
		slog.Error("authorization evaluation failed", "error", err)
		return false
	}
	return allowed
}

// IsAuthenticatedMember requires a resolved workspace account. A verified
// login awaiting workspace selection, a visitor and a machine do not qualify.
func (p *Principal) IsAuthenticatedMember() bool {
	return p != nil && p.Account != nil && p.Account.ID > 0 && p.TenantID != "" &&
		!p.IsAnonymous() && p.MachineCredentialID() == ""
}

// MayInvoke reports whether the caller holds the capability's authority, the
// grantable permission point that is the capability's own name. Capabilities
// without an authority are gated by other means and need no grant.
func (p *Principal) MayInvoke(definition contracts.Definition) bool {
	if p.IsAnonymous() {
		return definition.AllowsAnonymous()
	}
	if slices.Contains(definition.Tags, contracts.TagAssistantRequired) && (!p.Can("assistant:use") || p.MachineCredentialID() != "" || p.AgentDelegationID() != "") {
		return false
	}
	switch definition.AuthorizationMode() {
	case contracts.AuthorizationAuthenticated:
		return p.IsAuthenticatedMember()
	case contracts.AuthorizationAuthorized:
		return p.Can(definition.Authority())
	case "":
		// The Gateway checks the exact parent or the trusted system origin.
		return slices.Contains(definition.Tags, "internal-only") || slices.Contains(definition.Tags, "system-only")
	}
	return false
}
func (p *Principal) Effective() []string {
	out := []string{}
	for _, permission := range p.permissionCodes {
		if p.Can(permission) {
			out = append(out, permission)
		}
	}
	// Account zero is reserved for in-process workers, never an authenticated
	// human account. Their effective set is exactly the granted permissions.
	if p.system {
		for _, grant := range p.Grants {
			if grant != nil && grant.Effect == "allow" {
				out = append(out, grant.Permission)
			}
		}
	}
	return out
}

type Scope struct {
	TenantID             string
	ActingOrganizationID int64 `json:",omitempty"`
	All                  bool
	OwnID                int64
	OrgIDs, DeptIDs      []int64 `json:",omitempty"`
}

func tenantScope(p *Principal) Scope {
	return Scope{TenantID: p.TenantID, All: true, OrgIDs: []int64{}, DeptIDs: []int64{}}
}
func (s *Service) scope(ctx context.Context, p *Principal, permission string) (Scope, error) {
	scope := Scope{TenantID: p.TenantID, ActingOrganizationID: p.ActingOrganization.OrganizationID, OrgIDs: []int64{}, DeptIDs: []int64{}}
	if !p.Can(permission) {
		return scope, problem("forbidden")
	}
	for _, g := range p.PermanentGrants {
		if g.Permission != permission || g.Effect != "allow" {
			continue
		}
		switch g.Scope {
		case "ALL":
			scope.All = scope.ActingOrganizationID == 0
		case "OWN":
			scope.OwnID = p.Account.ID
		default:
			return scope, problem("forbidden")
		}
	}
	if scope.ActingOrganizationID != 0 {
		return scope, nil
	}
	for _, temporary := range p.TemporaryScopes[permission] {
		scope.All = scope.All || temporary.All
		if temporary.OwnID != 0 {
			scope.OwnID = temporary.OwnID
		}
	}
	return scope, nil
}

// MergeGrants lets an explicit account rule replace the inherited rule and data scope for the same operation.
func MergeGrants(roles, overrides []*genidentity.PermissionGrant) []*genidentity.PermissionGrant {
	keys := map[string]bool{}
	for _, g := range overrides {
		if g != nil {
			keys[g.Permission] = true
		}
	}
	out := []*genidentity.PermissionGrant{}
	for _, g := range roles {
		if g == nil || !keys[g.Permission] {
			out = append(out, g)
		}
	}
	return append(out, overrides...)
}

// PermanentAccess builds a single non-temporary authorization snapshot for
// projecting a catalog. The returned predicate exposes no mutable principal.
func (p *Principal) PermanentAccess() (func(string) bool, error) {
	base, err := p.permanent()
	if err != nil {
		return nil, err
	}
	return base.Can, nil
}

// CanPermanent excludes temporary grants for installation and governance operations.
func (p *Principal) CanPermanent(permission string) bool {
	base, err := p.permanent()
	return err == nil && base.Can(permission)
}
