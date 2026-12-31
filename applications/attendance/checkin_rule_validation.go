package attendance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
)

// The gateway enforces all scalar types, required fields and simple bounds.
// Validate the relationships between controls, without projecting this
// configuration into the payroll or external check-in rule models.
func validateCheckinConfig(v object) error {
	if str(v, "groupname") == "" {
		return c.Invalid("required", "config.groupname", "")
	}
	zoneID := v["timezone"].(string)
	zone, err := time.LoadLocation(zoneID)
	if zoneID == "" || zoneID == "Local" || err != nil {
		return c.Invalid("attendanceRuleZone", "config.timezone", "")
	}
	mode := integer(v, "grouptype")
	groups := v["checkindate"].([]any)
	if mode != 1 && len(v["spe_workdays"].([]any)) > 0 {
		return checkinBranch("spe_workdays")
	}
	if mode != 3 && integer(v, "checkin_method_type") == 2 {
		return checkinBranch("checkin_method_type")
	}
	if mode == 2 {
		if len(groups) != 0 {
			return checkinBranch("checkindate")
		}
		if v["sync_holidays"] == true {
			return checkinBranch("sync_holidays")
		}
		if err = validateCheckinSchedule(v); err != nil {
			return err
		}
	} else {
		for _, name := range []string{"schedulelist", "cycles", "roster", "schedule_managers"} {
			if len(v[name].([]any)) != 0 {
				return checkinBranch(name)
			}
		}
		if err = validateCheckinWeek(groups, mode == 3); err != nil {
			return err
		}
	}
	if mode == 3 {
		if integer(v, "span_day_time")%60 != 0 {
			return checkinTimeError("span_day_time")
		}
		duration := integer(v, "standard_work_duration")
		if duration != -1 && (duration < 3600 || duration%1800 != 0) {
			return checkinTimeError("standard_work_duration")
		}
	}
	if integer(v, "offwork_interval_time")%300 != 0 {
		return checkinTimeError("offwork_interval_time")
	}
	if err = validateCheckinDates(v, zone); err != nil {
		return err
	}
	if err = validateCheckinMethods(v); err != nil {
		return err
	}
	if err = validateCheckinOvertime(v["ot_info_v2"].(object)); err != nil {
		return err
	}
	if v["allow_apply_offworkday"] == true {
		for _, k := range []string{"allow_apply_bk_cnt", "allow_apply_bk_day_limit", "buka_limit_next_month"} {
			if integer(v, k) == 0 {
				return checkinValue(k)
			}
		}
		if integer(v, "buka_restriction") == 15 && v["allow_normal_correction"] == false {
			return checkinValue("buka_restriction")
		}
		remind := v["buka_remind"].(object)
		if remind["open_remind"] == true {
			month, day := integer(remind, "buka_remind_month"), integer(remind, "buka_remind_day")
			if month == 0 && day < 15 || month == 1 && (day < 1 || day > 26) {
				return checkinValue("buka_remind.buka_remind_day")
			}
		}
	}
	return nil
}

var checkinMAC = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

func validateCheckinMethods(v object) error {
	kind := integer(v, "type")
	if kind == 1 {
		return checkinValue("type")
	}
	if len(v["devices"].([]any)) > 0 {
		return c.Invalid("attendanceRuleReference", "config.devices", "")
	}
	loc, wifi := v["loc_infos"].([]any), v["wifimac_infos"].([]any)
	if kind != 2 && len(loc)+len(wifi) == 0 {
		return checkinValue("wifimac_infos")
	}
	if v["open_face_live_detect"] == true && v["use_face_detect"] != true {
		return checkinBranch("open_face_live_detect")
	}
	seen := map[string]bool{}
	for i, raw := range wifi {
		point := raw.(object)
		name := str(point, "wifiname")
		if name == "" || len([]rune(name)) > 40 {
			return checkinValue(fmt.Sprintf("wifimac_infos[%d].wifiname", i))
		}
		address := strings.ToUpper(strings.ReplaceAll(str(point, "wifimac"), "-", ":"))
		path := fmt.Sprintf("wifimac_infos[%d].wifimac", i)
		if !checkinMAC.MatchString(address) {
			return checkinValue(path)
		}
		if seen[address] {
			return checkinDuplicate(path)
		}
		seen[address] = true
	}
	for i, raw := range loc {
		p := raw.(object)
		d := integer(p, "distance")
		if str(p, "loc_title") == "" || str(p, "loc_detail") == "" || d%100 != 0 || d > 1000 && d%500 != 0 {
			return checkinValue(fmt.Sprintf("loc_infos[%d]", i))
		}
	}
	return nil
}

func validateCheckinOvertime(v object) error {
	for _, key := range []string{"workdayconf", "restdayconf", "holidayconf"} {
		day := v[key].(object)
		if day["allow_ot"] != true {
			continue
		}
		kind := integer(day, "type")
		basis := []string{"applycheckin", "checkin", "apply"}[kind]
		branch := day[basis].(object)
		path := "ot_info_v2." + key + "." + basis
		if basis == "checkin" {
			for _, k := range []string{"ot_time_start", "ot_time_min", "ot_time_max"} {
				if integer(branch, k)%60 != 0 {
					return checkinTimeError(path + "." + k)
				}
			}
			if integer(branch, "ot_time_min") >= integer(branch, "ot_time_max") {
				return checkinTimeError(path + ".ot_time_max")
			}
		}
		if err := validateCheckinDeduction(branch["restinfo"].(object), path+".restinfo"); err != nil {
			return err
		}
	}
	unit := v["time_unit_config"].(object)
	if integer(unit, "perday_duration_secs")%360 != 0 {
		return checkinTimeError("ot_info_v2.time_unit_config.perday_duration_secs")
	}
	round := integer(unit, "rounding_method")
	if round != 1 {
		allowed := []int64{1800, 3600}
		if integer(unit, "ot_time_unit") == 3 {
			allowed = []int64{43200, 86400}
		} else if round == 3 {
			allowed = append(allowed, 7200, 10800, 14400)
		}
		if !slices.Contains(allowed, integer(unit, "step_size")) {
			return checkinTimeError("ot_info_v2.time_unit_config.step_size")
		}
	}
	return nil
}

func validateCheckinDeduction(rest object, path string) error {
	switch integer(rest, "type") {
	case 1:
		rows := rest["fix_time_rule_list"].([]any)
		if len(rows) == 0 {
			return checkinValue(path + ".fix_time_rule_list")
		}
		for i, item := range rows {
			row := item.(object)
			field := fmt.Sprintf("%s.fix_time_rule_list[%d]", path, i)
			start, end := integer(row, "fix_time_begin_sec"), integer(row, "fix_time_end_sec")
			if start%60 != 0 || end%60 != 0 || start >= end || end-start > 86400 {
				return checkinTimeError(field)
			}
			for _, previous := range rows[:i] {
				if start < integer(previous.(object), "fix_time_end_sec") && end > integer(previous.(object), "fix_time_begin_sec") {
					return checkinDuplicate(field)
				}
			}
		}
	case 2:
		tiers := rest["cal_ottime_rule"].(object)["items"].([]any)
		if len(tiers) == 0 {
			return checkinValue(path + ".cal_ottime_rule.items")
		}
		var last int64
		for i, item := range tiers {
			limit, deduction := integer(item.(object), "ot_time"), integer(item.(object), "rest_time")
			if limit%900 != 0 || limit <= last || deduction%900 != 0 || deduction > limit {
				return checkinTimeError(fmt.Sprintf("%s.cal_ottime_rule.items[%d]", path, i))
			}
			last = limit
		}
	}
	return nil
}
