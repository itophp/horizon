package engine

import (
	"errors"
	"slices"
	"time"
)

// The caller resolves the policy, its calendar and the limit period as of
// the missing punch. No global three-day/three-use default is applied.
type CorrectionRule struct {
	Days, Limit                             int
	Unlimited, Shared, FromNextDay, ByPoint bool
	Period                                  Span                 // limit period [start, end) containing the missing punch
	States                                  []string             // statuses which consume the allowance
	WorkingDay                              func(time.Time) bool // nil for calendar days
}

type Correction struct {
	ID, State       string
	Date, Submitted time.Time // missing punch and submission, respectively
	Overtime        bool
	Points          int
}

type CorrectionCheck struct {
	Allowed bool
	Used    int    // consumed before this submission
	Reason  string // deadline, limit or empty
}

// CheckCorrection evaluates one employee's application against their own
// history. Each history row represents one request, possibly for many punches.
func CheckCorrection(rule CorrectionRule, item Correction, history []Correction) (CorrectionCheck, error) {
	var check CorrectionCheck
	if item.Date.IsZero() || item.Submitted.IsZero() || rule.Days < 0 || rule.Limit < 0 {
		return check, errors.New("invalid correction date or limit")
	}
	start := localMinute(item.Date, 0)
	submitted := localMinute(item.Submitted.In(start.Location()), 0)
	if submitted.Before(start) {
		return check, errors.New("correction cannot precede its date")
	}
	if rule.FromNextDay {
		start = start.AddDate(0, 0, 1)
	}
	elapsed := 0
	for day := start; !day.After(submitted); day = day.AddDate(0, 0, 1) {
		if rule.WorkingDay == nil || rule.WorkingDay(day) {
			elapsed++
		}
		if elapsed > rule.Days {
			check.Reason = "deadline"
			return check, nil
		}
	}
	if rule.Unlimited {
		check.Allowed = true
		return check, nil
	}
	if !rule.Period.valid() || !rule.Period.contains(item.Date) || len(rule.States) == 0 {
		return check, errors.New("a limited correction needs a period and counted statuses")
	}
	units := func(v Correction) int {
		if rule.ByPoint {
			return v.Points
		}
		return 1
	}
	requested := units(item)
	if requested <= 0 {
		return check, errors.New("a correction needs at least one punch")
	}
	for _, v := range history {
		if item.ID != "" && item.ID == v.ID || !rule.Shared && item.Overtime != v.Overtime ||
			!rule.Period.contains(v.Date) || !slices.Contains(rule.States, v.State) {
			continue
		}
		n := units(v)
		if n <= 0 {
			return check, errors.New("invalid number of historical correction punches")
		}
		check.Used += n
	}
	if requested > rule.Limit-check.Used {
		check.Reason = "limit"
		return check, nil
	}
	check.Allowed = true
	return check, nil
}
