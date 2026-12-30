package hr

import (
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestDepartureSettlementRequiresEvidence(t *testing.T) {
	const cutoff = "2026-04-14"
	f := settlementForm{Start: "2026-04-01", Cutoff: cutoff, Attendance: "checked", Days: "0"}
	if err := f.evidence(nil, true); err == nil {
		t.Fatal("missing salary must not be implicitly zero")
	}
	f.Note = "Reviewed, no payable items"
	if err := f.evidence(nil, true); err != nil {
		t.Fatal(err)
	}
	f.Cutoff = "2026-04-12"
	if err := f.period(cutoff, true); err == nil {
		t.Fatal("unexplained cutoff change")
	}
	f.DifferenceReason = "signed statement"
	if err := f.period(cutoff, true); err != nil {
		t.Fatal(err)
	}
	f.Lines = []settlementLine{{Kind: "earning", Name: "base", Amount: "10", Source: "signed", Period: "2026-04"}}
	if err := f.evidence(nil, true); err == nil {
		t.Fatal("missing payroll link")
	}
	rate := settlementRate{PayerID: 1, Day: f.Start, Basis: "hourly"}
	if err := f.evidence([]settlementRate{rate}, true); err == nil {
		t.Fatal("missing rate")
	}
	rate.SalaryID = 1
	if err := f.evidence([]settlementRate{rate}, true); err == nil {
		t.Fatal("days substituted for hours")
	}
	f.Minutes = "60.5"
	if err := f.evidence([]settlementRate{rate}, true); err == nil {
		t.Fatal("fractional minute")
	}
	f.Minutes = "65"
	if err := f.evidence([]settlementRate{rate}, true); err != nil {
		t.Fatal(err)
	}
}
func TestDepartureSettlementAmounts(t *testing.T) {
	f := settlementForm{Start: "2026-04-01", Cutoff: "2026-04-14", Days: "10", FullDays: "20", Minutes: "90"}
	for kind, value := range map[string]string{"earning": "6200.37", "deduction": "500.01", "loan": "123.00", "expense": "356.31"} {
		f.Lines = append(f.Lines, settlementLine{Kind: kind, Name: kind, Amount: value, Source: "receipt", Period: "2026-04"})
	}
	gross, ded, err := f.totals(true)
	if err != nil || gross != 620037 || ded != 50001 {
		t.Fatalf("totals %d - %d: %v", gross, ded, err)
	}
	paid, err := paidTotal([]object{{"amount": "1800.30"}, {"amount": "199.70"}})
	if err != nil || payAmount(gross-ded-paid) != "3700.36" {
		t.Fatal("incorrect remaining balance", paid, err)
	}
	for _, invalid := range []string{"", "-0.01", "42.001", "12e3"} {
		f.Lines[0].Amount = invalid
		if _, _, err := f.totals(true); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	for _, sample := range []struct{ basis, rate, rounding, want string }{
		{"monthly", "6200.37", "halfUp", "3100.19"},
		{"daily", "300.01", "truncate", "3000.10"},
		{"hourly", "12.33", "halfUp", "18.50"},
		{"hourly", "12.33", "truncate", "18.49"},
	} {
		s := settlementSheet{Form: f, Rates: []settlementRate{{SalaryID: 1, Day: f.Start, Basis: sample.basis, Standard: sample.rate, Rounding: sample.rounding}}}
		if got, err := s.trial(); err != nil || got != sample.want {
			t.Fatalf("%s %s: got %q, expected %q: %v", sample.basis, sample.rounding, got, sample.want, err)
		}
		s.Rates = append(s.Rates, settlementRate{SalaryID: 2, Day: "2026-04-12"})
		if got, err := s.trial(); err != nil || got != "" {
			t.Fatal("latest rate was applied across a change in salary")
		}
	}
}

func TestDepartureSettlementContracts(t *testing.T) {
	for _, entry := range (Plugin{}).settlementEntries() {
		d := entry.Definition
		if err := d.Validate(); err != nil {
			t.Fatal(d.Name, err)
		}
		if d.Entity != settlementEntity || !d.ReadOnly && !d.Idempotency.Required {
			t.Fatal("unscoped settlement action", d.Name)
		}
		if d.Name == settlementGetName {
			if !d.Output.Confidential || !d.TransientResult {
				t.Fatal("private result exposed")
			}
		}
		if d.Name == settlementSaveName && !d.Input.Properties["lines"].Confidential {
			t.Fatal("salary lines exposed")
		}
		if d.Name == settlementReviewName || d.Name == settlementPayName {
			if d.Risk != c.RiskHigh || d.Approval != c.ApprovalConfirm {
				t.Fatal("missing explicit review", d.Name)
			}
		}
	}
}
