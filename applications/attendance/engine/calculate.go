package engine

import (
	"errors"
	"fmt"
	"time"
)

// Calculate applies the company calendar and explicit determinations only.
// A complete pair of punches is not an attendance or hourly determination.
func Calculate(d Day) (Result, error) {
	holiday, required, err := d.periods()
	if err != nil {
		return Result{}, err
	}
	if d.PayType == "pending" || d.PayType == "" {
		return Result{Pending: true}, nil
	}
	r := d.Recognition
	if d.PayType == "hourly" {
		if r == nil {
			return Result{Pending: true}, nil
		}
		if r.Attendance != "" || r.HolidayWork != "" {
			return Result{}, errors.New("day credits do not apply to hourly work")
		}
		start := d.start()
		dayMinutes := int(start.AddDate(0, 0, 1).Sub(start) / time.Minute)
		if r.Minutes < 0 || r.Minutes > dayMinutes || r.HolidayMinutes < 0 || r.HolidayMinutes > r.Minutes {
			return Result{}, errors.New("recognized minutes must fit the day and include holiday minutes")
		}
		if holiday == 0 && r.HolidayMinutes != 0 || holiday == wholeDay && r.HolidayMinutes != r.Minutes {
			return Result{}, errors.New("holiday minutes conflict with the company calendar")
		}
		return Result{Pending: !d.Ready || d.UnderReview, Minutes: r.Minutes, HolidayMinutes: r.HolidayMinutes}, nil
	}

	res := Result{Pending: !d.Ready || d.UnderReview, HolidayDays: holiday.days()}
	if r == nil {
		// No activity needs no individual confirmation only on a fully
		// covered day or weekend, with complete and uncontested evidence.
		res.Pending = res.Pending || d.WorkEvidence || len(d.Cards) != 0 || required != 0 && !d.weekend()
	} else {
		if r.Minutes != 0 || r.HolidayMinutes != 0 {
			return Result{}, errors.New("hourly minutes do not apply to monthly day credits")
		}
		attendance, err := parsePeriod(r.Attendance)
		if err != nil {
			return Result{}, fmt.Errorf("recognized attendance: %w", err)
		}
		work, err := parsePeriod(r.HolidayWork)
		if err != nil {
			return Result{}, fmt.Errorf("recognized holiday work: %w", err)
		}
		if work&^holiday != 0 || attendance&holiday != 0 {
			return Result{}, errors.New("ordinary attendance or holiday work conflicts with the company calendar")
		}
		res.EffectiveDays = attendance.days()
		res.HolidayWorkDays = work.days()
	}
	res.EffectiveDays += res.HolidayDays
	if d.Date.Weekday() == time.Saturday {
		res.SaturdayDays = res.EffectiveDays
	}
	return res, nil
}

// Summarize accepts at most one assignment-resolved day per civil date, for
// one employee in one calendar month. A partial monthly segment earns actual
// credits but has no agreed Saturday target or variance.
func Summarize(days []Day) (Summary, error) {
	if len(days) == 0 {
		return Summary{}, errors.New("attendance summary requires at least one employment date")
	}
	y, m, _ := days[0].Date.Date()
	monthDays := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	var seen [32]bool
	var sum Summary
	monthlyDays, saturdays := 0, 0
	unresolvedSaturday := false
	for _, d := range days {
		if d.Date.Year() != y || d.Date.Month() != m {
			return Summary{}, errors.New("attendance summary spans multiple months")
		}
		if seen[d.Date.Day()] {
			return Summary{}, errors.New("attendance date counted more than once")
		}
		seen[d.Date.Day()] = true
		r, err := Calculate(d)
		if err != nil {
			return Summary{}, fmt.Errorf("%s: %w", d.Date.Format(time.DateOnly), err)
		}
		if d.PayType == "monthly" {
			monthlyDays++
			if d.Date.Weekday() == time.Saturday {
				saturdays++
				unresolvedSaturday = unresolvedSaturday || r.Pending
			}
		}
		if r.Pending {
			sum.PendingDays++
		}
		sum.EffectiveDays += r.EffectiveDays
		sum.SaturdayDays += r.SaturdayDays
		sum.HolidayDays += r.HolidayDays
		sum.HolidayWorkDays += r.HolidayWorkDays
		sum.Minutes += r.Minutes
		sum.HolidayMinutes += r.HolidayMinutes
	}
	sum.Pending = sum.PendingDays > 0
	if monthlyDays == monthDays {
		target := float64(saturdays) / 2
		sum.SaturdayTarget = &target
		if !unresolvedSaturday {
			delta := sum.SaturdayDays - target
			sum.SaturdayDelta = &delta
		}
	}
	return sum, nil
}
