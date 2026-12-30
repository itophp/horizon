package engine

import (
	"errors"
	"slices"
	"time"
)

// Unknown directions from a clock are matched to the nearest expected
// boundary within one hour. An unmatched punch inside a shift remains evidence
// at its real time and needs review instead of being moved to the boundary.
func directionNear(at time.Time, windows []Span) string {
	best, direction := time.Hour, ""
	for _, w := range windows {
		if delta := at.Sub(w.Start).Abs(); delta <= best {
			best, direction = delta, "in"
		}
		if delta := at.Sub(w.End).Abs(); delta < best || delta == best && direction == "" {
			best, direction = delta, "out"
		}
	}
	return direction
}

type punches struct {
	pairs []Span
	today []Card
	issue string
}

func pairCards(input WorkInput, day Span, windows []Span) (punches, error) {
	var p punches
	cards := slices.Concat(input.Cards, input.Adjacent)
	slices.SortFunc(cards, func(a, b Card) int { return a.At.Compare(b.At) })
	var open time.Time
	for i := 0; i < len(cards); {
		card := cards[i]
		card.At = card.At.In(day.Start.Location())
		if card.At.IsZero() {
			return p, errors.New("attendance punch has no time")
		}
		// Exact duplicates from multiple channels remain in raw evidence.
		// A known direction resolves an unknown one at the same instant.
		dir := ""
		for ; i < len(cards) && cards[i].At.Equal(card.At); i++ {
			d := cards[i].Direction
			if d == "" || d == "unknown" {
				continue
			}
			if d != "in" && d != "out" {
				return p, errors.New("attendance punch has invalid direction")
			}
			if dir != "" && d != dir && day.contains(card.At) {
				p.issue = "review"
			}
			dir = d
		}
		if day.contains(card.At) {
			p.today = append(p.today, card)
		}
		if dir == "" {
			dir = directionNear(card.At, windows)
		}
		if !open.IsZero() && !card.At.Before(open.AddDate(0, 0, 1)) {
			// A missing side cannot be joined to a later workday.
			if day.contains(open) {
				p.issue = "missing_out"
			}
			open = time.Time{}
		}
		if dir == "" {
			if open.IsZero() {
				dir = "in"
			} else {
				dir = "out"
			}
		}
		if dir == "in" {
			if open.IsZero() {
				open = card.At
			} else if open.YearDay() != card.At.YearDay() {
				if day.contains(open) {
					p.issue = "missing_out"
				}
				open = card.At
			}
			continue
		}
		if !open.IsZero() {
			p.pairs = append(p.pairs, Span{open, card.At})
			open = time.Time{}
		} else if n := len(p.pairs); n > 0 && p.pairs[n-1].End.YearDay() == card.At.YearDay() {
			// Repeated exits in one block: use the last exit.
			p.pairs[n-1].End = card.At
		} else if day.contains(card.At) {
			p.issue = "missing_in"
		}
	}
	if day.contains(open) {
		p.issue = "missing_out"
	}
	return p, nil
}

func (m *DayMetrics) checkTiming(required, actual []Span, cards []Card, rule WorkRule) {
	if rule.FreePunches > 0 {
		if len(cards) != rule.FreePunches || m.ActualMinutes < rule.RequiredMinutes {
			m.Issue = "review"
		}
		for i := 1; i < len(cards); i++ {
			if cards[i].At.Sub(cards[i-1].At) < time.Duration(rule.MinGapMinutes)*time.Minute {
				m.Issue = "review"
			}
		}
		return
	}
	for i, w := range required {
		inside := intersect(actual, []Span{w})
		if len(inside) == 0 {
			m.Issue = "review"
			continue
		}
		start := w.Start
		if i == 0 && rule.FlexibleUntil > 0 {
			if flex := localMinute(m.Date, rule.FlexibleUntil); flex.After(start) {
				start = flex
			}
		}
		if difference := inside[0].Start.Sub(start); difference > time.Minute {
			m.LateCount++
			m.LateSeconds += int(difference / time.Second)
			if difference > time.Hour {
				m.Issue = "review"
			}
		}
		if difference := w.End.Sub(inside[len(inside)-1].End); difference > 0 {
			m.EarlyCount++
			m.EarlySeconds += int(difference / time.Second)
		}
	}
}
