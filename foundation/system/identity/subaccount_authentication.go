package identity

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

const SignedSubaccountTag = "signed-subaccount"

type subaccountContext struct {
	id, keyID, mode string
	capabilities    []string
}

type SubaccountProof struct {
	KeyID, Nonce    string
	Expires         time.Time
	Base, Signature []byte
}

func (p *Principal) SubaccountID() string {
	if p.subaccount == nil {
		return ""
	}
	return p.subaccount.id
}

func (p *Principal) SubaccountKeyID() string {
	if p.subaccount == nil {
		return ""
	}
	return p.subaccount.keyID
}

func (p *Principal) SubaccountAllows(entry registry.Entry) bool {
	return p.subaccount != nil && SubaccountTarget(entry) &&
		(p.subaccount.mode == "inherit" || slices.Contains(p.subaccount.capabilities, entry.Definition.Key()))
}

// SubaccountTarget limits delegated access to explicitly exposed atomic API
// capabilities whose native handler needs no human approval.
func SubaccountTarget(entry registry.Entry) bool {
	d := entry.Definition
	return slices.Contains(d.Tags, SignedSubaccountTag) && !slices.Contains(d.Tags, "internal-only") &&
		!slices.Contains(d.Tags, "system-only") && d.Domain != "identity" && d.Authority() != "" &&
		d.Layer == contracts.LayerAtomic && d.AllowsOrigin(contracts.OriginAPI) &&
		d.Approval == contracts.ApprovalAuto && (d.Risk == contracts.RiskLow || d.Risk == contracts.RiskMedium) &&
		!d.TransientResult && len(d.SecureInputFields) == 0 && (entry.Handler.ExecuteTx != nil || entry.Handler.ExecuteScopedTx != nil)
}

func (s *Service) AuthenticateSubaccount(ctx context.Context, proof SubaccountProof) (*Principal, error) {
	if s.repo == nil || s.Database() == nil {
		return nil, problem("unavailable")
	}
	var keyID pgtype.UUID
	if keyID.Scan(proof.KeyID) != nil || !keyID.Valid || !proof.Expires.After(time.Now()) {
		return nil, problem("unauthenticated")
	}
	var principal *Principal
	err := pgx.BeginFunc(ctx, s.Database(), func(tx pgx.Tx) error {
		bound := s.WithReadQueries(dbgen.New(tx))
		key, err := bound.repo.q.IAMSubaccountSigningKey(ctx, keyID)
		if errors.Is(err, pgx.ErrNoRows) {
			return problem("unauthenticated")
		}
		if err != nil {
			return safe(err)
		}
		if len(key.PublicKey) != ed25519.PublicKeySize || !ed25519.Verify(ed25519.PublicKey(key.PublicKey), proof.Base, proof.Signature) {
			return problem("unauthenticated")
		}
		principal, err = bound.subaccountPrincipal(ctx, keyID, key)
		if err != nil {
			return err
		}
		if err = bound.repo.q.IAMCleanupSubaccountNonces(ctx); err != nil {
			return safe(err)
		}
		if !proof.Expires.After(time.Now()) {
			return problem("unauthenticated")
		}
		count, err := bound.repo.q.IAMConsumeSubaccountNonce(ctx, dbgen.IAMConsumeSubaccountNonceParams{
			KeyID: keyID, Nonce: proof.Nonce, ExpiresAt: pgtype.Timestamptz{Time: proof.Expires, Valid: true},
		})
		if err != nil {
			return safe(err)
		}
		if count == 0 {
			return problem("unauthenticated")
		}
		return nil
	})
	return principal, err
}

func (s *Service) subaccountPrincipal(ctx context.Context, keyID pgtype.UUID, key dbgen.IAMSubaccountSigningKeyRow) (*Principal, error) {
	p, err := s.PrincipalForTask(ctx, key.TenantID, key.AccountID)
	if err != nil {
		return nil, err
	}
	if p.SubjectID != key.PrincipalID.String() || p.MembershipID != key.MembershipID.String() {
		return nil, problem("unauthenticated")
	}
	p.subaccount = &subaccountContext{id: key.SubaccountID.String(), keyID: keyID.String(), mode: key.Mode, capabilities: key.Capabilities}
	return p, nil
}

// RefreshSubaccount restores authorization from the original key. A caller
// supplying transaction-bound queries holds the account/key share locks until commit.
func (s *Service) RefreshSubaccount(ctx context.Context, current *Principal) (*Principal, error) {
	var keyID pgtype.UUID
	if current.subaccount == nil || keyID.Scan(current.subaccount.keyID) != nil || !keyID.Valid {
		return nil, problem("unauthenticated")
	}
	key, err := s.repo.q.IAMSubaccountSigningKey(ctx, keyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem("unauthenticated")
	}
	if err != nil {
		return nil, safe(err)
	}
	if key.SubaccountID.String() != current.subaccount.id || key.TenantID != current.TenantID || key.AccountID != current.Account.ID {
		return nil, problem("unauthenticated")
	}
	return s.subaccountPrincipal(ctx, keyID, key)
}

func AuditSubaccountInvocation(ctx context.Context, q *dbgen.Queries, p *Principal, action, version, trace, outcome string) error {
	if p.subaccount == nil {
		return nil
	}
	authority, _ := json.Marshal(map[string]string{"keyId": p.subaccount.keyID, "capabilityVersion": version, "origin": "api"})
	return q.SecurityAuditAppend(ctx, dbgen.SecurityAuditAppendParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, Action: action, Outcome: outcome, CorrelationID: trace,
		ResourceType: subaccountEntityName, ResourceID: p.subaccount.id, Authority: authority,
	})
}
