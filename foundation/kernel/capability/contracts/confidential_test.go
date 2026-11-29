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
