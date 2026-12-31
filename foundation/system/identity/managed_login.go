package identity

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	gen "horizon/foundation/gen/identity"
	"horizon/internal/repository/dbgen"
)

// Managed providers resolve existing directory members at sign-in. They never
// participate in the self-service linking or password removal protocols.
const managedPrefix = "managed:"
const factorPrefix = "factor:"

type ManagedLoginProvider interface {
	Start(ctx context.Context, tenant, state string) (issuer, authorizationURL string, err error)
	Exchange(ctx context.Context, tenant, issuer, code string) (subject string, err error)
	Account(ctx context.Context, tx pgx.Tx, tenant, issuer, subject string) (int64, error)
}

// ConfigureManagedLoginProviders replaces the deployment catalog at assembly time.
func (s *Service) ConfigureManagedLoginProviders(providers map[string]ManagedLoginProvider) error {
	catalog := make(map[string]ManagedLoginProvider, len(providers))
	for id, p := range providers {
		if !providerIDPattern.MatchString(id) || p == nil {
			return errors.New("invalid managed login provider")
		}
		catalog[id] = p
	}
	s.managedLogins = catalog
	return nil
}

func (s *Service) managedFlow(ctx context.Context, q *dbgen.Queries, state, provider, issuer, binding, sealed string) (string, error) {
	browser, err := randomToken()
	if err != nil {
		return "", safe(err)
	}
	err = q.IAMStartFederation(ctx, dbgen.IAMStartFederationParams{StateHash: tokenHash(state), BrowserHash: tokenHash(browser), ProviderID: provider, Issuer: issuer, Purpose: "login", NonceHash: tokenHash(binding), SealedVerifier: sealed})
	if err != nil {
		return "", safe(err)
	}
	return (&http.Cookie{Name: federationCookieName(state), Value: browser, Path: "/api/auth/federation", HttpOnly: true, Secure: s.SecureCookies, SameSite: http.SameSiteLaxMode, MaxAge: 300}).String(), nil
}

func (s *Service) startManagedLogin(ctx context.Context, p ManagedLoginProvider, in *gen.StartFederationPayload) (*gen.FederationStartResult, error) {
	tenant := InteractiveTenant(ctx)
	if in.Purpose != "login" || tenant == "" || s.repo == nil || s.mfaSecrets == nil {
		return nil, invalid("providerUnavailable", "providerId", "")
	}
	state, err := randomToken()
	if err != nil {
		return nil, safe(err)
	}
	issuer, redirect, err := p.Start(ctx, tenant, state)
	if err != nil || issuer == "" || redirect == "" {
		return nil, invalid("providerUnavailable", "providerId", "")
	}
	cookie, err := s.managedFlow(ctx, s.repo.q, state, in.ProviderID, issuer, tenant, "")
	if err != nil {
		return nil, err
	}
	return &gen.FederationStartResult{AuthorizationURL: redirect, Cookie: cookie}, nil
}

// Persist the verified subject only as a sealed, single-use continuation.
// A second-factor request cannot be spent as a fresh authorization code.
func (s *Service) managedChallenge(ctx context.Context, tx pgx.Tx, provider, issuer, subject, login string) (*gen.FederationCompleteResult, error) {
	state, err := randomToken()
	if err != nil {
		return nil, safe(err)
	}
	sealed, err := s.mfaSecrets.Seal("iam", "managed-factor", state, subject)
	if err != nil {
		return nil, problem("unavailable")
	}
	cookie, err := s.managedFlow(ctx, dbgen.New(tx), state, factorPrefix+provider, issuer, InteractiveTenant(ctx)+"\x00"+login, sealed)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, safe(err)
	}
	return &gen.FederationCompleteResult{MfaState: &state, Cookie: &cookie}, nil
}

func (s *Service) CompleteFederationSecondFactor(ctx context.Context, in *gen.CompleteFederationSecondFactorPayload) (*gen.FederationCompleteResult, error) {
	if s.repo == nil || s.mfaSecrets == nil || (in.MfaCode == nil) == (in.RecoveryCode == nil) {
		return nil, problem("unauthenticated")
	}
	req := &http.Request{Header: http.Header{"Cookie": []string{in.Cookie}}}
	cookie, err := req.Cookie(federationCookieName(in.State))
	if err != nil || len(cookie.Value) != 64 {
		return nil, problem("unauthenticated")
	}
	flow, err := s.repo.q.IAMConsumeFederation(ctx, dbgen.IAMConsumeFederationParams{StateHash: tokenHash(in.State), BrowserHash: tokenHash(cookie.Value)})
	if err != nil || flow.Purpose != "login" || !strings.HasPrefix(flow.ProviderID, factorPrefix+managedPrefix) {
		return nil, problem("unauthenticated")
	}
	provider := strings.TrimPrefix(flow.ProviderID, factorPrefix)
	subject, err := s.mfaSecrets.Unseal("iam", "managed-factor", in.State, flow.SealedVerifier)
	if err != nil {
		return nil, problem("unauthenticated")
	}
	if flow.NonceHash == "" {
		return nil, problem("unauthenticated")
	}
	return s.externalLogin(ctx, provider, flow.Issuer, subject, in.MfaCode, in.RecoveryCode, flow.NonceHash)
}

// Resolve the current directory mapping again on the second factor. The
// continuation may only complete for the original tenant and login.
func (s *Service) directoryLogin(ctx context.Context, tx pgx.Tx, id, issuer, subject, realm, factorBinding string) (pgtype.UUID, error) {
	p := s.managedLogins[id]
	if p == nil {
		return pgtype.UUID{}, problem("unauthenticated")
	}
	tenant := InteractiveTenant(ctx)
	account, err := p.Account(ctx, tx, tenant, issuer, subject)
	if err != nil {
		return pgtype.UUID{}, err
	}
	login, err := dbgen.New(tx).IAMLockDirectoryLogin(ctx, dbgen.IAMLockDirectoryLoginParams{
		TenantID: tenant, AccountID: account, Realm: realm,
	})
	if err != nil {
		return pgtype.UUID{}, err
	}
	if factorBinding != "" && factorBinding != tokenHash(tenant+"\x00"+login.String()) {
		return pgtype.UUID{}, problem("unauthenticated")
	}
	return login, nil
}
