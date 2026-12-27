package hr

import (
	"strings"

	c "horizon/foundation/kernel/capability/contracts"
)

type salaryItem struct {
	Code   string `json:"code"`
	Name   string `json:"name,omitempty"`
	Amount string `json:"amount"`
}

type salaryValues struct {
	Standard string       `json:"standard"`
	Target   string       `json:"target,omitempty"`
	Fixed    []salaryItem `json:"fixed"`
}

type salarySnapshot struct {
	salaryValues
	DepartmentID int64  `json:"departmentId"`
	JobID        int64  `json:"jobId,omitempty"`
	Job          string `json:"job"`
	PreviousID   int64  `json:"previousId"`
	Reason       string `json:"reason"`
	Delta        string `json:"delta,omitempty"`
}

func amountField(value string) (string, error) {
	n, ok := payCents(value)
	if !ok {
		return "", c.Invalid("hrSalaryAmount", "standard", "")
	}
	return payAmount(n), nil
}

// Profile amounts must match the chosen version's fixed items one for one.
// Attendance, tax and approved variable inputs belong to later payroll runs.
func normalizeSalary(plan payPlan, values salaryValues) (salaryValues, error) {
	var err error
	values.Standard, err = amountField(values.Standard)
	if err != nil {
		return values, err
	}
	if plan.Incentive == "none" {
		if values.Target != "" {
			return values, c.Invalid("hrSalaryTarget", "target", "")
		}
	} else {
		values.Target, err = amountField(values.Target)
		if err != nil {
			return values, c.Invalid("hrSalaryTarget", "target", "")
		}
		base, _ := payCents(values.Standard)
		target, _ := payCents(values.Target)
		if plan.Incentive == "included" && target > base {
			return values, c.Invalid("hrSalaryTarget", "target", "")
		}
	}
	byCode := make(map[string]string, len(values.Fixed))
	for _, item := range values.Fixed {
		byCode[strings.TrimSpace(item.Code)] = item.Amount
	}
	invalid := c.Invalid("hrSalaryItems", "fixed", "")
	if len(byCode) != len(values.Fixed) {
		return values, invalid
	}
	values.Fixed = []salaryItem{}
	for _, item := range plan.Items {
		if item.Source != "profile" {
			continue
		}
		amount, err := amountField(byCode[item.Code])
		if err != nil {
			return values, invalid
		}
		values.Fixed = append(values.Fixed, salaryItem{item.Code, item.Name, amount})
		delete(byCode, item.Code)
	}
	if len(byCode) != 0 {
		return values, invalid
	}
	return values, nil
}
