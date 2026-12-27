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

func secureTaskMatches(task TaskReference, p *identity.Principal, d contracts.Definition) bool {
	return task.RunID > 0 && task.AccountID == p.Account.ID && task.TenantID == p.TenantID &&
		task.IdentityBindingID == p.IdentityBindingID && (!d.RequiresWorkbenchForm() || task.WorkbenchAgent)
}

func supportsSecureInput(p *identity.Principal, d contracts.Definition) bool {
	return len(d.SecureInputFields) > 0 && p.TokenHash != "" && p.MachineCredentialID() == ""
}

func secureInputSession(ctx context.Context, p *identity.Principal, r Request, d contracts.Definition) string {
	task, ok := CurrentTaskReference(ctx)
	if r.Origin != contracts.OriginAgent || !supportsSecureInput(p, d) || !ok || !secureTaskMatches(task, p, d) {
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
			return nil, contracts.Invalid("secureInputUnexpected", "secureInput", "")
		}
		return nil, nil
	}
	if !ownsSecureApproval(card, p, envelope.SecureSession) {
		return nil, contracts.Problem("forbidden")
	}
	if note != "" || (!approve && len(values) != 0) {
		return nil, contracts.Invalid("secureDecision", "secureInput", "")
	}
	if !approve {
		return nil, nil
	}
	entry, ok := g.registry.Resolve(card.Capability, card.Version)
	if !ok {
		return nil, contracts.Problem("unavailable")
	}
	d := entry.Definition
	if !d.AllowsOrigin(contracts.OriginAgent) || !p.MayInvoke(d) || policy.Admit(d, invocationCaller(p, d), contracts.OriginAgent).Approval != contracts.ApprovalConfirm {
		return nil, contracts.Problem("forbidden")
	}
	if len(d.SecureInputFields) == 0 || len(d.SecureInputFields) != len(values) {
		return nil, contracts.Invalid("secureFields", "secureInput", "")
	}
	input, err := g.openApprovalArguments(card, d)
	if err != nil {
		return nil, err
	}
	if err = d.Input.ModelInput().Validate(input); err != nil {
		return nil, err
	}
	for key, value := range values {
		if !slices.Contains(d.SecureInputFields, key) {
			return nil, contracts.Invalid("secureFields", "secureInput", "")
		}
		input[key] = value
	}
	if err = d.Input.Validate(input); err != nil {
		return nil, err
	}
	if checkInputAccess(p, d, input) != nil {
		return nil, contracts.Invalid("secureFields", "secureInput", "")
	}
	return input, nil
}
