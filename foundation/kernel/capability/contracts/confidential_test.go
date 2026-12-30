package contracts

import "testing"

func TestCapabilityModelInputHidesConfidentialFields(t *testing.T) {
	connection := Object(map[string]*Schema{
		"host": Str(1, 100), "password": Str(1, 100),
	}, "host", "password")
	input := Object(map[string]*Schema{
		"connection": connection, "code": ConfidentialField(Str(6, 6)),
	}, "connection")
	model := input.ModelInput()
	if model.Properties["code"] != nil || model.Properties["connection"].Properties["password"] != nil {
		t.Fatal("model tool exposes a confidential field")
	}
	value := Input{"connection": map[string]any{"host": "mail.example.test"}}
	if model.Validate(value) != nil || !input.NeedsConfidentialInput(value) {
		t.Fatal("a required confidential field should be resolved outside the model")
	}
	if input.Properties["connection"].Properties["password"] == nil {
		t.Fatal("tool projection mutated the original contract")
	}
	dynamic := &Schema{Type: "object", AdditionalProperties: true}
	if !dynamic.NeedsConfidentialInput(Input{"form": map[string]any{"initialPassword": "test-only"}}) {
		t.Fatal("dynamic capability input can carry a password to a composed call")
	}
}

func TestBusinessValuesShareTheModelContractButStayOutOfAudit(t *testing.T) {
	business := Object(map[string]*Schema{"token": BusinessField(Str(1, 64))}, "token")
	input := Object(map[string]*Schema{"preview": business, "title": Str(1, 40)}, "preview")
	values := Input{"preview": map[string]any{"token": "actor-bound digest"}, "title": "plan"}
	if !input.HasSensitiveFields() || input.HasConfidentialFields() || input.NeedsConfidentialInput(values) || input.ModelInput().Validate(values) != nil {
		t.Fatal("an authorized business digest was treated as a credential")
	}
	d := Definition{Input: input, Loggable: []string{"preview", "title"}}
	if got := d.Redact(values); len(got) != 1 || got["title"] != "plan" {
		t.Fatal("sensitive business fields reached the audit log")
	}
	for name, schema := range map[string]*Schema{
		"token": Str(1, 64), "secret": BusinessField(Str(1, 64)), "password": BusinessField(Str(1, 64)),
		"verificationCode": BusinessField(ConfidentialField(Str(1, 64))),
	} {
		s := BusinessField(Object(map[string]*Schema{name: schema}, name))
		if !s.HasConfidentialFields() || s.ModelInput().Properties[name] != nil || !s.NeedsConfidentialInput(Input{}) {
			t.Fatalf("business annotation removed credential protection for %s", name)
		}
	}
}
