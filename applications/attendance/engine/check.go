package engine

import (
	"errors"
	"time"
)

// Check is a next-day check, also usable when late records arrive. It never
// decides attendance credits, lateness, pay or message delivery.
func Check(d Day, now time.Time) (CheckResult, error) {
	_, required, err := d.periods()
	if err != nil {
		return CheckResult{}, err
	}
	if now.IsZero() {
		return CheckResult{}, errors.New("attendance check time is required")
	}
	switch {
	case now.Before(d.start().AddDate(0, 0, 1)):
		return CheckResult{State: "not_due"}, nil
	case !d.Ready || d.UnderReview || d.PayType == "pending" || d.PayType == "":
		return CheckResult{State: "pending"}, nil
	case d.PayType == "hourly":
		return CheckResult{State: "hourly_pending"}, nil
	case required == 0:
		return CheckResult{State: "exempt"}, nil
	case required != wholeDay && (d.SplitMinute <= 0 || d.SplitMinute >= 24*60):
		return CheckResult{}, errors.New("a partial day requires a local morning/afternoon boundary")
	}
	state := d.checkCards(required)
	return CheckResult{
		State:  state,
		Period: periods[required],
		Remind: state == "missing_in" || state == "missing_out" || state == "no_card" && !d.weekend(),
	}, nil
}

// Only unambiguous punches can establish a missing side. Mixed sources can
// arrive in any order. Multiple visits or a cross-date record require review,
// not a choice of first and last punch.
func (d Day) checkCards(required halves) string {
	var in, out time.Time
	for _, card := range d.Cards {
		at := card.At.In(d.Date.Location())
		if card.At.IsZero() || at.Year() != d.Date.Year() || at.YearDay() != d.Date.YearDay() {
			return "review"
		}
		if required != wholeDay {
			beforeSplit := at.Hour()*60+at.Minute() < d.SplitMinute
			if beforeSplit != (required == morning) {
				continue
			}
		}
		switch {
		case card.Direction == "in" && in.IsZero():
			in = at
		case card.Direction == "out" && out.IsZero():
			out = at
		default:
			return "review"
		}
	}
	switch {
	case in.IsZero() && out.IsZero():
		return "no_card"
	case in.IsZero():
		return "missing_in"
	case out.IsZero():
		return "missing_out"
	case !out.After(in):
		return "review"
	default:
		return "clear"
	}
}
