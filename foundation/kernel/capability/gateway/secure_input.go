package gateway

import (
	"context"
	"encoding/json"
	"slices"

	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/policy"
	"horizon/foundation/system/identity"
)

func secureSessionKey(p *identity.Principal) string {
	return contracts.Digest(contracts.Input{"session": p.TokenHash, "organization": p.ActingOrganization.OrganizationID, "portal": p.ActingOrganization.Portal})
}

func secureInputSession(ctx context.Context, p *identity.Principal, r Request, d contracts.Definition) string {
	task, ok := CurrentTaskReference(ctx)
	if len(d.SecureInputFields) == 0 || r.Origin != contracts.OriginAgent || p.TokenHash == "" || p.MachineCredentialID() != "" ||
		!ok || task.RunID <= 0 || task.AccountID != p.Account.ID || task.TenantID != p.TenantID || task.IdentityBindingID != p.IdentityBindingID {
		return ""
	}
	public := d.Input.ModelInput()
	if public.Validate(r.Input) != nil || public.NeedsConfidentialInput(r.Input) {
		return ""
	}
	return secureSessionKey(p)
}

// SecureApprovalFields exposes only the field names and only to the session that began the invocation.
func (g *Gateway) SecureApprovalFields(card *approval.Approval, p *identity.Principal) (fields []string, protected bool) {
	var envelope approval.SealedArguments
	if json.Unmarshal(card.Arguments, &envelope) != nil || envelope.SecureSession == "" {
		return nil, false
	}
	if !ownsSecureApproval(card, p, envelope.SecureSession) {
		return nil, true
	}
	entry, ok := g.registry.Resolve(card.Capability, card.Version)
	if !ok {
		return nil, true
	}
	return slices.Clone(entry.Definition.SecureInputFields), true
}

func ownsSecureApproval(card *approval.Approval, p *identity.Principal, key string) bool {
	return p.TokenHash != "" && card.TenantID == p.TenantID && p.Account.ID == card.AccountID &&
		p.IdentityBindingID == card.IdentityBindingID && secureSessionKey(p) == key
}

func (g *Gateway) confirmSecureInput(card *approval.Approval, p *identity.Principal, approve bool, note string, values map[string]string) (contracts.Input, error) {
	var envelope approval.SealedArguments
	if json.Unmarshal(card.Arguments, &envelope) != nil || envelope.SecureSession == "" {
		if len(values) != 0 {
			return nil, contracts.Problem("invalid")
		}
		return nil, nil
	}
	if !ownsSecureApproval(card, p, envelope.SecureSession) {
		return nil, contracts.Problem("forbidden")
	}
	if note != "" || (!approve && len(values) != 0) {
		return nil, contracts.Problem("invalid")
	}
	if !approve {
		return nil, nil
	}
	entry, ok := g.registry.Resolve(card.Capability, card.Version)
	if !ok {
		return nil, contracts.Problem("unavailable")
	}
	d := entry.Definition
	if !d.AllowsOrigin(contracts.OriginAgent) || !p.MayInvoke(d) || policy.Admit(d, callerOf(p), contracts.OriginAgent).Approval != contracts.ApprovalConfirm {
		return nil, contracts.Problem("forbidden")
	}
	if len(d.SecureInputFields) == 0 || len(d.SecureInputFields) != len(values) {
		return nil, contracts.Problem("invalid")
	}
	input, err := g.openApprovalArguments(card, d)
	if err != nil || d.Input.ModelInput().Validate(input) != nil {
		return nil, contracts.Problem("invalid")
	}
	for key, value := range values {
		if !slices.Contains(d.SecureInputFields, key) {
			return nil, contracts.Problem("invalid")
		}
		input[key] = value
	}
	if d.Input.Validate(input) != nil || checkInputAccess(p, d, input) != nil {
		return nil, contracts.Problem("invalid")
	}
	return input, nil
}
