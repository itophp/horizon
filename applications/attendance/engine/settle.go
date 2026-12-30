package engine

import (
	"errors"
	"slices"
	"time"
)

// Settle takes all effective dates for one employee in one calendar month.
// Both pay types share the employee's monthly leave and Saturday obligation.
// Never carry an offset or a half-day remainder across month boundaries.
func Settle(days []DayMetrics) (MonthMetrics, error) {
	if len(days) == 0 {
		return MonthMetrics{}, errors.New("attendance metrics require employment dates")
	}
	ordered := slices.Clone(days)
	slices.SortFunc(ordered, func(a, b DayMetrics) int { return a.Date.Compare(b.Date) })
	first := ordered[0].Date
	out := MonthMetrics{ByPayType: make(map[string]PayMetrics), Leave: make(map[string]LeaveTotal)}
	standards := map[string]int{}
	var target float64
	for i, d := range ordered {
		if d.Date.IsZero() || d.Date.Year() != first.Year() || d.Date.Month() != first.Month() {
			return MonthMetrics{}, errors.New("attendance metrics require dates in one month")
		}
		if i > 0 && d.Date.Day() == ordered[i-1].Date.Day() {
			return MonthMetrics{}, errors.New("attendance metrics contain duplicate dates")
		}
		if d.StandardMinutes <= 0 && !d.Pending {
			return MonthMetrics{}, errors.New("attendance metrics require a standard day")
		}
		if d.Alternating && d.Date.Weekday() == time.Saturday {
			target += (0.5 - d.SaturdayAdjustment) * float64(d.StandardMinutes)
			out.SaturdayMinutes += d.SaturdayMinutes
		}
		for kind, minutes := range d.LeaveMinutes {
			if minutes == 0 {
				continue
			}
			l := out.Leave[kind]
			l.Minutes += minutes
			if v, ok := standards[kind]; ok && v != d.StandardMinutes {
				l.MixedStandard = true
			}
			standards[kind] = d.StandardMinutes
			out.Leave[kind] = l
		}
	}
	out.SaturdayTargetMinutes = max(0, int(target))
	coveredLeave := 0
	otherLeave := false
	for kind, l := range out.Leave {
		// Fold only complete half days, after combining every request.
		l.RemainderMinutes = l.Minutes
		if standard := standards[kind]; standard > 0 && !l.MixedStandard {
			halfDays := 2 * l.Minutes / standard
			l.Days = float64(halfDays) / 2
			l.RemainderMinutes -= halfDays * standard / 2
		}
		out.Leave[kind] = l
		switch kind {
		case "annual", "comp":
			coveredLeave += l.Minutes
		default:
			otherLeave = otherLeave || kind != "personal"
		}
	}

	// Chronological work satisfies the Saturday quota once. An approved
	// Saturday overtime span is not an independent second source.
	out.Days = ordered
	saturdayDue := out.SaturdayTargetMinutes
	var lastSaturday *DayMetrics
	for i := range ordered {
		d := &ordered[i]
		if d.Alternating && d.Date.Weekday() == time.Saturday && !d.Makeup {
			lastSaturday = d
			normal := min(saturdayDue, d.SaturdayMinutes)
			saturdayDue -= normal
			d.RequiredMinutes += normal
			extra := d.SaturdayMinutes - normal
			d.ExtraMinutes += extra
			d.NormalMinutes -= extra
		}
		// Holds are in source work minutes. If the source is corrected
		// below an existing hold it cannot be allocated again.
		if d.ReservedMinutes > d.ExtraMinutes {
			d.Pending, d.Issue = true, "review"
			d.ReservedMinutes = d.ExtraMinutes
		}
		if d.PayType == "monthly" && d.PaidOvertime && d.MandatoryPay {
			d.PayableMinutes = d.ExtraMinutes - d.ReservedMinutes
			d.ReservedMinutes = d.ExtraMinutes
		}
	}
	if lastSaturday != nil {
		lastSaturday.RequiredMinutes += saturdayDue
	}
	// Use work within each pay type first, then settle any outstanding
	// personal leave from the other type. Ordering the dates only controls
	// how the monthly total is traced; the relative dates of work and
	// leave never determine eligibility.
	applyOffset(ordered, true)
	applyOffset(ordered, false)
	for i := range ordered {
		d := &ordered[i]
		if d.PayType == "monthly" && d.PaidOvertime && !d.MandatoryPay {
			d.PayableMinutes = d.ExtraMinutes - d.ReservedMinutes - d.UsedExtraMinutes
		}
		p := out.ByPayType[d.PayType]
		p.add(*d)
		out.ByPayType[d.PayType] = p
		out.PayMetrics.add(*d)
		if d.LateCount > 0 {
			out.LateDays++
		}
		if d.EarlyCount > 0 {
			out.EarlyDays++
		}
		out.LateSeconds += d.LateSeconds
		out.EarlySeconds += d.EarlySeconds
		out.LateCount += d.LateCount
		out.EarlyCount += d.EarlyCount
	}
	out.FullAttendanceReview = out.PendingDays > 0 || out.LateCount > 3 || out.LateSeconds > 10*60
	out.FullAttendance = !out.FullAttendanceReview && !otherLeave && out.NetPersonalMinutes == 0 &&
		out.NormalMinutes+out.OffsetMinutes+coveredLeave >= out.RequiredMinutes
	return out, nil
}

func applyOffset(days []DayMetrics, samePayType bool) {
	for i := range days {
		target := &days[i]
		due := target.LeaveMinutes["personal"] - target.OffsetMinutes
		for j := 0; j < len(days) && due > 0; j++ {
			source := &days[j]
			if (source.PayType == target.PayType) != samePayType {
				continue
			}
			n := min(due, source.ExtraMinutes-source.ReservedMinutes-source.UsedExtraMinutes)
			source.UsedExtraMinutes += n
			target.OffsetMinutes += n
			due -= n
		}
	}
}

func (p *PayMetrics) add(d DayMetrics) {
	p.ActualMinutes += d.ActualMinutes
	p.NormalMinutes += d.NormalMinutes
	p.ExtraMinutes += d.ExtraMinutes
	p.RequiredMinutes += d.RequiredMinutes
	p.HolidayMinutes += d.HolidayMinutes
	if d.PayType == "monthly" && d.StandardMinutes > 0 {
		p.EffectiveDays += float64(d.NormalMinutes) / float64(d.StandardMinutes)
	}
	p.PersonalMinutes += d.LeaveMinutes["personal"]
	p.OffsetMinutes += d.OffsetMinutes
	p.NetPersonalMinutes += d.LeaveMinutes["personal"] - d.OffsetMinutes
	p.ReservedMinutes += d.ReservedMinutes
	p.UsedExtraMinutes += d.UsedExtraMinutes
	p.RemainingMinutes += d.ExtraMinutes - d.ReservedMinutes - d.UsedExtraMinutes
	p.PayableMinutes += d.PayableMinutes
	if d.Pending {
		p.PendingDays++
	}
}
