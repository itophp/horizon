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

func confidentialField(key string, field *Schema) bool {
	key = strings.ToLower(key)
	return field != nil && field.Confidential || strings.HasSuffix(key, "password") || strings.HasSuffix(key, "proof") ||
		key == "secret" || key == "token" || key == "recoverycode" || key == "recoverycodes"
}

// RequiresWorkbenchForm identifies a protected input that a published Agent
// can request in a human workbench session. The default Agent has no such form.
func (d Definition) RequiresWorkbenchForm() bool {
	return len(d.SecureInputFields) > 0 && slices.Contains(d.Tags, TagWorkbenchWrite)
}

func (d Definition) validSecureInput() bool {
	if d.Input == nil || d.Input.Type != "object" || d.Input.AdditionalProperties || d.ReadOnly || d.Layer != LayerAtomic || !d.Idempotency.Required ||
		d.TransientResult || d.Output == nil || d.Output.HasConfidentialFields() || d.Risk != RiskHigh ||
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
	if s == nil {
		return false
	}
	for key, field := range s.Properties {
		if confidentialField(key, field) || field.HasConfidentialFields() {
			return true
		}
	}
	for _, alternative := range s.AnyOf {
		if alternative.HasConfidentialFields() {
			return true
		}
	}
	return s.Confidential || s.Items.HasConfidentialFields()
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
