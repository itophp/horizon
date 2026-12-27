package hr

import "testing"

func TestSalaryValues(t *testing.T) {
	p := payPlan{Basis: "monthly", Incentive: "included", Items: []payPlanItem{{Code: "A", Name: "Transit", Source: "profile"}, {Code: "B", Source: "attendance"}}}
	val := salaryValues{Standard: "4800", Target: "800.1", Fixed: []salaryItem{{Code: "A", Name: "Ignore", Amount: "0"}}}
	got, err := normalizeSalary(p, val)
	if err != nil || got.Standard != "4800.00" || got.Target != "800.10" || len(got.Fixed) != 1 || got.Fixed[0].Name != "Transit" || got.Fixed[0].Amount != "0.00" {
		t.Fatal(got, err)
	}
	for _, test := range []salaryValues{
		{Standard: "4800", Fixed: val.Fixed}, {Standard: "1.003", Target: "1", Fixed: val.Fixed},
		{Standard: "10", Target: "11", Fixed: val.Fixed}, {Standard: "4800", Target: "0"},
		{Standard: "5", Target: "0", Fixed: append(val.Fixed, val.Fixed[0])},
		{Standard: "5", Target: "0", Fixed: append(val.Fixed, salaryItem{Code: "B", Amount: "1"})},
	} {
		if _, err = normalizeSalary(p, test); err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
	p.Incentive = "none"
	if _, err = normalizeSalary(p, val); err == nil {
		t.Fatal("unlinked target")
	}
	p.Incentive = "extra"
	val.Target = "6000"
	if _, err = normalizeSalary(p, val); err != nil {
		t.Fatal(err)
	}
}
