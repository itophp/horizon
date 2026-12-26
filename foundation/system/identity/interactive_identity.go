package identity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/audit"
	"horizon/internal/repository/dbgen"
)

func sessionLoginSubject(principal *Principal) (pgtype.UUID, pgtype.UUID, error) {
	var loginID, subjectID pgtype.UUID
	if principal.TokenHash == "" || loginID.Scan(principal.LoginAccountID) != nil || subjectID.Scan(principal.SubjectID) != nil {
		return loginID, subjectID, problem("unauthenticated")
	}
	return loginID, subjectID, nil
}

const DefaultInteractiveTenant = "workspace-default"

type interactiveTenantKey struct{}

// WithInteractiveTenant binds a deployment-selected tenant to browser sign-in
// and identity selection. Transport sets it from configuration.
func WithInteractiveTenant(ctx context.Context, tenant string) context.Context {
	if tenant == "" {
		tenant = DefaultInteractiveTenant
	}
	return context.WithValue(ctx, interactiveTenantKey{}, tenant)
}

func InteractiveTenant(ctx context.Context) string {
	tenant, _ := ctx.Value(interactiveTenantKey{}).(string)
	if tenant == "" {
		tenant = DefaultInteractiveTenant
	}
	return tenant
}

func (s *Service) ListSignInIdentities(ctx context.Context, _ *genidentity.ListSignInIdentitiesPayload) ([]*genidentity.SignInIdentity, error) {
	principal, err := currentLogin(ctx)
	if err != nil {
		return nil, err
	}
	loginID, subjectID, err := sessionLoginSubject(principal)
	if err != nil {
		return nil, err
	}
	tenant := InteractiveTenant(ctx)
	target, err := s.repo.q.IAMGetInteractiveAccount(ctx, dbgen.IAMGetInteractiveAccountParams{
		LoginAccountID: loginID, PrincipalID: subjectID, TenantID: tenant,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return []*genidentity.SignInIdentity{}, nil
	}
	if err != nil {
		return nil, safe(err)
	}
	options, err := s.signInBindings(ctx, tenant, subjectID, target.AccountID)
	if err != nil {
		return nil, err
	}
	return append([]*genidentity.SignInIdentity{{}}, options...), nil
}

func (s *Service) signInBindings(ctx context.Context, tenant string, subjectID pgtype.UUID, accountID int64) ([]*genidentity.SignInIdentity, error) {
	bindings, err := s.repo.q.IAMListIdentityBindings(ctx, subjectID)
	if err != nil {
		return nil, safe(err)
	}
	var identities []*genidentity.SignInIdentity
	for _, binding := range bindings {
		if binding.TenantID != tenant {
			continue
		}
		id := binding.ID.String()
		verified, err := s.PrincipalForBoundTask(ctx, tenant, accountID, id)
		if err != nil {
			var denied *genidentity.IAMProblem
			if errors.As(err, &denied) && (denied.Code == "forbidden" || denied.Code == "unauthenticated") {
				continue
			}
			return nil, err
		}
		option := &genidentity.SignInIdentity{IdentityBindingID: &id, IdentityType: &binding.IdentityType}
		if organization := verified.ActingOrganization; organization.OrganizationID > 0 {
			option.ActingOrganizationName = &organization.Name
		}
		identities = append(identities, option)
	}
	return identities, nil
}

func (s *Service) SelectSignInIdentity(ctx context.Context, payload *genidentity.SelectSignInIdentityPayload) (*genidentity.SessionProfile, error) {
	principal, err := currentLogin(ctx)
	if err != nil {
		return nil, err
	}
	return s.selectSignInIdentity(ctx, principal, payload)
}

// A nil selection is the initial login. An explicit empty selection always
// requests the base identity, even when a single binding is available.
func (s *Service) selectSignInIdentity(ctx context.Context, current *Principal, selection *genidentity.SelectSignInIdentityPayload) (*genidentity.SessionProfile, error) {
	tenant := InteractiveTenant(ctx)
	if !current.IsUnscopedLogin() && current.TenantID != tenant {
		return nil, problem("forbidden")
	}
	loginID, subjectID, err := sessionLoginSubject(current)
	if err != nil {
		return nil, err
	}
	target, err := s.repo.q.IAMGetInteractiveAccount(ctx, dbgen.IAMGetInteractiveAccountParams{
		LoginAccountID: loginID, PrincipalID: subjectID, TenantID: tenant,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem("forbidden")
	}
	if err != nil {
		return nil, safe(err)
	}
	if selection == nil {
		selection = &genidentity.SelectSignInIdentityPayload{}
		if !target.HasBaseRole {
			options, err := s.signInBindings(ctx, tenant, subjectID, target.AccountID)
			if err != nil {
				return nil, err
			}
			if len(options) > 1 {
				return s.sessionProfile(current), nil
			}
			if len(options) == 1 {
				selection.IdentityBindingID = options[0].IdentityBindingID
			}
		}
	}
	var bindingID pgtype.UUID
	if selection.IdentityBindingID != nil {
		if err = bindingID.Scan(*selection.IdentityBindingID); err != nil || !bindingID.Valid {
			return nil, problem("forbidden")
		}
	}
	next, err := s.PrincipalForBoundTask(ctx, tenant, target.AccountID, bindingID.String())
	if err != nil || next.SubjectID != current.SubjectID || next.LoginAccountID != current.LoginAccountID {
		return nil, problem("forbidden")
	}
	if (selection.ActingOrganizationID != nil && *selection.ActingOrganizationID != next.ActingOrganization.OrganizationID) ||
		(selection.Portal != nil && *selection.Portal != next.ActingOrganization.Portal) {
		if err := s.repo.q.SecurityAuditAppend(ctx, dbgen.SecurityAuditAppendParams{
			TenantID: next.TenantID, AccountID: next.Account.ID,
			Binding: next.IdentityBindingID, Action: "identity.context.switch", Outcome: "denied",
			Reason: "context_mismatch", CorrelationID: audit.Correlation(ctx), ResourceType: "tenant", ResourceID: next.TenantID,
		}); err != nil {
			return nil, safe(err)
		}
		return nil, problem("forbidden")
	}
	if current.IsUnscopedLogin() {
		return s.promoteLoginSession(ctx, current, next, target.MembershipID, bindingID)
	}
	timing, err := s.repo.q.GovSessionTiming(ctx, current.TokenHash)
	if err != nil {
		return nil, safe(err)
	}
	if err = s.sessionPolicy(ctx, next, timing.CreatedAt.Time, timing.ExpiresAt.Time, timing.LastSeenAt.Time); err != nil {
		return nil, err
	}
	policy, err := s.policy(ctx, next.TenantID)
	if err != nil {
		return nil, safe(err)
	}
	if err = s.loadTemporary(ctx, next); err != nil {
		return nil, err
	}
	if err = loadAuthorizationVersions(ctx, s.repo.q, next); err != nil {
		return nil, safe(err)
	}
	csrf, err := randomToken()
	if err != nil {
		return nil, safe(err)
	}
	if _, err := s.repo.q.IAMSelectBrowserIdentity(ctx, dbgen.IAMSelectBrowserIdentityParams{
		TokenHash: current.TokenHash, ExpectedCsrfToken: current.CSRF, NewCsrfToken: csrf, MaxMinutes: int32(policy.SessionMinutes),
		TenantID: tenant, MembershipID: target.MembershipID, IdentityBindingID: bindingID,
	}); errors.Is(err, pgx.ErrNoRows) {
		return nil, problem("unauthenticated")
	} else if err != nil {
		return nil, safe(err)
	}
	next.CSRF = csrf
	next.TokenHash = current.TokenHash
	return s.sessionProfile(next), nil
}
