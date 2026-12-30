package hr

import (
	"math"
	"strconv"
	"strings"

	c "horizon/foundation/kernel/capability/contracts"
)

type settlementLine struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Period    string `json:"period"`
	Quantity  string `json:"quantity"`
	UnitPrice string `json:"unitPrice"`
	Amount    string `json:"amount"`
	Source    string `json:"source"`
}
type settlementForm struct {
	Start            string           `json:"start"`
	Cutoff           string           `json:"cutoff"`
	DifferenceReason string           `json:"differenceReason"`
	Attendance       string           `json:"attendance"`
	Days             string           `json:"days"`
	FullDays         string           `json:"fullDays"`
	Minutes          string           `json:"minutes"`
	Note             string           `json:"note"`
	Lines            []settlementLine `json:"lines"`
}
type settlementSheet struct {
	Form       settlementForm   `json:"form"`
	Rates      []settlementRate `json:"rates"`
	PayerIDs   []int64          `json:"payerIds"`
	ReviewNote string           `json:"reviewNote"`
}

func (f settlementForm) period(lastDay string, submit bool) error {
	if f.Start != "" {
		if err := parseDay(f.Start, "start"); err != nil {
			return err
		}
	}
	if f.Cutoff != "" {
		if err := parseDay(f.Cutoff, "cutoff"); err != nil {
			return err
		}
	}
	if f.Cutoff != "" && f.Start > f.Cutoff || submit && (f.Start == "" || f.Cutoff == "" || f.Cutoff != lastDay && strings.TrimSpace(f.DifferenceReason) == "") {
		return c.Invalid("hrSettlementPeriod", "cutoff", "")
	}
	return nil
}

func (f settlementForm) evidence(rates []settlementRate, submit bool) error {
	if len(f.Lines) > 0 && (len(rates) == 0 || rates[0].Day > f.Start && f.Start != "") {
		return c.Invalid("hrSettlementPayroll", "lines", "")
	}
	if f.Days != "" {
		if _, ok := payCents(f.Days); !ok {
			return c.Invalid("hrSettlementEvidence", "days", "")
		}
	}
	if f.Minutes != "" {
		if _, err := strconv.ParseUint(f.Minutes, 10, 63); err != nil {
			return c.Invalid("hrSettlementEvidence", "minutes", "")
		}
	}
	if f.FullDays != "" {
		if n, ok := payCents(f.FullDays); !ok || n == 0 {
			return c.Invalid("hrSettlementEvidence", "fullDays", "")
		}
	}
	if !submit {
		return nil
	}
	if strings.TrimSpace(f.Attendance) == "" || f.Days == "" && f.Minutes == "" || len(f.Lines) == 0 && strings.TrimSpace(f.Note) == "" {
		return c.Invalid("hrSettlementEvidence", "attendance", "")
	}
	if len(f.Lines) == 0 {
		return nil
	}
	for _, rate := range rates {
		if rate.SalaryID == 0 {
			return c.Invalid("hrSettlementPayroll", "lines", "")
		}
		if rate.Basis == "hourly" && f.Minutes == "" || rate.Basis != "hourly" && f.Days == "" {
			return c.Invalid("hrSettlementEvidence", "attendance", "")
		}
	}
	return nil
}

// A single segment can reuse the existing salary plan preview. A split
// period needs independently checked units for each segment; never apply the
// latest rate to all days or silently add a preview to manual earnings.
func (s settlementSheet) trial() (string, error) {
	f := s.Form
	if len(s.Rates) != 1 || s.Rates[0].SalaryID == 0 || f.Start == "" || f.Cutoff == "" || s.Rates[0].Day != f.Start {
		return "", nil
	}
	rate := s.Rates[0]
	qty := f.Days
	if rate.Basis == "hourly" {
		qty = f.Minutes
	}
	if qty == "" || rate.Basis == "monthly" && (f.FullDays == "" || f.Start[:7] != f.Cutoff[:7]) {
		return "", nil
	}
	cents, err := planLine(planRate{Rate: rate.Standard, Quantity: qty}, rate.Basis, f.FullDays, rate.Rounding)
	if err != nil {
		return "", c.Invalid("hrSettlementAmount", "lines", "")
	}
	return payAmount(cents), nil
}

// Keep reimbursement and loan balances separate from wages. Deductions
// require their own approved evidence; no asset or loan is deducted implicitly.
func (f settlementForm) totals(submit bool) (gross, deductions int64, err error) {
	for i, line := range f.Lines {
		path := "lines[" + strconv.Itoa(i) + "]"
		if submit && (strings.TrimSpace(line.Name) == "" || strings.TrimSpace(line.Period) == "" || strings.TrimSpace(line.Source) == "") {
			return 0, 0, c.Invalid("hrSettlementEvidence", path, "")
		}
		if line.UnitPrice != "" {
			if _, ok := payCents(line.UnitPrice); !ok {
				return 0, 0, c.Invalid("hrSettlementAmount", path+".unitPrice", "")
			}
		}
		if line.Amount == "" && !submit {
			continue
		}
		cents, ok := payCents(line.Amount)
		if !ok {
			return 0, 0, c.Invalid("hrSettlementAmount", path+".amount", "")
		}
		var total *int64
		switch line.Kind {
		case "earning":
			total = &gross
		case "deduction":
			total = &deductions
		case "loan", "expense":
			continue
		default:
			return 0, 0, c.Invalid("hrSettlementEvidence", path+".kind", "")
		}
		if *total > math.MaxInt64-cents {
			return 0, 0, c.Invalid("hrSettlementAmount", path+".amount", "")
		}
		*total += cents
	}
	return gross, deductions, nil
}

func paidTotal(payments []object) (int64, error) {
	var sum int64
	for _, p := range payments {
		value, ok := payCents(str(p, "amount"))
		if !ok || sum > math.MaxInt64-value {
			return 0, c.Invalid("hrSettlementAmount", "amount", "")
		}
		sum += value
	}
	return sum, nil
}
