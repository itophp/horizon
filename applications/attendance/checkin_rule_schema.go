package attendance

import (
	"maps"

	c "horizon/foundation/kernel/capability/contracts"
)

// All controls, including disabled controls and empty collections, round-trip
// explicitly. Active branches and cross-field constraints are checked on save.
func checkinRangeSchema() *c.Schema {
	return required(fields{"userid": many(number()), "party_id": many(number()), "tagid": many(number())})
}

func checkinConfigSchema() *c.Schema {
	clock := c.Int(0, 172740)
	rest := fields{"rest_begin_time": clock, "rest_end_time": clock}
	slot := fields{
		"time_id": c.Int(1, 99998), "work_sec": clock, "off_work_sec": clock,
		"remind_work_sec": c.Int(-86400, 172740), "remind_off_work_sec": c.Int(-86400, 172740),
		"earliest_work_sec": clock, "latest_work_sec": clock, "earliest_off_work_sec": clock, "latest_off_work_sec": clock,
		"no_need_checkon": c.Bool(), "no_need_checkoff": c.Bool(), "allow_rest": c.Bool(), "rest_times": c.Array(required(rest), 0, 4),
	}
	maps.Copy(slot, rest)
	slots := c.Array(required(slot), 0, 4)
	threshold := fields{"offwork_after_time": c.Int(0, 36000), "onwork_flex_time": c.Int(0, 36000)}
	late := fields{"allow_offwork_after_time": c.Bool(), "timerules": many(required(threshold))}
	maps.Copy(late, threshold)
	flex := fields{
		"allow_flex": c.Bool(), "flex_on_duty_time": c.Int(0, 21600), "flex_off_duty_time": c.Int(0, 21600),
		"max_allow_arrive_early": c.Int(0, 21600), "max_allow_arrive_late": c.Int(0, 21600), "late_rule": required(late),
		"half_day": required(fields{"morning_start": clock, "morning_end": clock, "afternoon_start": clock, "afternoon_end": clock}),
	}
	week := c.Array(c.Int(0, 6), 0, 7)
	group := fields{"workdays": week, "checkintime": slots, "biweekly": required(fields{"enable_weekday_recurrence": c.Bool(), "odd_workdays": week, "even_workdays": week})}
	shift := fields{"schedule_id": count(), "schedule_name": c.Str(1, 40), "time_section": slots}
	maps.Copy(group, flex)
	maps.Copy(shift, flex)
	date := c.Int(-62135596800, 253402300799)
	special := c.Array(required(fields{"type": c.Int(0, 2), "timestamp": date, "begtime": date, "endtime": date, "notes": c.Text(), "checkintime": slots}), 0, 366)
	return required(fields{
		"groupname": c.Str(1, 40), "grouptype": c.Int(1, 3), "range": checkinRangeSchema(), "timezone": c.Text(),
		"checkindate": c.Array(required(group), 0, 7), "schedulelist": c.Array(required(shift), 0, 50), "spe_workdays": special, "spe_offdays": special,
		"allow_checkin_offworkday": c.Bool(), "sync_holidays": c.Bool(), "span_day_time": c.Int(0, 86340), "standard_work_duration": c.Int(-1, 86400),
		"checkin_method_type": c.Int(0, 2), "offwork_interval_time": c.Int(0, 86100), "type": c.Int(0, 3),
		"wifimac_infos": c.Array(required(fields{"wifiname": c.Text(), "wifimac": c.Text()}), 0, 500),
		"loc_infos": c.Array(required(fields{"lat": c.Int(-90000000, 90000000), "lng": c.Int(-180000000, 180000000),
			"loc_title": c.Str(1, 40), "loc_detail": c.Str(1, 40), "distance": c.Int(100, 3000)}), 0, 500),
		"option_out_range": c.Int(0, 2), "sync_out_checkin": c.Bool(), "need_photo": c.Bool(), "note_can_use_local_pic": c.Bool(),
		"use_face_detect": c.Bool(), "open_face_live_detect": c.Bool(), "white_users": many(number()),
		"reporterinfo":           required(fields{"reporters": many(required(fields{"userid": count(), "tagid": count()}))}),
		"allow_apply_offworkday": c.Bool(), "allow_apply_bk_cnt": c.Int(-1, 99), "allow_apply_bk_day_limit": c.Int(-1, 180),
		"buka_limit_next_month": c.Int(-1, 28), "buka_remind": required(fields{"open_remind": c.Bool(), "buka_remind_day": c.Int(0, 30), "buka_remind_month": c.Int(0, 1)}),
		"buka_restriction": c.Int(0, 15), "open_sp_checkin": c.Bool(), "ot_info_v2": checkinOvertimeSchema(),
		"allow_normal_correction": c.Bool(), "leave_half": c.Bool(), "leave_hour": c.Bool(), "managers": many(number()), "devices": many(c.Text()),
		"remind_before": c.Int(-1, 86400), "remind_after": c.Int(-1, 86400), "schedule_managers": many(number()),
		"self_select": c.Bool(), "auto_match": c.Bool(), "allow_swap": c.Bool(),
		"cycles": many(required(fields{"name": c.Text(), "shifts": many(count())})),
		"roster": many(required(fields{"employeeId": number(), "date": dateSchema(), "schedule_id": count()})),
	})
}

func checkinOvertimeSchema() *c.Schema {
	fixed := required(fields{"fix_time_begin_sec": c.Int(0, 172740), "fix_time_end_sec": c.Int(0, 172740)})
	step := required(fields{"ot_time": count(), "rest_time": c.Int(0, 21600)})
	rest := required(fields{"type": c.Int(0, 2), "fix_time_rule_list": c.Array(fixed, 0, 10), "cal_ottime_rule": required(fields{"items": c.Array(step, 0, 5)})})
	day := required(fields{
		"allow_ot": c.Bool(), "type": c.Int(0, 2), "ot_time_range": c.Int(0, 2), "ot_trans_enable": c.Bool(), "ot_trans_type": c.Int(1, 2),
		"apply": required(fields{"restinfo": rest}), "applycheckin": required(fields{"restinfo": rest}),
		"checkin":  required(fields{"ot_time_start": c.Int(0, 43200), "ot_time_min": c.Int(0, 43200), "ot_time_max": c.Int(0, 43200), "restinfo": rest}),
		"vacation": required(fields{"trans_ratio": c.Int(0, 3000), "sync_vacation": c.Bool()}),
	})
	unit := required(fields{"ot_time_unit": c.Int(2, 3), "perday_duration_secs": c.Int(3600, 86400), "rounding_method": c.Int(1, 3), "rounding_precision": c.Int(0, 1), "step_size": count()})
	return required(fields{"workdayconf": day, "restdayconf": day, "holidayconf": day, "time_unit_config": unit})
}
