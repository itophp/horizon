//go:build integration

package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"horizon/applications/attendance"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/settings"
)

// Only the local fixture supplies an endpoint. The plugin, Gateway, configuration
// lookup, scope checks and atomic batch writer are the deployed implementations.
func installLegacyHRM(t *testing.T, f *hireFixture, day string) func(string) {
	t.Helper()
	var response atomic.Value
	response.Store("[]")
	installLegacyFeed(t, f, day, func(no string) string {
		if no != "EMP-100" {
			t.Errorf("unexpected employee: %s", no)
		}
		return response.Load().(string)
	})
	return func(data string) { response.Store(data) }
}

func installLegacyFeed(t *testing.T, f *hireFixture, day string, rows func(string) string) {
	t.Helper()
	f.run(t, "application.runtime.installation.install", hrObj{"pluginId": "builtin:legacyhrm", "version": "1.0.0"})
	f.run(t, "application.runtime.installation.enable", hrObj{"pluginId": "builtin:legacyhrm", "revision": 1})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/attendance/att-log/list" || q.Get("startTime") != day+" 00:00:00" || q.Get("endTime") != day+" 23:59:59" || len(q) != 3 || r.Header.Get("AppDataAuthorization") != "" {
			t.Errorf("unexpected HRM request %s %s", r.Method, r.URL)
			w.WriteHeader(400)
			return
		}
		fmt.Fprintf(w, `{"code":"SUCCESS","success":true,"data":%s}`, rows(q.Get("no")))
	}))
	t.Cleanup(server.Close)
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO gov_values(tenant_id,scope_key,config_key,value_json) VALUES ('tenant-a','workspace:0','legacyhrm.baseUrl',to_jsonb($1::text))`, server.URL); err != nil {
		t.Fatal(err)
	}
}

func TestAttendanceHRMEmptyRosterAuthorization(t *testing.T) {
	f := newAttendanceV2(t)
	const day = "2026-03-09"
	input := hrObj{"from": day, "until": day}
	result, err := f.call(t, f.root, "attendance.hrm.sync", input)
	rejected(t, result, err, "unavailable")
	installLegacyHRM(t, f, day)
	onlySync := f.account(t, "sync-without-read", "attendance.hrm.sync")
	result, err = f.call(t, onlySync, "attendance.hrm.sync", input)
	rejected(t, result, err, "forbidden")
	if f.run(t, "attendance.batch.list", hrObj{"source": "device"})["total"] != float64(0) {
		t.Fatal("unauthorized empty batch committed")
	}
}

func TestAttendanceHRMWholeRangeRetry(t *testing.T) {
	f := newAttendanceV2(t)
	insertHRStaff(t, f)
	second := f.profile()
	for _, key := range []string{"mobile", "plannedDate", "family", "idNumber"} {
		delete(second, key)
	}
	second["actualDate"] = "2026-03-08"
	second["employeeNo"] = "000123"
	f.run(t, "hr.employee.import", hrObj{"rows": []any{hrObj{"rowId": 1, "values": second}}})
	const day = "2026-03-09"
	var healthy atomic.Bool
	var calls atomic.Int32
	installLegacyFeed(t, f, day, func(no string) string {
		calls.Add(1)
		switch no {
		case "EMP-100":
			return `[{"id":21,"no":"EMP-100","time":"2026-03-09 08:00:00","sn":"east"}]`
		case "000123":
			if healthy.Load() {
				return "[]"
			}
		default:
			t.Errorf("unexpected employee: %s", no)
		}
		return "null"
	})
	input := hrObj{"from": day, "until": day}
	result, err := f.call(t, f.root, "attendance.hrm.sync", input)
	rejected(t, result, err, "invalid")
	if calls.Load() != 2 || f.run(t, "attendance.batch.list", hrObj{"source": "device"})["total"] != float64(0) {
		t.Fatal("partial response committed")
	}
	healthy.Store(true)
	got := f.run(t, "attendance.hrm.sync", input)
	if calls.Load() != 4 || got["matched"] != float64(1) || got["duplicates"] != float64(0) {
		t.Fatal("expected a clean full retry", got)
	}
}

// Exercise the installed plugin, gateway and isolated PostgreSQL schema.
// Only the external check-in transport is replaced. No company endpoint or
// actual HRM connection is needed or permitted for this fixture.
func TestAttendanceV2HRMReadOnlyAndIndependentCoverage(t *testing.T) {
	feed := &attendanceFeedFixture{}
	f := newAttendanceV2(t, func(p *attendance.Plugin) { feed.Checkins = p.Checkins; p.Checkins = feed })
	id := insertHRStaff(t, f)
	const day = "2026-03-09"
	input := hrObj{"from": day, "until": day}
	set := installLegacyHRM(t, f, day)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, f.manager, id)
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, day), "monthly"))
	f.run(t, "attendance.policy.save", hrObj{
		"name": "Day shift", "payType": "monthly", "effectiveDate": day, "mode": "fixed", "standardMinutes": 480,
		"windows": "09:00-18:00", "breaks": "12:00-13:00", "weekend": "double", "outingDays": 3, "overtimeStart": "18:00",
		"paidOvertime": false, "correctionDays": 5, "correctionLimit": 3, "extraCorrectionDays": 5, "extraCorrectionLimit": 3, "sharedLimit": false,
	})
	checkPending := func(want bool) {
		t.Helper()
		days := f.run(t, "attendance.day.list", hrObj{"filters": []any{hrObj{"key": "date", "condition": "eq", "value": day}}})["items"].([]any)
		if len(days) != 1 {
			t.Fatalf("expected one effective day, got %v", days)
		}
		row := days[0].(hrObj)
		if row["ruleName"] != "Day shift" || (row["issue"] == "pending") != want || want && row["remind"] != false {
			t.Fatalf("pending=%t expected, got %v", want, row)
		}
	}
	limited := f.account(t, "sources-list-only", "attendance.batch.list")
	result, err := f.call(t, limited, "attendance.hrm.sync", input)
	rejected(t, result, err, "forbidden")
	for name, in := range map[string]hrObj{"attendance.hrm.fetch": input, "attendance.hrm.record": {"snapshot": "{}"}} {
		if _, err := f.call(t, f.root, name, in); err == nil {
			t.Fatal("private adapter was exposed", name)
		}
	}
	unavailable := func() {
		t.Helper()
		result, err := f.call(t, f.root, "attendance.hrm.sync", input)
		rejected(t, result, err, "invalid")
		if got := f.run(t, "attendance.batch.list", hrObj{"source": "device"})["total"]; got != float64(0) {
			t.Fatalf("failed HTTP response produced a batch: %v", got)
		}
	}
	for _, data := range []string{"null", `[{"id":1,"no":"foreign","time":"2026-03-09 18:00:00","sn":"west"}]`, `[{"id":1,"no":"EMP-100","time":"2026-03-11 18:00:00","sn":"west"}]`} {
		set(data)
		unavailable()
	}
	if _, err := f.call(t, f.root, "legacyHrm.attLog.list", hrObj{"no": "EMP-100"}); err == nil {
		t.Fatal("private HRM query exposed")
	}
	onlySync := f.account(t, "attendance-only-sync", "attendance.hrm.sync")
	result, err = f.call(t, onlySync, "attendance.hrm.sync", input)
	rejected(t, result, err, "forbidden")
	set(`[{"id":9007199254740993,"no":"EMP-100","time":"2026-03-09 18:00:00","sn":"west","verify":"15","workCode":"0"}]`)
	first := f.run(t, "attendance.hrm.sync", input)
	if first["total"] != float64(1) || first["matched"] != float64(1) || first["errors"] != float64(0) || feed.reads != 0 {
		t.Fatalf("wrong scope or source: %v", first)
	}
	detail := f.run(t, "attendance.batch.get", hrObj{"id": fmt.Sprint(first["id"])})["items"].([]any)[0].(hrObj)
	if detail["sourceNo"] != "9007199254740993" || detail["personNo"] != "EMP-100" || detail["sourceType"] != "hrm" {
		t.Fatal(detail)
	}
	second := f.run(t, "attendance.hrm.sync", input)
	if second["duplicates"] != float64(1) || second["matched"] != float64(0) {
		t.Fatal("replay changed the facts", second)
	}
	both := f.account(t, "attendance-dual-reader", "attendance.hrm.sync", "legacyHrm.attLog.list")
	f.ok(t, both, "attendance.hrm.sync", input)
	result, err = f.call(t, both, "legacyHrm.attLog.list", hrObj{"no": "EMP-100"})
	rejected(t, result, err, "forbidden")
	checkPending(true)
	fromWecom := f.run(t, "attendance.wecom.sync", input)
	if fromWecom["matched"] != float64(1) || feed.reads != 1 {
		t.Fatalf("missing independent WeCom read: %v", fromWecom)
	}
	checkPending(false)
	set(`[{"id":9007199254740993,"no":"EMP-100","time":"2026-03-09 18:01:00","sn":"west","verify":"15","workCode":"0"}]`)
	corrected := f.run(t, "attendance.hrm.sync", input)
	if corrected["conflicts"] != float64(1) || corrected["matched"] != float64(0) {
		t.Fatalf("changed facts were not retained for review: %v", corrected)
	}
	checkPending(true)
	var count, original int
	err = f.pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER (WHERE source_type='hrm' AND punched_at='2026-03-09 10:00:00+00')
 FROM attendance_punches WHERE tenant_id='tenant-a' AND employee_id::text=$1`, id).Scan(&count, &original)
	if err != nil || count != 2 || original != 1 {
		t.Fatalf("observation history changed: count=%d original=%d err=%v", count, original, err)
	}
}

func TestAttendanceHRMSettingsOwnership(t *testing.T) {
	handler, _, _ := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	for _, plugin := range []struct{ id, version string }{
		{"wecom", "1.1.0"}, {"approval", "1.7.3"}, {"hr", "1.7.0"},
		{"attendance", "1.2.1"}, {"legacyhrm", "1.0.0"},
	} {
		id := "builtin:" + plugin.id
		checkIAMInvocation(t, root.invoke(t, "application.runtime.installation.install", hrObj{"pluginId": id, "version": plugin.version}, true))
		checkIAMInvocation(t, root.invoke(t, "application.runtime.installation.enable", hrObj{"pluginId": id, "revision": 1}, true))
	}
	read := func(in hrObj) settings.SettingsWorkspace {
		t.Helper()
		return decodeData[settings.SettingsWorkspace](t, root.invoke(t, "settings.workspace.read", in, true))
	}
	for _, d := range read(hrObj{}).Definitions {
		if strings.HasPrefix(d.Key, "legacyhrm.") || strings.HasPrefix(d.Key, "attendance.hrm") {
			t.Fatal("application setting leaked into system settings", d.Key)
		}
	}
	for app, values := range map[string]map[string]string{
		"legacyhrm":  {"legacyhrm.baseUrl": `"https://hrm.example.invalid"`},
		"attendance": {"attendance.hrmScheduleEnabled": "true", "attendance.hrmScheduleTime": `"02:00"`, "attendance.hrmLookbackDays": "2"},
	} {
		w := read(hrObj{"applicationId": app})
		var changes []any
		for _, d := range w.Definitions {
			if d.Key == "attendance.hrmScheduleEnabled" && d.Kind != "boolean" {
				t.Fatalf("schedule switch has type %s", d.Kind)
			}
			if v, ok := values[d.Key]; ok {
				changes = append(changes, hrObj{"key": d.Key, "operation": "set", "value": v})
			}
		}
		if len(changes) != len(values) {
			t.Fatalf("settings not available for %s", app)
		}
		draft := decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.create", hrObj{"applicationId": app, "baseRevision": w.Revision, "target": hrObj{"kind": "workspace", "id": 0}, "reason": "verify HRM settings", "changes": changes}, true))
		proof := decodeData[settings.ReauthProof](t, root.invoke(t, "settings.password.verify", hrObj{"applicationId": app, "password": "TestOnly!2026Secure", "operation": "settings.publish", "resourceId": draft.ID, "revision": w.Revision}, true))
		decodeData[settings.ChangeRecord](t, root.invoke(t, "settings.draft.publish", hrObj{"applicationId": app, "id": draft.ID, "baseRevision": w.Revision, "proof": proof.Proof}, true))
		if read(hrObj{"applicationId": app}).Revision <= w.Revision {
			t.Fatal("settings not published for", app)
		}
	}
}

func TestAttendanceHRMScheduledAdmin(t *testing.T) {
	var worker attendance.Plugin
	f := newAttendanceV2(t, func(p *attendance.Plugin) { worker = *p })
	insertHRStaff(t, f)
	set := installLegacyHRM(t, f, "2026-03-09")
	set(`[{"id":7,"no":"EMP-100","time":"2026-03-09 08:00:00","sn":"east"}]`)
	ctx := t.Context()
	due := time.Date(2026, 3, 9, 18, 0, 0, 0, time.UTC) // March 10 at 02:00 in Beijing
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want int) {
		t.Helper()
		var count, attributed int
		err := f.pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE created_by=$1 AND committed_by=$1 AND matched=1 AND from_date='2026-03-09' AND until_date=from_date)
 FROM attendance_batches WHERE tenant_id='tenant-a' AND source='device'`, f.rootAccount.ID).Scan(&count, &attributed)
		if err != nil || count != want || attributed != want {
			t.Fatalf("batches %d attributed %d expected %d: %v", count, attributed, want, err)
		}
	}
	if err := worker.SyncDueHRM(ctx, f.gw, due); err != nil {
		t.Fatal(err)
	}
	check(0)
	exec(`INSERT INTO gov_values(tenant_id,scope_key,config_key,value_json) VALUES
 ('tenant-a','workspace:0','attendance.hrmScheduleEnabled','true'),
 ('tenant-a','workspace:0','attendance.hrmScheduleTime','"02:00"'),
 ('tenant-a','workspace:0','attendance.hrmLookbackDays','1')`)
	if err := worker.SyncDueHRM(ctx, f.gw, due); c.Code(err) != "forbidden" {
		t.Fatalf("used another administrator: %v", err)
	}
	check(0)
	exec(`WITH renamed AS (UPDATE iam_accounts SET username='admin' WHERE tenant_id='tenant-a' AND id=$1 RETURNING login_account_id)
 UPDATE iam_login_accounts SET username='admin' FROM renamed WHERE id=renamed.login_account_id`, f.rootAccount.ID)
	if err := worker.SyncDueHRM(ctx, f.gw, due.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	check(0)
	for _, tick := range []time.Time{due, due.Add(15 * time.Second)} {
		if err := worker.SyncDueHRM(ctx, f.gw, tick); err != nil {
			t.Fatal(err)
		}
		check(1)
	}
	exec(`UPDATE iam_accounts SET status='inactive' WHERE tenant_id='tenant-a' AND id=$1`, f.rootAccount.ID)
	if err := worker.SyncDueHRM(ctx, f.gw, due.AddDate(0, 0, 1)); c.Code(err) != "forbidden" {
		t.Fatalf("inactive admin: %v", err)
	}
	check(1)
}
