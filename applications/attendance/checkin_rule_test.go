package attendance

import (
	"slices"
	"testing"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestCheckinRuleBoundaries(t *testing.T) {
	for _, entry := range (Plugin{}).checkinRuleEntries() {
		d := entry.Definition
		if err := d.Validate(); err != nil {
			t.Fatalf("%s: %v", d.Name, err)
		}
		if d.Permission != "attendance:manage" || d.Entity != checkinRuleEntity {
			t.Fatal(d.Name)
		}
		if d.Name == checkinRulePrefix+"save" {
			if !d.Input.Properties["config"].BusinessData || d.Input.HasConfidentialFields() || !d.Idempotency.Required || !slices.Equal(d.SuccessEvents, []string{checkinRuleSaved}) || !slices.Equal(d.Writes, []string{checkinRuleEntity, checkinRevisionEntity}) {
				t.Fatal("unsafe check-in write")
			}
		} else if !d.Output.HasSensitiveFields() || d.Output.HasConfidentialFields() || !d.TransientResult {
			t.Fatal("unprotected read", d.Name)
		}
	}
}

func TestCheckinRuleTimeConstraints(t *testing.T) {
	slot := object{"time_id": 1, "work_sec": 32400, "off_work_sec": 61200, "earliest_work_sec": 14400, "latest_work_sec": 61140, "earliest_off_work_sec": 32460, "latest_off_work_sec": 100740,
		"allow_rest": true, "rest_begin_time": 43200, "rest_end_time": 46800, "rest_times": []any{object{"rest_begin_time": 54000, "rest_end_time": 54600}}}
	group := object{"biweekly": object{"enable_weekday_recurrence": true, "odd_workdays": []any{0, 1}, "even_workdays": []any{2}},
		"workdays": []any{}, "checkintime": []any{slot}, "half_day": object{"morning_start": 32400, "morning_end": 46800, "afternoon_start": 46800, "afternoon_end": 61200},
		"allow_flex": true, "max_allow_arrive_late": 1200, "late_rule": object{"allow_offwork_after_time": true, "timerules": []any{
			object{"offwork_after_time": 900, "onwork_flex_time": 900}, object{"offwork_after_time": 1800, "onwork_flex_time": 2700}}}}
	groups := []any{group}
	if err := validateCheckinWeek(groups, false); err != nil {
		t.Fatal(err)
	}
	if got := checkinSummary(object{"grouptype": 1, "checkindate": groups}); got != "09:00–17:00" {
		t.Fatal(got)
	}
	if err := validateCheckinWeek([]any{group, group}, false); err == nil {
		t.Fatal("duplicate weekdays accepted")
	}
	if err := validateCheckinSlots(group["checkintime"].([]any), "time", true, false); err == nil {
		t.Fatal("five hour early window accepted for shift")
	}
	group["flex_on_duty_time"] = 600
	if err := validateCheckinWeek(groups, false); err == nil {
		t.Fatal("both flex modes accepted")
	}
	group["flex_on_duty_time"] = 0
	slot["rest_end_time"] = 54600
	if err := validateCheckinWeek(groups, false); err == nil || c.IssueOf(err).Field != "config.checkindate[0].checkintime[0].rest_times[0].rest_begin_time" {
		t.Fatal("missing row-level overlap", err)
	}
	group["checkintime"] = []any{}
	if err := validateCheckinWeek(groups, true); err == nil {
		t.Fatal("free mode accepted biweekly schedule")
	}
}

func TestCheckinRuleCivilRecurrence(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	stamp := func(day int) int64 { return time.Date(2026, 3, day, 0, 0, 0, 0, zone).Unix() }
	repeat := object{"type": 2, "timestamp": stamp(1), "endtime": stamp(29), "checkintime": []any{}}
	single := object{"type": 0, "timestamp": stamp(14), "checkintime": []any{}}
	v := object{"spe_workdays": []any{}, "spe_offdays": []any{repeat, single}}
	if err = validateCheckinDates(v, zone); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 15, 29} {
		single["timestamp"] = stamp(n)
		if err = validateCheckinDates(v, zone); err == nil {
			t.Fatal("missed occurrence after DST", n)
		}
	}
	single["timestamp"] = stamp(14) + 3600
	if err = validateCheckinDates(v, zone); err == nil {
		t.Fatal("non-midnight accepted")
	}
}

func TestCheckinRuleFreeAndOptions(t *testing.T) {
	v := object{"groupname": "Free", "grouptype": 3, "timezone": "Asia/Shanghai", "type": 0, "standard_work_duration": -1, "span_day_time": 18000,
		"checkindate":            []any{object{"workdays": []any{0, 1, 2}, "biweekly": object{}, "checkintime": []any{}, "late_rule": object{}}},
		"wifimac_infos":          []any{object{"wifiname": "Test", "wifimac": "AA:BB:CC:DD:EE:FF"}},
		"allow_apply_offworkday": true, "allow_normal_correction": false, "allow_apply_bk_cnt": -1, "allow_apply_bk_day_limit": 1, "buka_limit_next_month": 28,
		"buka_remind": object{"open_remind": true, "buka_remind_month": 0, "buka_remind_day": 15},
		"ot_info_v2": object{"workdayconf": object{}, "holidayconf": object{}, "restdayconf": object{},
			"time_unit_config": object{"ot_time_unit": 3, "rounding_method": 2, "step_size": 43200, "perday_duration_secs": 28800}}}
	for _, key := range []string{"schedulelist", "cycles", "roster", "schedule_managers", "spe_workdays", "spe_offdays", "devices", "loc_infos"} {
		v[key] = []any{}
	}
	for _, duration := range []int{-1, 3600, 5400, 86400} {
		v["standard_work_duration"] = duration
		if err := validateCheckinConfig(v); err != nil {
			t.Fatal(duration, err)
		}
	}
	if got := checkinSummary(v); got != "24:00" {
		t.Fatal(got)
	}
	for key, bad := range (object{"standard_work_duration": 0, "span_day_time": 86400 - 1, "open_face_live_detect": true, "buka_restriction": 15, "allow_apply_bk_cnt": 0, "schedulelist": []any{object{}}, "timezone": "Unknown/Zone", "devices": []any{"foreign"}}) {
		old := v[key]
		v[key] = bad
		if err := validateCheckinConfig(v); err == nil {
			t.Error("accepted invalid", key)
		}
		v[key] = old
	}
	v["wifimac_infos"] = append(v["wifimac_infos"].([]any), object{"wifiname": "Duplicate", "wifimac": "aa-bb-cc-dd-ee-ff"})
	if err := validateCheckinConfig(v); err == nil {
		t.Fatal("accepted duplicate BSSID")
	}
}

func TestCheckinRuleDeductionTiers(t *testing.T) {
	second := object{"ot_time": 7200, "rest_time": 1800}
	rest := object{"type": 2, "cal_ottime_rule": object{"items": []any{object{"ot_time": 3600, "rest_time": 900}, second}}}
	if err := validateCheckinDeduction(rest, "rest"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []int{1800, 3600, 7300} {
		second["ot_time"] = bad
		if err := validateCheckinDeduction(rest, "rest"); err == nil {
			t.Fatal("accepted invalid tier", bad)
		}
	}
}
