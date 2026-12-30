package digitalemployees

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
)

func TestAgentEvidence(t *testing.T) {
	raw, err := os.ReadFile("../../docs/requirement-analysis/digital-employees/samples.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite struct{ Cases []struct{ ID, Input string } }
	if err = json.Unmarshal(raw, &suite); err != nil {
		t.Fatal(err)
	}
	for _, c := range suite.Cases {
		if text, found := sampleEvidence[c.ID]; found && text != c.Input {
			t.Errorf("sample %s differs from approved observation", c.ID)
		}
	}
	for key := range mailSamples {
		if sampleEvidence[key] == "" {
			t.Errorf("missing mail %s", key)
		}
	}
	for key := range orderSamples {
		if sampleEvidence[key] == "" {
			t.Errorf("missing order %s", key)
		}
	}
}

func TestSyntheticMail(t *testing.T) {
	for _, tc := range []struct{ sample, action, reason string }{
		{"C01", "handoff", "delivery_request"},
		{"H01", "propose_intake", "fresh_application"},
		{"H02", "split_review", "split_attachments"},
		{"H03", "review", "possible_duplicate"},
		{"H04", "reuse", "existing_receipt"},
		{"H05", "sales_draft", "supplier_review"},
		{"H06", "review", "unclear_intent"},
		{"H07", "ignore", "read_only_notice"},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			got, err := assess("mail", tc.sample)
			want := Finding{Action: tc.action, Reason: tc.reason}
			if err != nil || got != want {
				t.Fatalf("assess(mail, %s) = %+v, %v, want %+v", tc.sample, got, err, want)
			}
		})
	}
}

func TestSyntheticOrder(t *testing.T) {
	for _, tc := range []struct {
		sample string
		want   Finding
	}{
		{"F01", Finding{Action: "follow_up", Reason: "shortfall", Gap: new(int64(20))}},
		{"F02", Finding{Action: "follow_up", Reason: "shortfall", Gap: new(int64(5))}},
		{"F03", Finding{Action: "check_complete", Reason: "check_confirmed", Gap: new(int64(0))}},
		{"F04", Finding{Action: "verify_data", Reason: "stale"}},
		{"F05", Finding{Action: "follow_up", Reason: "shortfall", Gap: new(int64(15))}},
		{"F06", Finding{Action: "follow_up", Reason: "shortfall", Gap: new(int64(32))}},
		{"F07", Finding{Action: "verify_data", Reason: "unit_mismatch"}},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			got, err := assess("order", tc.sample)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("assess(order, %s) = %+v, %v, want %+v", tc.sample, got, err, tc.want)
			}
		})
	}
}

func TestOrderNeedsReliableEvidence(t *testing.T) {
	for _, evidence := range []string{"unknown", "stale", "unit_mismatch"} {
		for _, available := range []*int64{nil, new(int64(100))} {
			got, err := assessOrder(10, available, evidence)
			if err != nil || got != (Finding{Action: "verify_data", Reason: evidence}) {
				t.Errorf("expected no gap for %s, got %+v, %v", evidence, got, err)
			}
		}
	}
	for _, available := range []int64{60, 65} {
		got, err := assessOrder(60, &available, "verified")
		if err != nil || got.Action != "quantity_met" || got.Reason != "quantity_sufficient" || got.Gap == nil || *got.Gap != 0 {
			t.Errorf("quantity alone cannot confirm logistics, got %+v, %v", got, err)
		}
	}
	for _, tc := range []struct{ target, net, gap int64 }{
		{60, 38, 22}, {100, 57, 43}, {70, 56, 14}, {math.MaxInt64, 0, math.MaxInt64},
	} {
		got, err := assessOrder(tc.target, &tc.net, "verified")
		if err != nil || got.Action != "follow_up" || got.Reason != "shortfall" || got.Gap == nil || *got.Gap != tc.gap {
			t.Errorf("expected gap %d from %d and %d, got %+v, %v", tc.gap, tc.target, tc.net, got, err)
		}
	}
}

func TestInvalidSyntheticEvidence(t *testing.T) {
	for _, tc := range []struct{ source, sample string }{
		{"mail", "F01"}, {"order", "H01"}, {"mail", "H99"}, {"order", ""}, {"other", "H01"},
	} {
		if got, err := assess(tc.source, tc.sample); err == nil || got != (Finding{}) {
			t.Errorf("unexpected proposal for %s/%s: %+v, %v", tc.source, tc.sample, got, err)
		}
	}
	for _, tc := range []struct {
		required  int64
		available *int64
		evidence  string
	}{
		{-1, new(int64(0)), "verified"},
		{1, new(int64(-1)), "verified"},
		{1, nil, "verified"},
		{1, new(int64(0)), ""},
	} {
		if got, err := assessOrder(tc.required, tc.available, tc.evidence); err == nil || got != (Finding{}) {
			t.Errorf("unexpected proposal for %+v: %+v, %v", tc, got, err)
		}
	}
	mail := mailFacts{intent: "application", attachments: []attachmentFacts{{state: "complete"}}}
	if got, err := assessMail(mail); err == nil || got != (Finding{}) {
		t.Errorf("an absent duplicate check cannot authorize a proposal: %+v, %v", got, err)
	}
}
