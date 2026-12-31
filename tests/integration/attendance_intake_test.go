//go:build integration

package tests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"horizon/applications/approval"
	"horizon/applications/attendance"
	"horizon/applications/attendance/port"
	"horizon/applications/hr"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

// Reuse the verified HR/approval fixture. Preserve its local-only adapters
// when reattaching the gateway for the installed attendance plugin.
func newAttendance(t *testing.T, configure ...func(*attendance.Plugin)) *hireFixture {
	t.Helper()
	return attendanceFixture(t, "1.0.0", configure...)
}

func newAttendanceV2(t *testing.T, configure ...func(*attendance.Plugin)) *hireFixture {
	t.Helper()
	return attendanceFixture(t, "1.1.0", configure...)
}

func attendanceFixture(t *testing.T, version string, configure ...func(*attendance.Plugin)) *hireFixture {
	t.Helper()
	// Install the dependency pinned by the chosen attendance release on both tenants.
	hrVersion := hr.RuntimeApplication().Version
	if version == "1.0.0" || version == "1.1.0" {
		hrVersion = "1.6.0"
	}
	f := newHireAtVersion(t, hrVersion)
	seq := f.seq
	h := buildProjectHarness(t, f.pool, f.iam, f.rootAccount, func(_ *governance.Core, m *plugin.Manager) *plugin.Manager {
		plugins := m.Plugins()
		for i, item := range plugins {
			switch p := item.(type) {
			case approval.Plugin:
				p.Config = f.worker.Config
				f.worker = p
				plugins[i] = p
			case hr.Plugin:
				p.Approvals = f.worker.Config
				p.Directory = f.writer
				plugins[i] = p
			case attendance.Plugin:
				for _, apply := range configure {
					apply(&p)
				}
				for range 2 {
					if err := p.Start(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				plugins[i] = p
			}
		}
		result := plugin.New(plugins...)
		if err := result.Register(t.Context()); err != nil {
			t.Fatal(err)
		}
		return result
	})
	h.seq = seq
	f.projectHarness = h
	f.run(t, "application.runtime.installation.install", hrObj{"pluginId": "builtin:attendance", "version": version})
	f.run(t, "application.runtime.installation.enable", hrObj{"pluginId": "builtin:attendance", "revision": 1})
	return f
}

func attendanceDeviceFile(rows string) hrObj {
	return hrObj{"from": "2026-03-06", "until": "2026-03-10", "devices": "A,B", "csv": "employeeNo,deviceId,personNo,punchedAt,direction,sourceNo\n" + rows}
}

func TestAttendanceIntakePreviewCommitAndReplay(t *testing.T) {
	f := newAttendance(t)
	id := insertHRStaff(t, f)
	file := attendanceDeviceFile("EMP-100,A,0005,2026-03-09 09:00:00,in,005\nEMP-100,A,0005,2026-03-09 09:00:00,in,005\nEMP-100,B,009,2026-03-09 18:00:00,out,005")
	first := f.run(t, "attendance.device.preview", file)
	stale := f.run(t, "attendance.device.preview", file)
	if first["status"] != "preview" || first["total"] != float64(3) || first["matched"] != float64(2) || first["duplicates"] != float64(1) {
		t.Fatal(first)
	}
	check := func(expected int) {
		t.Helper()
		var count int
		err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM attendance_punches WHERE tenant_id='tenant-a' AND employee_id::text=$1`, id).Scan(&count)
		if err != nil || count != expected {
			t.Fatalf("unexpected number of observed punches: %d, expected %d, err %v", count, expected, err)
		}
	}
	check(0)
	detailInput := hrObj{"id": fmt.Sprint(first["id"])}
	detail := f.run(t, "attendance.batch.get", detailInput)
	row := detail["items"].([]any)[0].(hrObj)
	if row["line"] != float64(2) || row["employeeNo"] != "EMP-100" || row["personNo"] != "0005" || row["issue"] != "ok" {
		t.Fatal(row)
	}
	commit := hrObj{"batchId": first["id"]}
	limited := f.account(t, "attendance-list", "attendance.batch.list")
	f.ok(t, limited, "attendance.batch.list", hrObj{})
	for name, payload := range map[string]hrObj{"attendance.batch.get": detailInput, "attendance.device.preview": file, "attendance.device.commit": commit} {
		res, err := f.call(t, limited, name, payload)
		rejected(t, res, err, "forbidden")
	}
	f.requireSameRead(t, f.root, "attendance.batch.get", detailInput)
	res, err := f.callWith(t, limited, "attendance.batch.get", detailInput, "forbidden-attendance-agent", c.OriginAgent)
	rejected(t, res, err, "forbidden")
	res, err = f.callWith(t, f.root, "attendance.device.commit", commit, "device-operation", c.OriginHumanUI)
	succeeded(t, res, err)
	replay, err := f.callWith(t, f.root, "attendance.device.commit", commit, "device-operation", c.OriginHumanUI)
	succeeded(t, replay, err)
	if !replay.Replayed || res.InvocationID != replay.InvocationID || len(res.EventIDs) != 1 {
		t.Fatal("expected one committed batch and one event")
	}
	res, err = f.call(t, f.root, "attendance.device.commit", hrObj{"batchId": stale["id"]})
	rejected(t, res, err, "conflict")
	repeated := f.run(t, "attendance.device.preview", file)
	if repeated["matched"] != float64(0) || repeated["duplicates"] != float64(3) {
		t.Fatal(repeated)
	}
	f.run(t, "attendance.device.commit", hrObj{"batchId": repeated["id"]})
	invalid := f.run(t, "attendance.device.preview", attendanceDeviceFile("EMP-100,A,0005,2026-03-09 09:01:00,in,005\nEMP-100,B,009,2026-03-06 09:00:00,in,006\nEMP-100,A,0005,2026-03-10 09:00:00,in,007"))
	if invalid["matched"] != float64(1) || invalid["conflicts"] != float64(1) || invalid["errors"] != float64(1) {
		t.Fatal(invalid)
	}
	res, err = f.call(t, f.root, "attendance.device.commit", hrObj{"batchId": invalid["id"]})
	rejected(t, res, err, "invalid")
	empty := f.run(t, "attendance.device.preview", attendanceDeviceFile(""))
	f.run(t, "attendance.device.commit", hrObj{"batchId": empty["id"]})
	check(2)
	foreign := f.foreignHR(t)
	for _, app := range []struct{ name, version string }{{"wecom", "1.1.0"}, {"approval", "1.7.3"}, {"attendance", "1.0.0"}} {
		f.ok(t, foreign, "application.runtime.installation.install", hrObj{"pluginId": "builtin:" + app.name, "version": app.version})
		f.ok(t, foreign, "application.runtime.installation.enable", hrObj{"pluginId": "builtin:" + app.name, "revision": 1})
	}
	if list := decodePayload[hrObj](t, f.ok(t, foreign, "attendance.batch.list", hrObj{}).Data); list["total"] != float64(0) {
		t.Fatal("foreign batch count disclosed")
	}
	for name, payload := range map[string]hrObj{"attendance.batch.get": detailInput, "attendance.device.commit": commit} {
		res, err = f.call(t, foreign, name, payload)
		rejected(t, res, err, "not_found")
	}
	if preview := decodePayload[hrObj](t, f.ok(t, foreign, "attendance.device.preview", file).Data); preview["errors"] != float64(3) || preview["matched"] != float64(0) {
		t.Fatal("foreign employee references accepted", preview)
	}
}

// Retain the real plugin's installation and identity checks. Replace only
// the external read to ensure no request can leave the test process.
type attendanceFeedFixture struct {
	port.Checkins
	failure   error
	reads     int
	afterRead func()
}

func (f *attendanceFeedFixture) CheckinFeed(ctx context.Context, db dbgen.DBTX, tenant string, org int64, ids []int64) (port.CheckinFeed, error) {
	feed, err := f.Checkins.CheckinFeed(ctx, db, tenant, org, ids)
	if err != nil {
		return port.CheckinFeed{}, err
	}
	feed.Read = func(_ context.Context, start, end time.Time) ([]port.Checkin, error) {
		f.reads++
		if f.failure != nil {
			return nil, f.failure
		}
		var result []port.Checkin
		for id := range feed.Members {
			result = append(result, port.Checkin{AccountID: id, At: start.Add(9 * time.Hour), Direction: "in", Kind: "上班打卡", GroupID: 42})
		}
		if f.afterRead != nil {
			f.afterRead()
		}
		return result, nil
	}
	return feed, nil
}

func TestAttendanceIntakeWecomAndDevice(t *testing.T) {
	feed := &attendanceFeedFixture{}
	f := newAttendance(t, func(p *attendance.Plugin) { feed.Checkins = p.Checkins; p.Checkins = feed })
	id := insertHRStaff(t, f)
	in := hrObj{"from": "2026-03-09", "until": "2026-03-09"}
	for name, input := range map[string]hrObj{"attendance.wecom.fetch": in, "attendance.wecom.record": {"snapshot": "{}"}} {
		if _, err := f.call(t, f.root, name, input); err == nil {
			t.Fatal("direct access to private operation", name)
		}
	}
	unbound := f.run(t, "attendance.wecom.sync", in)
	if unbound["errors"] != float64(1) || unbound["matched"] != float64(0) {
		t.Fatal("unbound employee treated as zero observations", unbound)
	}
	if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, f.manager, id); err != nil {
		t.Fatal(err)
	}
	pulled := f.run(t, "attendance.wecom.sync", in)
	if pulled["matched"] != float64(1) || pulled["errors"] != float64(0) {
		t.Fatal(pulled)
	}
	again := f.run(t, "attendance.wecom.sync", in)
	if again["matched"] != float64(0) || again["duplicates"] != float64(1) {
		t.Fatal(again)
	}
	if row := f.run(t, "attendance.batch.get", hrObj{"id": fmt.Sprint(pulled["id"])})["items"].([]any)[0].(hrObj); row["personNo"] != "" || row["sourceType"] != "上班打卡" {
		t.Fatal("unexpected source projection", row)
	}
	device := f.run(t, "attendance.device.preview", attendanceDeviceFile("EMP-100,A,005,2026-03-09 09:00:00,in,\nEMP-100,A,005,2026-03-09 18:00:00,out,"))
	f.run(t, "attendance.device.commit", hrObj{"batchId": device["id"]})
	feed.failure = c.Problem("unavailable")
	res, err := f.call(t, f.root, "attendance.wecom.sync", in)
	rejected(t, res, err, "unavailable")
	feed.failure = nil
	feed.afterRead = func() {
		if _, err := f.pool.Exec(t.Context(), `UPDATE identity_wecom_accounts SET wecom_userid='changed-user'
 WHERE tenant_id='tenant-a' AND account_id=$1`, f.manager); err != nil {
			t.Fatal(err)
		}
	}
	res, err = f.call(t, f.root, "attendance.wecom.sync", in)
	rejected(t, res, err, "conflict")
	for source, want := range map[string]int{"device": 1, "wecom": 3} {
		if list := f.run(t, "attendance.batch.list", hrObj{"source": source}); list["total"] != float64(want) {
			t.Fatalf("wrong number of %s batches: %v", source, list["total"])
		}
	}
	var punches, batches int
	err = f.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM attendance_punches WHERE tenant_id='tenant-a'),
 (SELECT count(*) FROM attendance_batches WHERE tenant_id='tenant-a')`).Scan(&punches, &batches)
	if err != nil || punches != 3 || batches != 4 || feed.reads != 5 {
		t.Fatalf("punches=%d batches=%d reads=%d err=%v", punches, batches, feed.reads, err)
	}
}
