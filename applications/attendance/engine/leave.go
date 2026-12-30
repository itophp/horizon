package engine

import (
	"errors"
	"slices"
	"time"
)

// Anniversary returns the employee's annual leave period [start, end).
// For a Feb 29 hire HR must choose "feb28" or "mar01" in non-leap years.
// The period does not determine entitlement, first grant, or carryover.
func Anniversary(hire, asOf time.Time, leapRule string) (Span, error) {
	if hire.IsZero() || asOf.IsZero() || asOf.Before(localMinute(hire, 0)) {
		return Span{}, errors.New("annual leave requires a valid date on or after hire")
	}
	anniversary := func(year int) (time.Time, error) {
		date := time.Date(year, hire.Month(), hire.Day(), 0, 0, 0, 0, hire.Location())
		if date.Month() == hire.Month() {
			return date, nil
		}
		switch leapRule {
		case "feb28":
			return date.AddDate(0, 0, -1), nil
		case "mar01":
			return date, nil
		}
		return time.Time{}, errors.New("Feb 29 anniversary policy is required")
	}
	year := asOf.In(hire.Location()).Year()
	start, err := anniversary(year)
	if err != nil {
		return Span{}, err
	}
	if asOf.Before(start) {
		prev, err := anniversary(year - 1)
		if err != nil {
			return Span{}, err
		}
		return Span{prev, start}, nil
	}
	end, err := anniversary(year + 1)
	if err != nil {
		return Span{}, err
	}
	return Span{start, end}, nil
}

// CompExpiry is exclusive. An approval on any day in January is valid
// immediately and expires at local midnight on May 1.
func CompExpiry(approved time.Time) time.Time {
	return time.Date(approved.Year(), approved.Month()+4, 1, 0, 0, 0, 0, approved.Location())
}

type CompBatch struct {
	ID                  string
	Approved            time.Time
	Minutes, Held, Used int // credited (converted) minutes
}

func (b CompBatch) Available(asOf time.Time) int {
	if asOf.Before(b.Approved) || !asOf.Before(CompExpiry(b.Approved)) {
		return 0
	}
	return b.Minutes - b.Held - b.Used
}

type CompShare struct {
	BatchID string
	Minutes int
}

type CompHold struct {
	State    string // held, approved, released or returned
	Shares   []CompShare
	Returned int // cumulative minutes returned after early resumption
}

func indexBatches(batches []CompBatch) (map[string]int, error) {
	index := make(map[string]int, len(batches))
	for i, b := range batches {
		_, duplicate := index[b.ID]
		if b.ID == "" || duplicate || b.Approved.IsZero() || b.Held < 0 || b.Used < 0 || b.Minutes < b.Used || b.Held > b.Minutes-b.Used {
			return nil, errors.New("invalid or duplicate comp leave batch")
		}
		index[b.ID] = i
	}
	return index, nil
}

// ReserveComp reserves the soonest-expiring usable balance first. Batches
// belong to a single employee; the returned slice preserves caller order.
func ReserveComp(batches []CompBatch, asOf time.Time, minutes int) ([]CompBatch, CompHold, error) {
	if asOf.IsZero() || minutes <= 0 {
		return nil, CompHold{}, errors.New("comp leave requires a date and a positive duration")
	}
	if _, err := indexBatches(batches); err != nil {
		return nil, CompHold{}, err
	}
	order := make([]int, len(batches))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return CompExpiry(batches[a].Approved).Compare(CompExpiry(batches[b].Approved))
	})
	updated := slices.Clone(batches)
	hold := CompHold{State: "held"}
	for _, i := range order {
		b := &updated[i]
		if n := min(minutes, b.Available(asOf)); n > 0 {
			b.Held += n
			hold.Shares = append(hold.Shares, CompShare{b.ID, n})
			minutes -= n
			if minutes == 0 {
				return updated, hold, nil
			}
		}
	}
	return nil, CompHold{}, errors.New("insufficient unreserved comp leave")
}

// ResolveComp applies the latest verified result. "approve" converts a hold
// into usage, "release" cancels it and "return" restores unused time following
// early resumption. returnMinutes is cumulative, not an additive event: a
// repeated result cannot credit the same minutes twice.
func ResolveComp(batches []CompBatch, hold CompHold, action string, returnMinutes int) ([]CompBatch, CompHold, error) {
	index, err := indexBatches(batches)
	if err != nil {
		return nil, CompHold{}, err
	}
	if len(hold.Shares) == 0 {
		return nil, CompHold{}, errors.New("comp leave requires a reservation")
	}
	var total int
	for _, s := range hold.Shares {
		if _, ok := index[s.BatchID]; !ok || s.Minutes <= 0 {
			return nil, CompHold{}, errors.New("unknown or invalid comp leave share")
		}
		total += s.Minutes
	}
	updated := slices.Clone(batches)
	switch action {
	case "approve", "release":
		next := "approved"
		if action == "release" {
			next = "released"
		}
		if hold.State == next {
			return updated, hold, nil
		}
		if hold.State != "held" {
			return nil, CompHold{}, errors.New("comp leave is not held")
		}
		for _, s := range hold.Shares {
			b := &updated[index[s.BatchID]]
			if b.Held < s.Minutes {
				return nil, CompHold{}, errors.New("comp leave reservation exceeds held minutes")
			}
			b.Held -= s.Minutes
			if next == "approved" {
				b.Used += s.Minutes
			}
		}
		hold.State = next
	case "return":
		if hold.State != "approved" && hold.State != "returned" || returnMinutes < hold.Returned || returnMinutes > total {
			return nil, CompHold{}, errors.New("invalid comp leave return")
		}
		// Keep earliest-expiring portions spent first, and restore the rest
		// to their original batches. Expired amounts stay unavailable.
		remaining := total
		for _, s := range hold.Shares {
			prior := min(s.Minutes, max(0, hold.Returned-(remaining-s.Minutes)))
			target := min(s.Minutes, max(0, returnMinutes-(remaining-s.Minutes)))
			b := &updated[index[s.BatchID]]
			if b.Used < target-prior {
				return nil, CompHold{}, errors.New("comp leave return exceeds used minutes")
			}
			b.Used -= target - prior
			remaining -= s.Minutes
		}
		hold.Returned = returnMinutes
		if returnMinutes == total {
			hold.State = "returned"
		}
	default:
		return nil, CompHold{}, errors.New("unknown comp leave action")
	}
	return updated, hold, nil
}
