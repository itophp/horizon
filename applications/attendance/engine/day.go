// Package engine checks missing punches and computes attendance for one
// employee. The caller resolves employment, policy and source coverage first.
package engine

import (
	"errors"
	"fmt"
	"time"
)

// Day uses the local calendar date and location of Date. Half-day fields are
// "" (none), "am", "pm" or "full". SplitMinute is local minutes from midnight.
type Day struct {
	Date         time.Time
	PayType      string
	Holiday      string
	Exempt       string // approved punch exemption, not a credit for time worked
	SplitMinute  int
	Cards        []Card // raw punches and effective corrections, after source deduplication
	Ready        bool   // all expected sources and approvals reconciled
	UnderReview  bool   // unresolved dispute or attribution
	WorkEvidence bool   // approved field work, travel or overtime awaiting determination
	Recognition  *Recognition
}

type Card struct {
	At        time.Time
	Direction string // "in", "out" or unclassified evidence
}

// Recognition records an explicit determination. A nil *Recognition is
// different from a confirmed zero. Hourly durations cover disjoint work
// intervals, already allocated to this employee and date.
type Recognition struct {
	Attendance     string // monthly credit outside the holiday
	HolidayWork    string // monthly work within the holiday, reported separately
	Minutes        int
	HolidayMinutes int // included in Minutes
}

type CheckResult struct {
	State  string `json:"state"`
	Period string `json:"period"`
	Remind bool   `json:"remind"`
}

// Result amounts are confirmed components only. Pending means these are
// provisional, never a determination that an unverified employee worked zero.
type Result struct {
	Pending         bool    `json:"pending"`
	EffectiveDays   float64 `json:"effectiveDays"`
	SaturdayDays    float64 `json:"saturdayDays"`
	HolidayDays     float64 `json:"holidayDays"`
	HolidayWorkDays float64 `json:"holidayWorkDays"`
	Minutes         int     `json:"minutes"`
	HolidayMinutes  int     `json:"holidayMinutes"`
}

type Summary struct {
	Result
	PendingDays    int      `json:"pendingDays"`
	SaturdayTarget *float64 `json:"saturdayTarget"`
	SaturdayDelta  *float64 `json:"saturdayDelta"`
}

// Each bit represents one half of the local civil day. Union handles an
// exemption and a holiday covering the same half without erasing the other.
type halves uint8

const (
	morning   halves = 1
	afternoon halves = 2
	wholeDay         = morning | afternoon
)

var periods = [...]string{"", "am", "pm", "full"}

func parsePeriod(period string) (halves, error) {
	for i, name := range periods {
		if name == period {
			return halves(i), nil
		}
	}
	return 0, errors.New("attendance period must be am, pm, full or empty")
}

func (h halves) days() float64 {
	if h == wholeDay {
		return 1
	}
	if h == 0 {
		return 0
	}
	return 0.5
}

func (d Day) periods() (holiday, required halves, err error) {
	if d.Date.IsZero() {
		return 0, 0, errors.New("attendance date is required")
	}
	switch d.PayType {
	case "monthly", "hourly", "pending", "":
	default:
		return 0, 0, errors.New("unrecognized attendance pay type")
	}
	holiday, err = parsePeriod(d.Holiday)
	if err != nil {
		return 0, 0, fmt.Errorf("company holiday: %w", err)
	}
	exempt, err := parsePeriod(d.Exempt)
	if err != nil {
		return 0, 0, fmt.Errorf("punch exemption: %w", err)
	}
	return holiday, wholeDay &^ (holiday | exempt), nil
}

func (d Day) weekend() bool {
	return d.Date.Weekday() == time.Saturday || d.Date.Weekday() == time.Sunday
}

func (d Day) start() time.Time {
	y, m, day := d.Date.Date()
	return time.Date(y, m, day, 0, 0, 0, 0, d.Date.Location())
}
