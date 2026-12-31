package attendance

import (
	"fmt"
	"time"
	_ "time/tzdata"

	c "horizon/foundation/kernel/capability/contracts"
)

func checkinTimeError(field string) error {
	return c.Invalid("attendanceRuleTime", "config."+field, "")
}
func checkinDuplicate(field string) error {
	return c.Invalid("attendanceRuleDuplicate", "config."+field, "")
}
func checkinBranch(field string) error { return c.Invalid("attendanceRuleBranch", "config."+field, "") }
func checkinValue(field string) error  { return c.Invalid("attendanceRuleValue", "config."+field, "") }

func validateCheckinSlots(slots []any, path string, shift, special bool) error {
	if len(slots) == 0 {
		return c.Invalid("required", "config."+path, "")
	}
	seen := map[int64]bool{}
	var previousEnd, previousWindow int64
	for i, item := range slots {
		slot := item.(object)
		field := fmt.Sprintf("%s[%d]", path, i)
		id := integer(slot, "time_id")
		if seen[id] {
			return checkinDuplicate(field + ".time_id")
		}
		seen[id] = true
		start, end := integer(slot, "work_sec"), integer(slot, "off_work_sec")
		if start%60 != 0 || end%60 != 0 || start > 86400 || end >= 172740 || end-start <= 60 || end-start >= 86400 {
			return checkinTimeError(field + ".off_work_sec")
		}
		if start < previousEnd {
			return checkinDuplicate(field + ".work_sec")
		}
		previousEnd = end
		if special {
			continue
		}
		a, b := integer(slot, "earliest_work_sec"), integer(slot, "latest_work_sec")
		x, y := integer(slot, "earliest_off_work_sec"), integer(slot, "latest_off_work_sec")
		if a%60 != 0 || b%60 != 0 || a > start || b < start || b >= end || shift && i == 0 && start-a > 14400 {
			return checkinTimeError(field + ".earliest_work_sec")
		}
		if x%60 != 0 || y%60 != 0 || x <= start || x > end || y < end {
			return checkinTimeError(field + ".latest_off_work_sec")
		}
		if i > 0 && a <= previousWindow {
			return checkinDuplicate(field + ".earliest_work_sec")
		}
		previousWindow = y
		if slot["allow_rest"] == true {
			last, net := start, end-start
			for j, raw := range append([]any{slot}, slot["rest_times"].([]any)...) {
				p := field
				if j > 0 {
					p = fmt.Sprintf("%s.rest_times[%d]", field, j-1)
				}
				from, to := integer(raw.(object), "rest_begin_time"), integer(raw.(object), "rest_end_time")
				if from%60 != 0 || to%60 != 0 || from <= start || to >= end || from >= to {
					return checkinTimeError(p + ".rest_begin_time")
				}
				if from < last {
					return checkinDuplicate(p + ".rest_begin_time")
				}
				last = to
				net -= to - from
			}
			if net <= 180 {
				return checkinTimeError(field + ".rest_times")
			}
		}
	}
	return nil
}

func validateCheckinWork(v object, path, key string) error {
	slots := v[key].([]any)
	if err := validateCheckinSlots(slots, path+"."+key, key == "time_section", false); err != nil {
		return err
	}
	half := v["half_day"].(object)
	a, b := integer(half, "morning_start"), integer(half, "morning_end")
	x, y := integer(half, "afternoon_start"), integer(half, "afternoon_end")
	if a%60 != 0 || b%60 != 0 || x%60 != 0 || y%60 != 0 || a >= b || b > x || x >= y ||
		a < integer(slots[0].(object), "work_sec") || y > integer(slots[len(slots)-1].(object), "off_work_sec") {
		return checkinTimeError(path + ".half_day")
	}
	if v["allow_flex"] == true {
		first, second := false, false
		for i, k := range []string{"flex_on_duty_time", "flex_off_duty_time", "max_allow_arrive_early", "max_allow_arrive_late"} {
			n := integer(v, k)
			if n%300 != 0 {
				return checkinTimeError(path + "." + k)
			}
			if n > 0 {
				if i < 2 {
					first = true
				} else {
					second = true
				}
			}
		}
		if first == second {
			return checkinBranch(path + ".allow_flex")
		}
	}
	late := v["late_rule"].(object)
	if late["allow_offwork_after_time"] == true {
		tiers := late["timerules"].([]any)
		if len(tiers) == 0 {
			tiers = []any{late}
		}
		for i, raw := range tiers {
			for _, k := range []string{"offwork_after_time", "onwork_flex_time"} {
				n := integer(raw.(object), k)
				if n < 900 || n%900 != 0 {
					if len(late["timerules"].([]any)) == 0 {
						return checkinTimeError(path + ".late_rule." + k)
					}
					return checkinTimeError(fmt.Sprintf("%s.late_rule.timerules[%d].%s", path, i, k))
				}
			}
		}
	}
	return nil
}

func validateCheckinWeek(groups []any, free bool) error {
	if len(groups) == 0 || free && len(groups) != 1 {
		return checkinValue("checkindate")
	}
	var used [2][7]bool
	for i, raw := range groups {
		group := raw.(object)
		path := fmt.Sprintf("checkindate[%d]", i)
		bi := group["biweekly"].(object)
		work := group["workdays"].([]any)
		weeks := [2][]any{work, work}
		if bi["enable_weekday_recurrence"] == true {
			if free {
				return checkinBranch(path + ".biweekly")
			}
			weeks = [2][]any{bi["odd_workdays"].([]any), bi["even_workdays"].([]any)}
		}
		if len(weeks[0])+len(weeks[1]) == 0 {
			return checkinValue(path + ".workdays")
		}
		for w, days := range weeks {
			for _, day := range checkinIDs(days) {
				if used[w][day] {
					return checkinDuplicate(path + ".workdays")
				}
				used[w][day] = true
			}
		}
		if free {
			if len(group["checkintime"].([]any)) != 0 || group["allow_flex"] == true || group["late_rule"].(object)["allow_offwork_after_time"] == true {
				return checkinBranch(path)
			}
		} else if err := validateCheckinWork(group, path, "checkintime"); err != nil {
			return err
		}
	}
	return nil
}

func validateCheckinSchedule(v object) error {
	shifts := map[int64]bool{}
	names := map[string]bool{}
	for i, raw := range v["schedulelist"].([]any) {
		shift := raw.(object)
		path := fmt.Sprintf("schedulelist[%d]", i)
		id, name := integer(shift, "schedule_id"), str(shift, "schedule_name")
		if name == "" {
			return checkinValue(path + ".schedule_name")
		}
		if names[name] || shifts[id] {
			return checkinDuplicate(path)
		}
		names[name], shifts[id] = true, true
		if id == 0 {
			if len(shift["time_section"].([]any)) != 0 {
				return checkinBranch(path + ".time_section")
			}
		} else if err := validateCheckinWork(shift, path, "time_section"); err != nil {
			return err
		}
	}
	if len(shifts) < 2 || !shifts[0] {
		return checkinValue("schedulelist")
	}
	for i, raw := range v["cycles"].([]any) {
		cycle := raw.(object)
		if str(cycle, "name") == "" || len(cycle["shifts"].([]any)) == 0 {
			return checkinValue(fmt.Sprintf("cycles[%d]", i))
		}
		for j, id := range checkinIDs(cycle["shifts"].([]any)) {
			if !shifts[id] {
				return checkinValue(fmt.Sprintf("cycles[%d].shifts[%d]", i, j))
			}
		}
	}
	type assignment struct {
		employee int64
		date     string
	}
	seen := map[assignment]bool{}
	for i, raw := range v["roster"].([]any) {
		cell := raw.(object)
		if !shifts[integer(cell, "schedule_id")] {
			return checkinValue(fmt.Sprintf("roster[%d].schedule_id", i))
		}
		key := assignment{integer(cell, "employeeId"), str(cell, "date")}
		if seen[key] {
			return checkinDuplicate(fmt.Sprintf("roster[%d]", i))
		}
		seen[key] = true
	}
	return nil
}

// Use the rule's timezone to identify the local date. Walk Gregorian dates
// independently of DST: consecutive midnights are not always 86400 seconds apart.
func validateCheckinDates(v object, zone *time.Location) error {
	date := func(epoch int64) (time.Time, bool) {
		t := time.Unix(epoch, 0).In(zone)
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), epoch != 0 && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0
	}
	used := map[time.Time]bool{}
	for _, key := range []string{"spe_workdays", "spe_offdays"} {
		for i, raw := range v[key].([]any) {
			item := raw.(object)
			path := fmt.Sprintf("%s[%d]", key, i)
			first, step := "timestamp", 1
			kind := integer(item, "type")
			if kind == 1 {
				first = "begtime"
			} else if kind == 2 {
				step = 14
			}
			start, ok := date(integer(item, first))
			if !ok {
				return checkinTimeError(path + "." + first)
			}
			end := start
			if kind != 0 {
				end, ok = date(integer(item, "endtime"))
				if !ok || end.Before(start) || end.Sub(start) > 365*24*time.Hour {
					return checkinTimeError(path + ".endtime")
				}
			}
			for d := start; !d.After(end); d = d.AddDate(0, 0, step) {
				if used[d] {
					return checkinDuplicate(path)
				}
				used[d] = true
			}
			slots := item["checkintime"].([]any)
			if key == "spe_workdays" {
				if str(item, "notes") == "" || len(item["notes"].(string)) > 40 {
					return checkinValue(path + ".notes")
				}
				if err := validateCheckinSlots(slots, path+".checkintime", false, true); err != nil {
					return err
				}
			} else if len(slots) != 0 {
				return checkinBranch(path + ".checkintime")
			}
		}
	}
	return nil
}
