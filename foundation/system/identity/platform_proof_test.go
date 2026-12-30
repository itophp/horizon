package identity

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestPlatformCredentialProofBindsTheSameOperationAndTarget(t *testing.T) {
	s := &Service{}
	entries := append(s.principalEntries(), s.tenantEntries()...)
	operations := []string{"create", "suspend", "disable", "restore", "setSecurity", "tenant.create", "tenant.deactivate", "tenant.restore"}
	verifier := "identity.principal.reauthenticate"
	seenVerifier := false
	for _, entry := range entries {
		d := entry.Definition
		for _, key := range []string{"password", "initialPassword", "factor", "secondaryFactor"} {
			if field := d.Input.Properties[key]; field != nil && !field.Confidential {
				t.Fatalf("%s has an unprotected credential field %s", d.Name, key)
			}
		}
		if d.Name == verifier {
			seenVerifier = true
			required, optional := d.CredentialFields()
			if !slices.Equal(required, []string{"password"}) || !slices.Equal(optional, []string{"factor"}) {
				t.Fatal("expected password and optional second factor in the trusted form")
			}
			continue
		}
		if d.Input.Properties["proof"] == nil {
			continue
		}
		action := strings.TrimPrefix(strings.TrimPrefix(d.Name, "identity."), "principal.")
		fields := map[string]string{"targetTenantId": "targetTenantId", "reason": "reason", "target": "target"}
		if d.Input.Properties["target"] == nil {
			fields["target"] = "targetTenantId"
		}
		if d.Input.Properties["riskLevel"] != nil {
			fields["riskLevel"], fields["securityNotes"] = "riskLevel", "securityNotes"
		}
		proof := d.CredentialProof
		if proof == nil || proof.Capability != verifier || proof.Version != "1.0.0" || proof.Operation != action || !maps.Equal(fields, proof.Fields) {
			t.Fatalf("wrong proof binding for %s", d.Name)
		}
		for _, key := range []string{"proof", "initialPassword"} {
			if _, ok := d.Input.ModelInput().Properties[key]; ok {
				t.Fatalf("%s exposed %s to the model", d.Name, key)
			}
		}
		index := slices.Index(operations, action)
		if index < 0 {
			t.Fatalf("unexpected platform operation %s", action)
		}
		operations = slices.Delete(operations, index, index+1)
	}
	if !seenVerifier || len(operations) != 0 {
		t.Fatal("platform proof coverage incomplete")
	}
}
