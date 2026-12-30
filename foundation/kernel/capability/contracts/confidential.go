package contracts

import (
	"maps"
	"slices"
	"strings"
)

// ConfidentialField marks a field that clients must exchange outside a model conversation.
func ConfidentialField(schema *Schema) *Schema {
	field := *schema
	field.Confidential = true
	return &field
}

// BusinessField protects a business value at rest without creating a second
// permission system. It never clears a credential designation.
func BusinessField(schema *Schema) *Schema {
	field := *schema
	field.BusinessData = true
	return &field
}

func confidentialField(key string, field *Schema) bool {
	key = strings.ToLower(key)
	// A reviewed, actor-bound business digest can be named token. Explicit
	// credentials always take precedence, even inside a business object.
	businessToken := field != nil && field.Type == "string" && field.BusinessData
	return field != nil && field.Confidential || strings.HasSuffix(key, "password") || strings.HasSuffix(key, "proof") ||
		key == "secret" || (key == "token" && !businessToken) || key == "recoverycode" || key == "recoverycodes"
}

// RequiresSecureExchange describes delivery, never a second business grant.
// Optional credentials stay outside the public projection.
func (d Definition) RequiresSecureExchange() bool {
	return d.Output.HasConfidentialFields() || d.Input.NeedsConfidentialInput(Input{})
}

// CredentialFields enumerates trusted input controls in deterministic order.
func (d Definition) CredentialFields() (required, optional []string) {
	if d.Input == nil {
		return nil, nil
	}
	for key, field := range d.Input.Properties {
		if field.Type != "string" || !confidentialField(key, field) {
			continue
		}
		if slices.Contains(d.Input.Required, key) {
			required = append(required, key)
		} else {
			optional = append(optional, key)
		}
	}
	slices.Sort(required)
	slices.Sort(optional)
	return
}

// RequiresWorkbenchForm identifies actions needing the caller's live secure form.
func (d Definition) RequiresWorkbenchForm() bool {
	return d.RequiresSecureExchange()
}

// Derive the controls for required, directly entered credentials. A server
// proof, a one-time secret result and a durable job require their own channel.
func (d Definition) credentialControls() []string {
	if d.Input == nil || d.ReadOnly || !d.AllowsOrigin(OriginAgent) {
		return nil
	}
	for _, key := range d.Input.Required {
		if !confidentialField(key, d.Input.Properties[key]) {
			continue
		}
		name := strings.ToLower(key)
		if !strings.HasSuffix(name, "password") && name != "code" && name != "secret" && name != "token" {
			return nil
		}
		d.SecureInputFields = append(d.SecureInputFields, key)
	}
	if len(d.SecureInputFields) == 0 || !d.validSecureInput() {
		return nil
	}
	return d.SecureInputFields
}

func (d Definition) validSecureInput() bool {
	if d.Input == nil || d.Input.Type != "object" || d.Input.AdditionalProperties || d.ReadOnly || d.Layer != LayerAtomic || !d.Idempotency.Required ||
		d.TransientResult || d.Output == nil || d.Output.HasConfidentialFields() || (d.Risk != RiskHigh && d.Risk != RiskMedium) ||
		(d.Approval != ApprovalAuto && d.Approval != ApprovalConfirm) || slices.Contains(d.Tags, TagSeparatePrincipalApproval) {
		return false
	}
	for _, key := range d.SecureInputFields {
		field := d.Input.Properties[key]
		if field == nil || field.Type != "string" || !confidentialField(key, field) || !slices.Contains(d.Input.Required, key) {
			return false
		}
	}
	for _, key := range d.Input.Required {
		if confidentialField(key, d.Input.Properties[key]) && !slices.Contains(d.SecureInputFields, key) {
			return false
		}
	}
	return true
}

// ModelInput exposes the public portion of the same capability input contract.
func (s *Schema) ModelInput() *Schema {
	if s == nil {
		return nil
	}
	out := *s
	out.ModelProjection = s.BusinessData
	out.Properties = maps.Clone(s.Properties)
	out.Required = slices.Clone(s.Required)
	for key, field := range s.Properties {
		if confidentialField(key, field) || field.UIOnly {
			delete(out.Properties, key)
			out.Required = slices.DeleteFunc(out.Required, func(required string) bool { return required == key })
			continue
		}
		out.Properties[key] = field.ModelInput()
	}
	out.Items = s.Items.ModelInput()
	if len(s.AnyOf) > 0 {
		out.AnyOf = make([]*Schema, len(s.AnyOf))
		for i, alternative := range s.AnyOf {
			out.AnyOf[i] = alternative.ModelInput()
		}
	}
	return &out
}

// HasConfidentialFields indicates that a contract contains protected material.
func (s *Schema) HasConfidentialFields() bool {
	return s.hasProtectedFields(false)
}

// HasSensitiveFields also covers authorized business values which must not
// appear in an audit projection, telemetry or unsealed pending approval.
func (s *Schema) HasSensitiveFields() bool {
	return s.hasProtectedFields(true)
}

func (s *Schema) hasProtectedFields(business bool) bool {
	if s == nil {
		return false
	}
	for key, field := range s.Properties {
		if confidentialField(key, field) || field.hasProtectedFields(business) {
			return true
		}
	}
	for _, alternative := range s.AnyOf {
		if alternative.hasProtectedFields(business) {
			return true
		}
	}
	return s.Confidential || (business && s.BusinessData) || s.Items.hasProtectedFields(business)
}

// NeedsConfidentialInput also recognizes a required field omitted from a model request.
func (s *Schema) NeedsConfidentialInput(value any) bool {
	if s != nil {
		for _, alternative := range s.AnyOf {
			if alternative.NeedsConfidentialInput(value) {
				return true
			}
		}
	}
	switch typed := value.(type) {
	case Input:
		return s.NeedsConfidentialInput(map[string]any(typed))
	case map[string]any:
		for key, v := range typed {
			var field *Schema
			if s != nil {
				field = s.Properties[key]
			}
			if confidentialField(key, field) || field.NeedsConfidentialInput(v) {
				return true
			}
		}
		if s != nil {
			for _, key := range s.Required {
				if confidentialField(key, s.Properties[key]) {
					return true
				}
			}
		}
	case []any:
		var itemSchema *Schema
		if s != nil {
			itemSchema = s.Items
		}
		for _, item := range typed {
			if itemSchema.NeedsConfidentialInput(item) {
				return true
			}
		}
	}
	return s != nil && s.Confidential
}
