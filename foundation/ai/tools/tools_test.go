package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestLargeResultPreservesAuthorizedDataAndWriteReceipt(t *testing.T) {
	text := strings.Repeat("已审核", 6000)
	full := envelope{OK: true, Status: "succeeded", InvocationID: "committed", TraceID: "trace", EventIDs: []string{"changed"}, Replayed: true, Data: text}
	raw := full.String()
	if !strings.Contains(raw, text) {
		t.Fatal("tool adapter reduced the result before the model window was known")
	}
	receipt, ok := ContextReceipt(raw)
	var got envelope
	if !ok || json.Unmarshal([]byte(receipt), &got) != nil || !got.OK || got.Status != full.Status || got.InvocationID != full.InvocationID ||
		got.TraceID != full.TraceID || !got.Replayed || len(got.EventIDs) != 1 || got.Data != nil || got.Issue == nil ||
		got.Issue.Reason != "context_window" || got.ErrorCode != "" {
		t.Fatal("reduced context lost or contradicted the committed write")
	}
	for _, other := range []string{receipt, `{"ok":false,"status":"awaiting_approval","approvalId":42}`, `{"items":[]}`} {
		if _, ok := ContextReceipt(other); ok {
			t.Fatal("rewrote a receipt, approval or unrelated tool result")
		}
	}
}

func TestToolDescriptionsDirectCredentialExchangeToTheSignedInUser(t *testing.T) {
	for _, tc := range []struct {
		name          string
		input, output *contracts.Schema
	}{
		{"password", contracts.Object(map[string]*contracts.Schema{"password": contracts.Text()}, "password"), contracts.Object(nil)},
		{"delivery", contracts.Object(nil), contracts.Object(map[string]*contracts.Schema{"secret": contracts.Text()}, "secret")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &capabilityTool{definition: contracts.Definition{Name: "fixture.secure", Input: tc.input, Output: tc.output}}
			info, err := tool.Info(t.Context())
			if err != nil || !strings.Contains(info.Desc, "secure form") || !strings.Contains(info.Desc, "final receipt") {
				t.Fatalf("missing secure exchange guidance: %v", err)
			}
		})
	}
}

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
