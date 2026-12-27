package hr

import (
	"math/big"
	"strconv"
	"strings"

	c "horizon/foundation/kernel/capability/contracts"
)

type payPlanItem struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Unit    string `json:"unit"`
	Visible bool   `json:"visible"`
}
type payPlan struct {
	ID, PayerID                           int64
	Code, Name, PayType, Basis, Incentive string
	Version                               int64
	Items                                 []payPlanItem
}
type planRate struct {
	Rate     string `json:"rate"`
	Quantity string `json:"quantity,omitempty"`
}
type planSample struct {
	planRate
	FullDays string     `json:"fullDays,omitempty"`
	Lines    []planRate `json:"lines"`
}
type planDefinition struct {
	BaseVersion, PayerID, DepartmentID, JobID                   int64
	Code, Name, EffectiveDate, Basis, Incentive, Rounding, Cost string
	Items                                                       []payPlanItem
	Sample                                                      planSample
}

// A sample uses hundredths of a day or whole minutes. Multiply before
// dividing and round each line once, including when its unit is an hour.
func planLine(rate planRate, unit, fullDays, rounding string) (int64, error) {
	invalid := c.Invalid("hrPayPlanSample", "definition.sample", "")
	amount, ok := payCents(rate.Rate)
	if !ok {
		return 0, invalid
	}
	if unit == "amount" {
		if rate.Quantity != "" {
			return 0, invalid
		}
		return amount, nil
	}
	quantity, ok := payCents(rate.Quantity)
	if !ok {
		return 0, invalid
	}
	divisor := int64(100)
	switch unit {
	case "monthly":
		divisor, ok = payCents(fullDays)
		if !ok || divisor == 0 {
			return 0, invalid
		}
	case "hour", "hourly":
		if quantity%100 != 0 {
			return 0, invalid
		}
		divisor *= 60
	case "count":
		if quantity%100 != 0 {
			return 0, invalid
		}
	}
	total := new(big.Int).Mul(big.NewInt(amount), big.NewInt(quantity))
	if rounding == "halfUp" {
		total.Add(total, big.NewInt(divisor/2))
	}
	total.Quo(total, big.NewInt(divisor))
	if !total.IsInt64() {
		return 0, invalid
	}
	return total.Int64(), nil
}

func planTrial(d *planDefinition) (object, error) {
	d.Name, d.Code, d.Cost = strings.TrimSpace(d.Name), strings.TrimSpace(d.Code), strings.TrimSpace(d.Cost)
	if d.Name == "" || d.Code == "" || d.Cost == "" {
		return nil, c.Invalid("required", "definition", "")
	}
	if d.Incentive == "included" && d.Basis != "monthly" {
		return nil, c.Invalid("hrPayPlanIncentive", "definition.incentive", "")
	}
	if len(d.Items) != len(d.Sample.Lines) || d.Basis != "monthly" && d.Sample.FullDays != "" {
		return nil, c.Invalid("hrPayPlanSample", "definition.sample", "")
	}
	base, err := planLine(d.Sample.planRate, d.Basis, d.Sample.FullDays, d.Rounding)
	if err != nil {
		return nil, err
	}
	gross := big.NewInt(base)
	deduction, employer := new(big.Int), new(big.Int)
	amounts := make([]string, len(d.Items))
	seen := make(map[string]bool)
	for i := range d.Items {
		item := &d.Items[i]
		item.Code, item.Name = strings.TrimSpace(item.Code), strings.TrimSpace(item.Name)
		if item.Name == "" || item.Code == "" || seen[item.Code] ||
			(item.Source == "profile" || item.Source == "tax") && item.Unit != "amount" ||
			item.Source == "attendance" && item.Unit == "amount" ||
			item.Source == "tax" && item.Kind != "employer" && item.Kind != "deduction" {
			return nil, c.Invalid("hrPayPlanItem", "definition.items["+strconv.Itoa(i)+"]", "")
		}
		seen[item.Code] = true
		value, err := planLine(d.Sample.Lines[i], item.Unit, "", d.Rounding)
		if err != nil {
			return nil, err
		}
		amounts[i] = payAmount(value)
		dest := gross
		switch item.Kind {
		case "deduction":
			dest = deduction
		case "employer":
			dest = employer
		}
		dest.Add(dest, big.NewInt(value))
	}
	if !gross.IsInt64() || !deduction.IsInt64() || !employer.IsInt64() {
		return nil, c.Invalid("hrPayPlanSample", "definition.sample", "")
	}
	return object{"sample": d.Sample, "amounts": amounts, "base": payAmount(base), "gross": payAmount(gross.Int64()),
		"deduction": payAmount(deduction.Int64()), "employer": payAmount(employer.Int64()), "net": payAmount(gross.Int64() - deduction.Int64())}, nil
}
