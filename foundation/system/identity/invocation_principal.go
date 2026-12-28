package identity

import (
	"context"

	genidentity "horizon/foundation/gen/identity"
	"horizon/internal/repository/dbgen"
)

// IAMSession joins the current active human subject and its tenant placement.
// Machine grants and organizational profile data never belong to a session.
func sessionAccount(row dbgen.IAMSessionRow) *genidentity.AccountRecord {
	return &genidentity.AccountRecord{
		ID: row.AccountID, Username: row.Username, FullName: row.Username, Status: row.Status, IsAdmin: row.IsAdmin,
		CreatedAt: timeValue(row.CreatedAt), LastLogin: timeValue(row.LastLogin),
		RoleIds: []int64{}, Overrides: []*genidentity.PermissionGrant{}, Memberships: []*genidentity.DepartmentMembership{},
	}
}

// PrincipalForSessionInvocation rebuilds formal and unexpired session-scoped
// temporary authority from storage. Temporary grants remain separate from the
// formal grants used for publishing, approval and persistent delegation.
func (s *Service) PrincipalForSessionInvocation(ctx context.Context, current *Principal, temporary bool) (*Principal, error) {
	session, err := s.repo.q.IAMSession(ctx, current.TokenHash)
	if err != nil || session.TenantID != current.TenantID || session.AccountID != current.Account.ID || current.Account.DepartmentID != 0 ||
		session.IdentityBindingID.String() != current.IdentityBindingID || !CSRFMatches(current, session.CsrfToken) {
		return nil, problem("unauthenticated")
	}
	principal, err := s.newWorkPrincipal(ctx, sessionAccount(session), session.TenantID, session.PrincipalID, session.LoginAccountID, session.MembershipID, session.IdentityBindingID)
	if err != nil {
		return nil, err
	}
	if principal.SubjectID != current.SubjectID || principal.LoginAccountID != current.LoginAccountID || principal.MembershipID != current.MembershipID || principal.ActingOrganization.OrganizationID != current.ActingOrganization.OrganizationID || principal.ActingOrganization.Portal != current.ActingOrganization.Portal {
		return nil, problem("unauthenticated")
	}
	if temporary {
		if err = s.loadTemporary(ctx, principal); err != nil {
			return nil, err
		}
	}
	principal.CSRF = session.CsrfToken
	principal.TokenHash = current.TokenHash
	return principal, nil
}
