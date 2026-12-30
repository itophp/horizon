package tools

import (
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestToolReceiptExcludesSensitiveAndTransientDataFromRecording(t *testing.T) {
	result := envelope{OK: true, Status: "succeeded", InvocationID: "approved-read", Data: map[string]any{"value": "record-content"}}
	for _, tc := range []struct {
		name                string
		field               *contracts.Schema
		transient, recorded bool
	}{
		{"public", contracts.Text(), false, true},
		{"business", contracts.BusinessField(contracts.Text()), false, false},
		{"transient", contracts.Text(), true, false},
		{"protected", contracts.ConfidentialField(contracts.Text()), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := contracts.Definition{Output: contracts.Object(map[string]*contracts.Schema{"value": tc.field}), TransientResult: tc.transient}
			logged := result.recordedOutput(d)
			if strings.Contains(logged, "record-content") != tc.recorded || !strings.Contains(logged, "approved-read") {
				t.Fatal("recording lost the receipt or exposed the payload")
			}
			if tc.field.BusinessData && !strings.Contains(result.String(), "record-content") {
				t.Fatal("recording changed the authorized business result")
			}
		})
	}
}
