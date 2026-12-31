//go:build integration

package tests

import (
	"reflect"
	"strconv"
	"testing"

	"horizon/applications/attendance"
	c "horizon/foundation/kernel/capability/contracts"
)

const localCheckinVersion = "1.2.1"

func localCheckinFixture(employee int64) hrObj {
	rest := hrObj{"type": 0, "fix_time_rule_list": []any{}, "cal_ottime_rule": hrObj{"items": []any{}}}
	day := hrObj{"allow_ot": true, "type": 2, "ot_time_range": 0, "ot_trans_enable": false, "ot_trans_type": 1,
		"apply": hrObj{"restinfo": rest}, "applycheckin": hrObj{"restinfo": rest},
		"checkin":  hrObj{"ot_time_start": 1800, "ot_time_min": 1800, "ot_time_max": 14400, "restinfo": rest},
		"vacation": hrObj{"trans_ratio": 150, "sync_vacation": true}}
	unit := hrObj{"ot_time_unit": 2, "perday_duration_secs": 28800, "rounding_method": 1, "rounding_precision": 0, "step_size": 3600}
	shift := func(id int, name string) hrObj {
		slots := []any{}
		half := hrObj{"morning_start": 0, "morning_end": 0, "afternoon_start": 0, "afternoon_end": 0}
		if id != 0 {
			slots = []any{hrObj{"time_id": 1, "work_sec": 57600, "off_work_sec": 86400, "remind_work_sec": 57000, "remind_off_work_sec": 86400,
				"earliest_work_sec": 43200, "latest_work_sec": 86340, "earliest_off_work_sec": 57660, "latest_off_work_sec": 100740,
				"no_need_checkon": false, "no_need_checkoff": false, "allow_rest": false, "rest_begin_time": 0, "rest_end_time": 0, "rest_times": []any{}}}
			half = hrObj{"morning_start": 57600, "morning_end": 72000, "afternoon_start": 72000, "afternoon_end": 86400}
		}
		return hrObj{"schedule_id": id, "schedule_name": name, "time_section": slots, "half_day": half,
			"allow_flex": false, "flex_on_duty_time": 0, "flex_off_duty_time": 0, "max_allow_arrive_early": 0, "max_allow_arrive_late": 0,
			"late_rule": hrObj{"allow_offwork_after_time": false, "offwork_after_time": 0, "onwork_flex_time": 0, "timerules": []any{}}}
	}
	return hrObj{
		"groupname": "Night coverage", "grouptype": 2, "timezone": "Asia/Shanghai",
		"range":       hrObj{"userid": []any{employee}, "party_id": []any{}, "tagid": []any{}},
		"checkindate": []any{}, "schedulelist": []any{shift(0, "休息"), shift(1, "晚班")}, "spe_workdays": []any{}, "spe_offdays": []any{},
		"sync_holidays": false, "allow_checkin_offworkday": true, "span_day_time": 18000, "standard_work_duration": -1, "checkin_method_type": 0, "offwork_interval_time": 300,
		"type": 0, "wifimac_infos": []any{hrObj{"wifiname": "Local", "wifimac": "11:22:33:44:55:66"}}, "loc_infos": []any{}, "option_out_range": 0,
		"sync_out_checkin": false, "need_photo": false, "note_can_use_local_pic": true, "use_face_detect": false, "open_face_live_detect": false,
		"white_users": []any{}, "reporterinfo": hrObj{"reporters": []any{}}, "allow_apply_offworkday": true, "allow_apply_bk_cnt": -1,
		"allow_apply_bk_day_limit": -1, "buka_limit_next_month": -1, "buka_restriction": 0, "open_sp_checkin": true,
		"buka_remind":             hrObj{"open_remind": false, "buka_remind_day": 0, "buka_remind_month": 0},
		"ot_info_v2":              hrObj{"workdayconf": day, "restdayconf": day, "holidayconf": day, "time_unit_config": unit},
		"allow_normal_correction": false, "leave_half": false, "leave_hour": false, "managers": []any{}, "devices": []any{}, "remind_before": 600, "remind_after": 0,
		"schedule_managers": []any{}, "self_select": true, "auto_match": false, "allow_swap": true, "cycles": []any{hrObj{"name": "Cycle", "shifts": []any{0, 1}}},
		"roster": []any{hrObj{"employeeId": employee, "date": "2026-09-30", "schedule_id": 0}, hrObj{"employeeId": employee, "date": "2026-10-01", "schedule_id": 1}},
	}
}

func TestAttendanceCheckinRuleIsolation(t *testing.T) {
	// A nil check-in adapter makes any attempted remote lookup fail the test.
	f := attendanceFixture(t, localCheckinVersion, func(p *attendance.Plugin) { p.Checkins = nil })
	employee, err := strconv.ParseInt(insertHRStaff(t, f), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "attendance.checkinRule."
	run := func(name string, in hrObj) hrObj { t.Helper(); return f.run(t, prefix+name, in) }
	reject := func(actor projectActor, name string, in hrObj, code string) {
		t.Helper()
		result, err := f.call(t, actor, prefix+name, in)
		rejected(t, result, err, code)
	}
	config := localCheckinFixture(employee)
	create := hrObj{"config": config}
	inputs := map[string]hrObj{
		"save": create, "get": {"id": 1}, "revisions": {"id": 1}, "list": {},
		"references": {"kind": "people", "ids": []any{employee}}, "members": {"range": config["range"]},
	}
	denied := f.account(t, "checkin-no-access")
	for name, input := range inputs {
		reject(denied, name, input, "forbidden")
	}
	if refs := run("references", inputs["references"]); len(refs["items"].([]any)) != 1 {
		t.Fatal("missing local label")
	}
	if members := run("members", inputs["members"]); members["total"] != float64(1) {
		t.Fatal("missing local member")
	}
	var dept int64
	if err = f.pool.QueryRow(t.Context(), `SELECT (assignment->>'departmentId')::bigint FROM hr_employees WHERE tenant_id='tenant-a' AND id=$1`, employee).Scan(&dept); err != nil {
		t.Fatal(err)
	}
	deptRange := hrObj{"userid": []any{}, "party_id": []any{dept}, "tagid": []any{}}
	if members := run("members", hrObj{"range": deptRange, "keyword": "EMP-100"}); members["total"] != float64(1) {
		t.Fatal("department did not resolve")
	}
	created, err := f.callWith(t, f.root, prefix+"save", create, "local-checkin-1", c.OriginHumanUI)
	succeeded(t, created, err)
	replayed, err := f.callWith(t, f.root, prefix+"save", create, "local-checkin-1", c.OriginHumanUI)
	succeeded(t, replayed, err)
	if !replayed.Replayed || created.InvocationID != replayed.InvocationID || len(created.EventIDs) != 1 {
		t.Fatal("save was not idempotent")
	}
	ack := decodePayload[hrObj](t, created.Data)
	id := ack["id"]
	if ack["revision"] != float64(1) {
		t.Fatal(ack)
	}
	check := func(rev int, want hrObj) {
		t.Helper()
		arg := hrObj{"id": id}
		if rev != 0 {
			arg["revision"] = rev
		}
		if actual := run("get", arg); !reflect.DeepEqual(actual["config"], decodePayload[hrObj](t, want)) {
			t.Fatal("rule or roster changed during round trip")
		}
	}
	check(0, config)
	row := run("list", hrObj{"keyword": "night", "pageSize": 1})["items"].([]any)[0].(hrObj)
	if row["timeSummary"] != "休息, 晚班" || row["scopeName"] != "1 / 0" || len(row) != 7 {
		t.Fatal("wrong summary or private fields leaked")
	}
	change := localCheckinFixture(employee)
	change["groupname"] = "Updated"
	change["range"] = deptRange
	edit := hrObj{"id": id, "expectedRevision": 1, "config": change}
	change["timezone"] = "UTC"
	reject(f.root, "save", edit, "invalid")
	change["timezone"] = "Asia/Shanghai"
	change["managers"] = []any{999999}
	reject(f.root, "save", edit, "invalid")
	change["managers"] = []any{}
	if updated := run("save", edit); updated["revision"] != float64(2) {
		t.Fatal(updated)
	}
	reject(f.root, "save", edit, "conflict")
	check(1, config)
	check(0, change)
	history := run("revisions", hrObj{"id": id, "page": 2, "pageSize": 1})
	if history["total"] != float64(2) || history["items"].([]any)[0].(hrObj)["revision"] != float64(1) {
		t.Fatal(history)
	}
	reject(f.root, "get", hrObj{"id": id, "revision": 3}, "not_found")
	f.requireSameRead(t, f.root, prefix+"get", hrObj{"id": id})
	agent, err := f.callWith(t, denied, prefix+"get", hrObj{"id": id}, "local-checkin-agent", c.OriginAgent)
	rejected(t, agent, err, "forbidden")
	var old int
	if err = f.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM attendance_policies)+(SELECT count(*) FROM attendance_rules)+(SELECT count(*) FROM attendance_holidays)+(SELECT count(*) FROM attendance_periods)`).Scan(&old); err != nil || old != 0 {
		t.Fatalf("legacy tables changed: %d %v", old, err)
	}
	foreign := f.foreignHR(t)
	for _, app := range []struct{ name, version string }{{"wecom", "1.1.0"}, {"approval", "1.7.3"}, {"attendance", localCheckinVersion}} {
		f.ok(t, foreign, "application.runtime.installation.install", hrObj{"pluginId": "builtin:" + app.name, "version": app.version})
		f.ok(t, foreign, "application.runtime.installation.enable", hrObj{"pluginId": "builtin:" + app.name, "revision": 1})
	}
	for _, name := range []string{"get", "revisions"} {
		reject(foreign, name, hrObj{"id": id}, "not_found")
	}
	reject(foreign, "save", create, "invalid")
	for _, name := range []string{"list", "members", "references"} {
		result := decodePayload[hrObj](t, f.ok(t, foreign, prefix+name, inputs[name]).Data)
		if len(result["items"].([]any)) != 0 {
			t.Fatalf("%s leaked across tenants", name)
		}
	}
}

func TestAttendanceCheckinRuleAtomicRevisions(t *testing.T) {
	f := attendanceFixture(t, localCheckinVersion, func(p *attendance.Plugin) { p.Checkins = nil })
	employee, err := strconv.ParseInt(insertHRStaff(t, f), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	const save = "attendance.checkinRule.save"
	config := localCheckinFixture(employee)
	group := config["schedulelist"].([]any)[1].(hrObj)
	group["checkintime"] = group["time_section"]
	for _, k := range []string{"time_section", "schedule_id", "schedule_name"} {
		delete(group, k)
	}
	group["workdays"] = []any{1, 2, 3, 4, 5}
	group["biweekly"] = hrObj{"enable_weekday_recurrence": true, "odd_workdays": []any{0, 2, 3}, "even_workdays": []any{1, 4, 5, 6}}
	config["grouptype"] = 1
	config["checkindate"] = []any{group}
	config["schedulelist"], config["cycles"], config["roster"] = []any{}, []any{}, []any{}
	id := f.run(t, save, hrObj{"config": config})["id"]
	read := func(revision int) hrObj {
		t.Helper()
		return f.run(t, "attendance.checkinRule.get", hrObj{"id": id, "revision": revision})["config"].(hrObj)
	}
	if !reflect.DeepEqual(read(1), decodePayload[hrObj](t, config)) {
		t.Fatal("fixed rule changed")
	}
	config["grouptype"] = 3
	group["checkintime"] = []any{}
	group["biweekly"] = hrObj{"enable_weekday_recurrence": false, "odd_workdays": []any{}, "even_workdays": []any{}}
	group["half_day"] = hrObj{"morning_start": 0, "morning_end": 0, "afternoon_start": 0, "afternoon_end": 0}
	edit := hrObj{"id": id, "expectedRevision": 1, "config": config}
	// Fail the second insert after advancing the head. A failed revision must
	// leave the head, version count and transactional outbox unchanged.
	if _, err = f.pool.Exec(t.Context(), `ALTER TABLE attendance_checkin_rule_revisions ADD CONSTRAINT test_revision_fault CHECK (revision<2)`); err != nil {
		t.Fatal(err)
	}
	result, err := f.call(t, f.root, save, edit)
	if err == nil && result != nil && result.Status == c.StatusSucceeded {
		t.Fatal("unexpected success under injected failure")
	}
	checkCount := func(want int) {
		t.Helper()
		var revision, count, events int
		err := f.pool.QueryRow(t.Context(), `SELECT r.revision,
 (SELECT count(*) FROM attendance_checkin_rule_revisions WHERE rule_id=r.id),
 (SELECT count(*) FROM cap_outbox WHERE tenant_id=r.tenant_id AND event_type='attendance.checkinRule.saved' AND aggregate_id=r.id::text)
 FROM attendance_checkin_rules r WHERE r.id=$1`, id).Scan(&revision, &count, &events)
		if err != nil || revision != want || count != want || events != want {
			t.Fatalf("revision %d, count %d, events %d: %v", revision, count, events, err)
		}
	}
	checkCount(1)
	if _, err = f.pool.Exec(t.Context(), `ALTER TABLE attendance_checkin_rule_revisions DROP CONSTRAINT test_revision_fault`); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	responses := make(chan string, 2)
	for _, key := range []string{"race-1", "race-2"} {
		arg := decodePayload[hrObj](t, edit)
		go func() {
			<-start
			res, err := f.callWith(t, f.root, save, arg, key, c.OriginHumanUI)
			if err != nil {
				responses <- c.Code(err)
				return
			}
			responses <- string(res.Status)
		}()
	}
	close(start)
	counts := map[string]int{}
	for range 2 {
		counts[<-responses]++
	}
	if counts[string(c.StatusSucceeded)] != 1 || counts["conflict"] != 1 {
		t.Fatal(counts)
	}
	checkCount(2)
	if !reflect.DeepEqual(read(2), decodePayload[hrObj](t, config)) {
		t.Fatal("free rule changed")
	}
	if read(1)["grouptype"] != float64(1) {
		t.Fatal("historical fixed rule changed")
	}
}
