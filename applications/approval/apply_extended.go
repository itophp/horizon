package approval

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"horizon/applications/approval/port"
	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
)

// Values are open JSON in the draft contract. Decode only the declared shape
// for this control, never a caller-supplied channel payload.
func decodeObject(raw, dest any) bool {
	if _, ok := raw.(map[string]any); !ok {
		return false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(dest) == nil
}

func maskSensitive(fields []any, values map[string]any) {
	for _, raw := range fields {
		f := raw.(map[string]any)
		key := f["key"].(string)
		switch f["type"] {
		case "bank":
			bank, _ := values[key].(map[string]any)
			if n, ok := bank["accountNumber"].(string); ok {
				digits := []rune(n)
				tail := ""
				if len(digits) > 4 {
					tail = string(digits[len(digits)-4:])
				}
				bank["accountNumber"] = "****" + tail
			}
		case "table":
			rows, _ := values[key].([]any)
			for _, row := range rows {
				v, _ := row.(map[string]any)
				maskSensitive(f["children"].([]any), v)
			}
		}
	}
}

func coordinate(s string, limit float64) bool {
	n, err := strconv.ParseFloat(s, 64)
	_, fraction, _ := strings.Cut(s, ".")
	return err == nil && math.Abs(n) <= limit && !strings.ContainsAny(s, "eEpP") && len(fraction) <= 6
}

var phonePattern = regexp.MustCompile(`^\+?[0-9 ()-]*[0-9][0-9 ()-]*$`)

func (e *applyEncoding) extended(item *port.Content, f applyField, raw any, path string) error {
	invalid := func() error { return c.Invalid("contractMismatch", path, "") }
	switch f.Type {
	case "phone":
		value, ok := raw.(string)
		if !ok || !phonePattern.MatchString(value) {
			return c.Invalid("approvalPhone", path, "")
		}
		item.Text = value
	case "punch":
		var p port.Punch
		if !decodeObject(raw, &p) {
			return invalid()
		}
		_, timeErr := time.Parse(routing.DateTimeLayout, p.Time)
		if (p.Time != "" || e.complete) && timeErr != nil ||
			(p.Direction != "" || e.complete) && p.Direction != "in" && p.Direction != "out" {
			return c.Invalid("approvalPunch", path, "")
		}
		item.Punch = &p
	case "shift":
		var s port.Shift
		if !decodeObject(raw, &s) {
			return invalid()
		}
		_, dateErr := time.Parse(time.DateOnly, s.Date)
		if (s.Date != "" || e.complete) && dateErr != nil ||
			e.complete && (strings.TrimSpace(s.From) == "" || strings.TrimSpace(s.To) == "") {
			return c.Invalid("approvalShift", path, "")
		}
		item.Shift = &s
	case "member", "department", "related":
		values, ok := raw.([]any)
		if !ok || f.Type != "related" && !f.Multiple && len(values) > 1 {
			return invalid()
		}
		if len(values) == 0 && f.Required && e.complete {
			return c.Invalid("required", path, "")
		}
		seen := map[any]bool{}
		for _, v := range values {
			if f.Type == "related" {
				key, ok := v.(string)
				if !ok || key == "" || seen[key] {
					return invalid()
				}
				seen[key] = true
				item.Related = append(item.Related, key)
			} else {
				id, ok := v.(float64)
				if !ok || id < 1 || id > 1<<53-1 || id != math.Trunc(id) || seen[id] {
					return invalid()
				}
				seen[id] = true
				item.Contacts = append(item.Contacts, port.Contact{ID: int64(id)})
			}
		}
	case "location":
		var v port.Location
		if !decodeObject(raw, &v) {
			return invalid()
		}
		if e.complete && (!coordinate(v.Latitude, 90) || !coordinate(v.Longitude, 180) || v.Time <= 0 || strings.TrimSpace(v.Title) == "" || strings.TrimSpace(v.Address) == "") {
			return c.Invalid("approvalLocation", path, "")
		}
		item.Location = &v
	case "bank":
		var v port.BankAccount
		if !decodeObject(raw, &v) {
			return invalid()
		}
		if v.AccountNumber != "" && raw.(map[string]any)["accountNumber"] != v.AccountNumber {
			return invalid()
		}
		if e.complete && (v.AccountType != 1 && v.AccountType != 2 || strings.TrimSpace(v.AccountName) == "" || strings.TrimSpace(v.AccountNumber) == "" || strings.TrimSpace(v.Bank.BankAlias) == "") {
			return c.Invalid("approvalBank", path, "")
		}
		item.Bank = &v
	case "duration", "vacation", "business_trip", "out", "overtime":
		var r struct {
			Begin, End, LeaveKey, Unit string
			Seconds                    int64
			Days                       []struct {
				Date    string
				Seconds int64
			}
		}
		if !decodeObject(raw, &r) {
			return invalid()
		}
		if !e.complete {
			return nil
		}
		if e.zone == nil {
			return c.Problem("unavailable")
		}
		period := func() error { return c.Invalid("approvalPeriod", path, "") }
		unit := f.Unit
		v := &port.TimeRange{Seconds: r.Seconds}
		if f.Type == "vacation" {
			unit = r.Unit
			for _, o := range f.Options {
				if o.Key == r.LeaveKey {
					v.LeaveKey = o.Key
					v.LeaveLabel = o.Label
					break
				}
			}
			if v.LeaveKey == "" {
				return c.Invalid("approvalVacation", path, "")
			}
		} else if r.LeaveKey != "" || r.Unit != "" {
			return invalid()
		}
		if unit != "hour" && unit != "day" {
			return period()
		}
		v.Unit = unit
		parse := func(s string) (time.Time, bool) {
			dt, err := time.ParseInLocation(routing.DateTimeLayout, s, e.zone)
			return dt, err == nil && (unit != "day" || dt.Minute() == 0 && dt.Hour()%12 == 0)
		}
		var ok bool
		v.Begin, ok = parse(r.Begin)
		if !ok {
			return period()
		}
		v.End, ok = parse(r.End)
		if !ok || v.End.Before(v.Begin) || unit == "hour" && v.End.Equal(v.Begin) {
			return period()
		}
		if f.Type == "overtime" && v.End.Sub(v.Begin) > 7*24*time.Hour {
			return period()
		}
		if len(r.Days) > 0 {
			if f.Type == "duration" || r.Seconds != 0 {
				return period()
			}
			step := int64(360)
			if unit == "day" {
				step = 43200
				if f.Type == "overtime" {
					step = 8640
				}
			}
			seen := map[string]bool{}
			for _, d := range r.Days {
				day, err := time.ParseInLocation(time.DateOnly, d.Date, time.FixedZone("UTC+8", 8*3600))
				if err != nil || seen[d.Date] || d.Date < v.Begin.Format(time.DateOnly) || d.Date > v.End.Format(time.DateOnly) || d.Seconds < 0 || d.Seconds%step != 0 {
					return period()
				}
				seen[d.Date] = true
				v.Days = append(v.Days, port.Day{Date: day, Seconds: d.Seconds})
			}
		} else if r.Seconds <= 0 {
			return period()
		}
		item.Range = v
	}
	return nil
}
