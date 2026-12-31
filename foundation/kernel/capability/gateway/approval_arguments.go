package gateway

import (
	"encoding/json"
	"slices"

	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/capability/contracts"
)

type ApprovalCipher interface {
	Seal(tenant, scope, key, raw string) (string, error)
	Unseal(tenant, scope, key, sealed string) (string, error)
}

func (g *Gateway) approvalArguments(tenant, invocation string, def contracts.Definition, input contracts.Input, secureSession string) (json.RawMessage, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, contracts.Invalid("format", "input", "JSON")
	}
	if secureSession == "" && !slices.Contains(def.Tags, contracts.TagSealedApprovalInput) && !def.Input.HasSensitiveFields() {
		return raw, nil
	}
	if g.approvalCipher == nil {
		return nil, contracts.Problem("unavailable")
	}
	sealed, err := g.approvalCipher.Seal(tenant, "approval:"+invocation, approvalSealKey(def.Key(), secureSession), string(raw))
	if err != nil {
		return nil, contracts.Problem("unavailable")
	}
	return json.Marshal(approval.SealedArguments{Ciphertext: sealed, Projection: def.Redact(input), SecureSession: secureSession})
}

func (g *Gateway) openApprovalArguments(card *approval.Approval, def contracts.Definition) (contracts.Input, error) {
	raw := card.Arguments
	var envelope approval.SealedArguments
	sealed := json.Unmarshal(raw, &envelope) == nil && envelope.Ciphertext != ""
	if slices.Contains(def.Tags, contracts.TagSealedApprovalInput) && !sealed {
		return nil, contracts.Invalid("approvalArguments", "approvalId", "")
	}
	if sealed {
		if g.approvalCipher == nil {
			return nil, contracts.Invalid("approvalArguments", "approvalId", "")
		}
		opened, err := g.approvalCipher.Unseal(card.TenantID, "approval:"+card.InvocationID, approvalSealKey(def.Key(), envelope.SecureSession), envelope.Ciphertext)
		if err != nil {
			return nil, contracts.Invalid("approvalArguments", "approvalId", "")
		}
		raw = json.RawMessage(opened)
	}
	var input contracts.Input
	if err := json.Unmarshal(raw, &input); err != nil || (sealed && contracts.Digest(input) != card.Digest) {
		return nil, contracts.Invalid("approvalArguments", "approvalId", "")
	}
	return input, nil
}

func approvalSealKey(key, secureSession string) string {
	if secureSession == "" {
		return key
	}
	return key + ":" + secureSession
}
