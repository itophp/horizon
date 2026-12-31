package gateway

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/policy"
	"horizon/foundation/system/identity"
)

func secureSessionKey(p *identity.Principal) string {
	return contracts.Digest(contracts.Input{"session": p.TokenHash, "organization": p.ActingOrganization.OrganizationID, "portal": p.ActingOrganization.Portal})
}

func secureTaskMatches(task TaskReference, p *identity.Principal) bool {
	return task.RunID > 0 && task.AccountID == p.Account.ID && task.TenantID == p.TenantID &&
		task.IdentityBindingID == p.IdentityBindingID
}

func interactiveSession(ctx context.Context, p *identity.Principal) bool {
	return p.TokenHash != "" && p.MachineCredentialID() == "" && p.AgentDelegationID() == "" && !remoteCredential(ctx)
}

func secureInputSession(ctx context.Context, p *identity.Principal, r Request, d contracts.Definition) string {
	task, ok := CurrentTaskReference(ctx)
	if r.Origin != contracts.OriginAgent || !d.RequiresSecureExchange() || !interactiveSession(ctx, p) || !ok || !secureTaskMatches(task, p) {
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
	fields, err := g.exchangeFields(entry.Definition)
	if err != nil {
		return nil, true
	}
	return fields, true
}

func ownsSecureApproval(card *approval.Approval, p *identity.Principal, key string) bool {
	return p.TokenHash != "" && card.TenantID == p.TenantID && p.Account.ID == card.AccountID &&
		p.IdentityBindingID == card.IdentityBindingID && secureSessionKey(p) == key
}

func (g *Gateway) confirmSecureInput(ctx context.Context, card *approval.Approval, p *identity.Principal, approve bool, note string, values map[string]string) (contracts.Input, error) {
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
	decision := policy.Admit(d, invocationCaller(p, d), contracts.OriginAgent)
	if !interactiveSession(ctx, p) || !p.MayInvoke(d) || !decision.Allowed || decision.Approval != contracts.ApprovalAuto || !d.RequiresSecureExchange() {
		return nil, contracts.Problem("forbidden")
	}
	input, err := g.openApprovalArguments(card, d)
	if err != nil {
		return nil, err
	}
	if err = d.Input.ModelInput().Validate(input); err != nil {
		return nil, err
	}
	controls, err := g.exchangeFields(d)
	if err != nil {
		return nil, err
	}
	if values == nil && slices.Contains(controls, "$receive") {
		return nil, contracts.Invalid("secureFields", "secureInput", "")
	}
	for _, key := range controls {
		if key != "$receive" && !strings.HasPrefix(key, "?") {
			if _, ok := values[key]; !ok {
				return nil, contracts.Invalid("secureFields", "secureInput", "")
			}
		}
	}
	direct, optional := d.CredentialFields()
	verify := contracts.Input{}
	for key, value := range values {
		if key == "$receive" || strings.HasPrefix(key, "?") || (!slices.Contains(controls, key) && !slices.Contains(controls, "?"+key)) {
			return nil, contracts.Invalid("secureFields", "secureInput", "")
		}
		if slices.Contains(direct, key) || slices.Contains(optional, key) {
			input[key] = value
		} else {
			verify[key] = value
		}
	}
	if binding := d.CredentialProof; binding != nil {
		if binding.Operation != "" {
			verify["operation"] = binding.Operation
		}
		for dest, src := range binding.Fields {
			if value, exists := input[src]; exists {
				verify[dest] = value
			}
		}
		// Reauthentication is a separate, ordinary invocation by the session
		// owner. No proof, password or second factor enters the model task.
		result, verifyErr := g.Invoke(identity.WithPrincipal(ctx, p), Request{Name: binding.Capability, Version: binding.Version, Origin: contracts.OriginHumanUI, Input: verify})
		if verifyErr != nil {
			return nil, verifyErr
		}
		if result.Status != contracts.StatusSucceeded {
			if result.ErrorCode != "" {
				return nil, contracts.Problem(result.ErrorCode)
			}
			return nil, contracts.Problem("forbidden")
		}
		var receipt struct {
			Proof string `json:"proof"`
		}
		data, err := json.Marshal(result.Data)
		if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.Proof == "" {
			return nil, contracts.Problem("unavailable")
		}
		input["proof"] = receipt.Proof
	}
	if err = d.Input.Validate(input); err != nil {
		return nil, err
	}
	if checkInputAccess(p, d, input) != nil {
		return nil, contracts.Invalid("secureFields", "secureInput", "")
	}
	return input, nil
}

func (g *Gateway) exchangeFields(d contracts.Definition) ([]string, error) {
	required, optional := d.CredentialFields()
	if binding := d.CredentialProof; binding != nil {
		entry, ok := g.registry.Resolve(binding.Capability, binding.Version)
		if !ok {
			return nil, contracts.Problem("unavailable")
		}
		fields, extra := entry.Definition.CredentialFields()
		required = append(slices.DeleteFunc(required, func(key string) bool { return key == "proof" }), fields...)
		optional = append(optional, extra...)
	}
	for _, key := range optional {
		required = append(required, "?"+key)
	}
	if d.Output.HasConfidentialFields() {
		required = append(required, "$receive")
	}
	return required, nil
}
