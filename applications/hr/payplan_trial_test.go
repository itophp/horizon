package hr

import "testing"

func TestPayPlanSampleRates(t *testing.T) {
	tests := []struct{ basis, rate, quantity, fullDays, rounding, want string }{
		{"monthly", "7200", "23", "23", "halfUp", "7200.00"},
		{"monthly", "7200", "24", "24", "halfUp", "7200.00"},
		{"monthly", "7200", "11.5", "23", "halfUp", "3600.00"},
		{"daily", "300", "23", "", "halfUp", "6900.00"},
		{"daily", "300", "24", "", "halfUp", "7200.00"},
		{"hourly", "30", "450", "", "halfUp", "225.00"},
		{"hour", "0.01", "30", "", "halfUp", "0.01"},
		{"hour", "0.01", "30", "", "truncate", "0.00"},
		{"monthly", "9999999999999.99", "365", "365", "halfUp", "9999999999999.99"},
		{"monthly", "5400", "23", "0", "halfUp", ""},
		{"hourly", "30", "30.5", "", "halfUp", ""},
		{"count", "30", "2.5", "", "halfUp", ""},
		{"daily", "10.234", "1", "", "truncate", ""},
		{"day", "9999999999999.99", "9999999999999.99", "", "halfUp", ""},
	}
	for _, v := range tests {
		got, err := planLine(planRate{Rate: v.rate, Quantity: v.quantity}, v.basis, v.fullDays, v.rounding)
		if (v.want == "") != (err != nil) || err == nil && payAmount(got) != v.want {
			t.Fatalf("planLine(%+v) = %d, %v", v, got, err)
		}
	}
}

func TestPayPlanItemTotals(t *testing.T) {
	d := planDefinition{Code: "A", Name: "Staff", Cost: "Team", Basis: "daily", Incentive: "none", Rounding: "halfUp",
		Sample: planSample{planRate: planRate{Rate: "200", Quantity: "22.5"}, Lines: []planRate{
			{Rate: "60"}, {Rate: "10", Quantity: "12.5"}, {Rate: "210.05"}, {Rate: "480.99"},
		}},
		Items: []payPlanItem{
			{Code: "F", Name: "Fixed", Kind: "allowance", Source: "profile", Unit: "amount"},
			{Code: "L", Name: "Meals", Kind: "allowance", Source: "attendance", Unit: "day"},
			{Code: "D", Name: "Deduct", Kind: "deduction", Source: "tax", Unit: "amount"},
			{Code: "E", Name: "Employer", Kind: "employer", Source: "tax", Unit: "amount"},
		}}
	result, err := planTrial(&d)
	if err != nil || result["gross"] != "4685.00" || result["deduction"] != "210.05" || result["net"] != "4474.95" || result["employer"] != "480.99" {
		t.Fatalf("trial %v, %v", result, err)
	}
	d.Incentive = "included"
	if _, err = planTrial(&d); err == nil {
		t.Fatal("daily basis cannot use performance within a monthly rate")
	}
	d.Incentive = "extra"
	d.Items[3].Code = " F "
	if _, err = planTrial(&d); err == nil {
		t.Fatal("accepted duplicate code")
	}
	d.Items[3].Code = "E"
	d.Items[3].Kind = "bonus"
	if _, err = planTrial(&d); err == nil {
		t.Fatal("accepted tax results as bonus")
	}
}
