package identity

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

type AuthorizationInput struct {
	Principal           *Principal
	Action              string
	Permission          string
	Resource            string
	ResourceID          int64
	Environment         contracts.Origin
	RemoteCredential    bool
	RowFilterAttributes []string
	PolicyOutputFields  []contracts.FieldAccess
	OrganizationScoped  bool
	sharedMemberOrigin  bool
}

type AuthorizationDecision struct {
	Allowed         bool
	Reason          string
	PolicyVersion   int64
	Constraint      Scope
	RequiresBinding bool
	RowPredicates   []contracts.RowPredicate
	MaskedOutput    []string
}

type authorizationRule struct {
	Action      string `json:"action"`
	Resource    string `json:"resource"`
	Effect      string `json:"effect"`
	BindingType string `json:"bindingType,omitempty"`
	Attribute   string `json:"attribute,omitempty"`
	Equals      string `json:"equals,omitempty"`
}

var authorizationName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,199}$`)

func validateAuthorizationRules(rules []authorizationRule) error {
	_, err := authorizationRuleIssue(rules)
	return err
}

func authorizationRuleIssue(rules []authorizationRule) (int, error) {
	if rules == nil {
		return 0, contracts.Invalid("required", "rules", "")
	}
	if len(rules) > 100 {
		return 0, contracts.Invalid("maxItems", "rules", "100")
	}
	requirements := make(map[[2]string]string)
	attributes := make(map[[3]string]string)
	seen := make(map[authorizationRule]bool)
	for index, rule := range rules {
		path := "rules[" + strconv.Itoa(index) + "]"
		if !authorizationName.MatchString(rule.Action) || !authorizationName.MatchString(rule.Resource) ||
			strings.HasPrefix(rule.Action, "identity.policy.") ||
			(rule.BindingType != "" && !authorizationName.MatchString(rule.BindingType)) {
			return index + 1, contracts.Invalid("policyRuleTarget", path, "")
		}
		if seen[rule] {
			return index + 1, &contracts.Error{Code: "conflict", Issue: &contracts.ValidationIssue{Reason: "policyRepeatedRule", Field: path}}
		}
		seen[rule] = true
		switch rule.Effect {
		case "deny":
			if rule.Attribute != "" || rule.Equals != "" {
				return index + 1, contracts.Invalid("policyDenyFields", path, "")
			}
		case "require_binding":
			key := [2]string{rule.Action, rule.Resource}
			if previous := requirements[key]; rule.BindingType == "" || rule.Attribute != "" || rule.Equals != "" || (previous != "" && previous != rule.BindingType) {
				return index + 1, &contracts.Error{Code: "conflict", Issue: &contracts.ValidationIssue{Reason: "policyBindingConflict", Field: path}}
			}
			requirements[key] = rule.BindingType
		case "require_attribute", "filter_row":
			key := [3]string{rule.Action, rule.Resource, rule.Attribute}
			if !validAuthorizationAttribute(rule.Attribute) || rule.Equals == "" || len(rule.Equals) > 256 || rule.BindingType != "" {
				return index + 1, contracts.Invalid("policyAttributeFields", path, "")
			}
			if rule.Effect == "filter_row" && !strings.HasPrefix(rule.Attribute, "resource.") {
				return index + 1, contracts.Invalid("policyFilterAttribute", path, "")
			}
			if before := attributes[key]; before != "" && before != rule.Equals {
				return index + 1, &contracts.Error{Code: "conflict", Issue: &contracts.ValidationIssue{Reason: "policyAttributeConflict", Field: path}}
			}
			attributes[key] = rule.Equals
		case "mask_output":
			if !contracts.ValidRowFilterName(rule.Attribute) || rule.Equals != "" {
				return index + 1, contracts.Invalid("policyMaskFields", path, "")
			}
		default:
			return index + 1, contracts.Invalid("policyRuleEffect", path, "")
		}
	}
	return 0, nil
}

func decideWithAttributes(input AuthorizationInput, version int64, rules []authorizationRule, resolve func(string) (string, bool)) AuthorizationDecision {
	decision := AuthorizationDecision{PolicyVersion: version, Reason: "permission"}
	principal := input.Principal
	if principal == nil || principal.Account == nil || principal.TenantID == "" || (input.Permission != "" && !principal.Can(input.Permission)) {
		return decision
	}
	if principal.ActingOrganization.OrganizationID != 0 && !input.OrganizationScoped {
		decision.Reason = "organization_scope_unavailable"
		return decision
	}
	decision.Constraint.TenantID = principal.TenantID
	decision.Constraint.ActingOrganizationID = principal.ActingOrganization.OrganizationID
	requireBinding := false
	for _, rule := range rules {
		if rule.Action != input.Action || rule.Resource != input.Resource {
			continue
		}
		if rule.Effect == "deny" && (rule.BindingType == "" || principal.IdentityType == rule.BindingType) {
			decision.Reason = "policy_deny"
			return decision
		}
		if rule.Effect == "require_binding" {
			decision.RequiresBinding = true
			if principal.IdentityBindingID == "" || principal.IdentityType != rule.BindingType {
				requireBinding = true
			}
		}
	}
	if requireBinding {
		decision.Reason = "required_binding"
		return decision
	}
	for _, rule := range rules {
		if rule.Action != input.Action || rule.Resource != input.Resource {
			continue
		}
		if rule.Effect == "filter_row" {
			attribute := strings.TrimPrefix(rule.Attribute, "resource.")
			if !slices.Contains(input.RowFilterAttributes, attribute) {
				decision.Reason = "row_filter_unavailable"
				return decision
			}
			decision.RowPredicates = append(decision.RowPredicates, contracts.RowPredicate{Attribute: attribute, Equals: rule.Equals})
			continue
		}
		if rule.Effect == "mask_output" && (rule.BindingType == "" || rule.BindingType == principal.IdentityType) {
			if !slices.ContainsFunc(input.PolicyOutputFields, func(field contracts.FieldAccess) bool {
				return field.Path == rule.Attribute
			}) {
				decision.Reason = "output_mask_unavailable"
				return decision
			}
			decision.MaskedOutput = append(decision.MaskedOutput, rule.Attribute)
			continue
		}
		if rule.Effect != "require_attribute" {
			continue
		}
		value, available := authorizationAttribute(input, rule.Attribute, resolve)
		if !available {
			decision.Reason = "attribute_unavailable"
			return decision
		}
		if !input.attributeMatches(rule, value) {
			decision.Reason = "attribute_mismatch"
			return decision
		}
	}
	decision.Allowed = true
	decision.Reason = "allowed"
	return decision
}

func (input AuthorizationInput) attributeMatches(rule authorizationRule, value string) bool {
	if value == rule.Equals {
		return true
	}
	if rule.Attribute != "environment.origin" || !input.sharedMemberOrigin {
		return false
	}
	return (value == string(contracts.OriginAgent) && rule.Equals == string(contracts.OriginHumanUI)) ||
		(value == string(contracts.OriginHumanUI) && rule.Equals == string(contracts.OriginAgent))
}

func (input *AuthorizationInput) ApplyCapabilityFields(definition contracts.Definition) {
	// Bind this before machine authorization substitutes the issuer or
	// delegator. Retain the actual environment for every other check and audit.
	input.sharedMemberOrigin = !input.RemoteCredential && input.Principal.IsAuthenticatedMember() &&
		!input.Principal.IsDedicatedWorker() && definition.BusinessOrigin(contracts.OriginAgent) == contracts.OriginHumanUI &&
		definition.AllowsOrigin(contracts.OriginHumanUI) && definition.AllowsOrigin(contracts.OriginAgent)
	input.RowFilterAttributes = definition.RowFilterAttributes
	input.OrganizationScoped = slices.Contains(definition.Tags, contracts.OrganizationScopedTag)
	// Transient reads are evaluated on every request and their raw data never
	// enters persisted invocation results or the idempotency cache.
	if definition.ReadOnly && definition.TransientResult {
		input.PolicyOutputFields = definition.OutputAccess
	}
}

// CatalogOriginFilter reads the active policy once per directory. A catalog
// has no resource ID, so record-dependent rules still run at invocation.
func (s *Service) CatalogOriginFilter(ctx context.Context, principal *Principal, origin contracts.Origin, remote bool) (func(contracts.Definition) bool, error) {
	_, rules, err := readAuthorizationPolicy(ctx, s.repo.q, principal.TenantID)
	if err != nil {
		return nil, err
	}
	origins := make(map[[2]string]authorizationRule)
	for _, rule := range rules {
		if rule.Effect == "require_attribute" && rule.Attribute == "environment.origin" {
			origins[[2]string{rule.Action, rule.Resource}] = rule
		}
	}
	return func(d contracts.Definition) bool {
		rule, found := origins[[2]string{d.Name, d.Entity}]
		if !found {
			return true
		}
		input := AuthorizationInput{Principal: principal, Environment: origin, RemoteCredential: remote}
		input.ApplyCapabilityFields(d)
		return input.attributeMatches(rule, string(origin))
	}, nil
}

func (s *Service) AuthorizeAction(ctx context.Context, queries *dbgen.Queries, input AuthorizationInput) (AuthorizationDecision, error) {
	if input.Principal == nil || input.Principal.Account == nil {
		return AuthorizationDecision{Reason: "unauthenticated"}, nil
	}
	if queries == nil {
		queries = s.repo.q
	}
	version, rules, err := readAuthorizationPolicy(ctx, queries, input.Principal.TenantID)
	if err != nil {
		return AuthorizationDecision{Reason: "policy_unavailable"}, err
	}
	enabled, err := queries.IAMResourceEnabled(ctx, dbgen.IAMResourceEnabledParams{TenantID: input.Principal.TenantID, Resource: input.Resource})
	if err != nil {
		return AuthorizationDecision{PolicyVersion: version, Reason: "resource_unavailable"}, err
	}
	if !enabled.Valid || !enabled.Bool {
		return AuthorizationDecision{PolicyVersion: version, Reason: "resource_disabled"}, nil
	}
	return s.evaluateAuthorization(ctx, queries, input, version, rules, s.authorizationResourceResolver(ctx, queries, input))
}

func (s *Service) evaluateAuthorization(ctx context.Context, queries *dbgen.Queries, input AuthorizationInput, version int64, rules []authorizationRule, resolve func(string) (string, bool)) (AuthorizationDecision, error) {
	decision := decideWithAttributes(input, version, rules, resolve)
	if decision.Allowed && input.Permission != "" && input.Principal.Account.ID != 0 {
		scope, err := s.WithReadQueries(queries).scope(ctx, input.Principal, input.Permission)
		if err != nil {
			return AuthorizationDecision{PolicyVersion: version, Reason: "scope_unavailable"}, err
		}
		decision.Constraint = scope
	}
	return decision, nil
}

// ResourceAttributes is a trusted projection loaded for one tenant and one
// stored resource. A registration is deployment-owned, never request data.
type ResourceAttributes struct {
	Values     map[string]string
	ObservedAt time.Time
	Access     *ResourceAccess
}

// ResourceAccess is the ownership projection for a resource loaded in its tenant.
type ResourceAccess struct {
	OwnerAccountID int64
	OrganizationID int64
	DepartmentID   int64
}

type ResourceAttributeProvider func(context.Context, *dbgen.Queries, string, int64) (ResourceAttributes, error)

func (s *Service) RegisterResourceAttributeProvider(resource string, provider ResourceAttributeProvider) error {
	if !authorizationName.MatchString(resource) || provider == nil || s.resourceAttributes[resource] != nil {
		return errors.New("invalid or duplicate authorization attribute provider")
	}
	if s.resourceAttributes == nil {
		s.resourceAttributes = map[string]ResourceAttributeProvider{}
	}
	s.resourceAttributes[resource] = provider
	return nil
}

func (s *Service) authorizationResourceResolver(ctx context.Context, q *dbgen.Queries, input AuthorizationInput) func(string) (string, bool) {
	var values map[string]string
	loaded := false
	return func(attribute string) (string, bool) {
		if !loaded {
			loaded = true
			values = s.resourceAttributeValues(ctx, q, input.Principal.TenantID, input.Resource, input.ResourceID)
		}
		value, ok := values[attribute]
		return value, ok
	}
}

func (s *Service) resourceAttributeValues(ctx context.Context, q *dbgen.Queries, tenant, resource string, id int64) map[string]string {
	return s.loadResourceAttributes(ctx, q, tenant, resource, id).Values
}

// AllowsWorkflowResource checks the scope of a workflow-backed capability whose
// parent has no repository handler to apply the scope to the selected record.
func (s *Service) AllowsWorkflowResource(ctx context.Context, q *dbgen.Queries, scope Scope, resource string, id int64) bool {
	if scope.All {
		return true
	}
	access := s.loadResourceAttributes(ctx, q, scope.TenantID, resource, id).Access
	if access == nil || (scope.ActingOrganizationID != 0 && scope.ActingOrganizationID != access.OrganizationID) {
		return false
	}
	return (scope.OwnID != 0 && scope.OwnID == access.OwnerAccountID) ||
		(access.OrganizationID != 0 && slices.Contains(scope.OrgIDs, access.OrganizationID)) ||
		(access.DepartmentID != 0 && slices.Contains(scope.DeptIDs, access.DepartmentID))
}

func (s *Service) loadResourceAttributes(ctx context.Context, q *dbgen.Queries, tenant, resource string, id int64) ResourceAttributes {
	provider := s.resourceAttributes[resource]
	if provider == nil || id <= 0 {
		return ResourceAttributes{}
	}
	providerCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	result, err := provider(providerCtx, q, tenant, id)
	elapsed := time.Since(result.ObservedAt)
	if err != nil || providerCtx.Err() != nil || elapsed < 0 || elapsed > 30*time.Second {
		return ResourceAttributes{}
	}
	return result
}

func validAuthorizationAttribute(attribute string) bool {
	switch attribute {
	case "subject.kind", "subject.identityType", "environment.origin":
		return true
	}
	return strings.HasPrefix(attribute, "resource.") && authorizationName.MatchString(strings.TrimPrefix(attribute, "resource."))
}

func authorizationAttribute(input AuthorizationInput, name string, resource func(string) (string, bool)) (string, bool) {
	switch name {
	case "subject.kind":
		if input.Principal.machine != nil {
			return input.Principal.machine.kind, true
		}
		if input.Principal.LoginAccountID != "" {
			return "human", true
		}
	case "subject.identityType":
		return input.Principal.IdentityType, input.Principal.IdentityBindingID != ""
	case "environment.origin":
		return string(input.Environment), input.Environment != ""
	default:
		if resource != nil && strings.HasPrefix(name, "resource.") {
			return resource(strings.TrimPrefix(name, "resource."))
		}
	}
	return "", false
}

func readAuthorizationPolicy(ctx context.Context, queries *dbgen.Queries, tenant string) (int64, []authorizationRule, error) {
	row, err := queries.IAMPolicyCurrent(ctx, tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	var rules []authorizationRule
	if json.Unmarshal(row.Rules, &rules) != nil || validateAuthorizationRules(rules) != nil {
		return 0, nil, contracts.Problem("unavailable")
	}
	return row.ID, rules, nil
}
