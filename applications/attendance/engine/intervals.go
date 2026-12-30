package engine

import (
	"errors"
	"slices"
	"time"
)

// Keep full instants while matching and combining. Converting each piece
// separately to minutes would lose time when the source contains seconds.
func duration(parts []Span) time.Duration {
	var total time.Duration
	for _, p := range parts {
		total += p.End.Sub(p.Start)
	}
	return total
}

func minutes(parts []Span) int { return int(duration(parts) / time.Minute) }

// union returns a sorted, disjoint copy, without changing the input evidence.
func union(parts []Span) []Span {
	out := slices.Clone(parts)
	slices.SortFunc(out, func(a, b Span) int { return a.Start.Compare(b.Start) })
	n := 0
	for _, p := range out {
		if n == 0 || p.Start.After(out[n-1].End) {
			out[n] = p
			n++
		} else if p.End.After(out[n-1].End) {
			out[n-1].End = p.End
		}
	}
	return out[:n]
}

// intersect and subtract expect both operands in chronological union order.
func intersect(left, right []Span) []Span {
	var out []Span
	for len(left) != 0 && len(right) != 0 {
		a, b := left[0], right[0]
		if b.Start.After(a.Start) {
			a.Start = b.Start
		}
		if b.End.Before(a.End) {
			a.End = b.End
			right = right[1:]
		} else {
			left = left[1:]
		}
		if a.End.After(a.Start) {
			out = append(out, a)
		}
	}
	return out
}

func subtract(parts, cuts []Span) []Span {
	var out []Span
	for _, p := range parts {
		for _, c := range cuts {
			if !c.End.After(p.Start) {
				continue
			}
			if !c.Start.Before(p.End) {
				break
			}
			if c.Start.After(p.Start) {
				out = append(out, Span{p.Start, c.Start})
			}
			p.Start = c.End
		}
		if p.End.After(p.Start) {
			out = append(out, p)
		}
	}
	return out
}

func localMinute(date time.Time, minute int) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d, 0, minute, 0, 0, date.Location())
}

// WorkWindows returns the portions of recurring windows on a civil date,
// including the previous day's overnight continuation.
func WorkWindows(date time.Time, windows []Window) ([]Span, error) {
	day := localMinute(date, 0)
	expanded, err := clockSpans(day, windows)
	if err != nil {
		return nil, err
	}
	return intersect([]Span{{day, day.AddDate(0, 0, 1)}}, expanded), nil
}

func clockSpans(date time.Time, windows []Window) ([]Span, error) {
	var parts []Span
	for _, w := range windows {
		if w.Start < 0 || w.Start >= 1440 || w.End < 0 || w.End > 1440 || w.Start == w.End {
			return nil, errors.New("attendance window has invalid local times")
		}
		end := w.End
		if end < w.Start {
			end += 1440
		}
		// Include the overnight continuation from the preceding civil day.
		for _, offset := range []int{-1440, 0, 1440} {
			start, stop := localMinute(date, w.Start+offset), localMinute(date, end+offset)
			if !stop.After(start) {
				return nil, errors.New("attendance window ends before it starts")
			}
			parts = append(parts, Span{start, stop})
		}
	}
	return union(parts), nil
}

func (s Span) contains(at time.Time) bool {
	return !at.Before(s.Start) && at.Before(s.End)
}

func (s Span) valid() bool {
	return !s.Start.IsZero() && s.End.After(s.Start)
}
